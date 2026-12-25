package accountapi

import (
    "crypto/sha256"
    "database/sql"
    "errors"
    "fmt"
    "time"
)

var (
    ErrTariffPurchaseNotFound = errors.New("tariff purchase not found")
    ErrInsufficientBalance = errors.New("insufficient account balance")
    ErrTariffUnavailable = errors.New("tariff unavailable")
    ErrIdempotencyConflict = errors.New("idempotency key already used")
    ErrTariffPurchaseNotNext = errors.New("an earlier prepaid tariff must be activated first")
    ErrTariffPurchaseCancelled = errors.New("tariff purchase was cancelled")
)

type AccountSubscription struct {
    ID string `json:"id"`
    PlanID string `json:"plan_id"`
    PlanName string `json:"plan_name"`
    Status string `json:"status"`
    StartsAt time.Time `json:"starts_at"`
    EndsAt *time.Time `json:"ends_at,omitempty"`
    AutoRenew bool `json:"auto_renew"`
    PriceKopecks int64 `json:"price_kopecks"`
}

type TariffPurchase struct {
    ID string `json:"id"`
    PlanID string `json:"plan_id"`
    PlanName string `json:"plan_name"`
    Status string `json:"status"`
    PriceKopecks int64 `json:"price_kopecks"`
    PurchasedAt time.Time `json:"purchased_at"`
    ActivatedAt *time.Time `json:"activated_at,omitempty"`
    SubscriptionID *string `json:"subscription_id,omitempty"`
}

type AccountTariffs struct {
    Subscriptions []AccountSubscription `json:"subscriptions"`
    PendingPurchases []TariffPurchase `json:"pending_activation"`
    PurchaseHistory []TariffPurchase `json:"purchase_history"`
}

func (s *PostgresStore) ListAccountTariffs(token string) (AccountTariffs, error) {
    hash := sha256.Sum256([]byte(token))
    var accountID string
    err := s.db.QueryRow(`SELECT a.id::text FROM account_sessions x
        JOIN accounts a ON a.id=x.account_id
        WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE`, hash[:]).Scan(&accountID)
    if errors.Is(err, sql.ErrNoRows) { return AccountTariffs{}, ErrAccountSessionInvalid }
    if err != nil { return AccountTariffs{}, fmt.Errorf("validate account subscriptions session: %w", err) }

    result := AccountTariffs{Subscriptions: make([]AccountSubscription,0), PendingPurchases: make([]TariffPurchase,0), PurchaseHistory: make([]TariffPurchase,0)}
    rows, err := s.db.Query(`SELECT s.id::text,s.plan_id,COALESCE(s.plan_name_snapshot,p.name),
        s.status,s.starts_at,s.ends_at,s.auto_renew,
        COALESCE(s.billing_price_kopecks,p.monthly_price_kopecks)
        FROM subscriptions s LEFT JOIN plans p ON p.id=s.plan_id
        WHERE s.account_id=$1::uuid
        ORDER BY CASE WHEN s.status IN ('active','trial','past_due') THEN 0 ELSE 1 END,s.starts_at,s.id`, accountID)
    if err != nil { return AccountTariffs{}, fmt.Errorf("list subscriptions: %w",err) }
    for rows.Next() {
        var item AccountSubscription
        var ends sql.NullTime
        if err := rows.Scan(&item.ID,&item.PlanID,&item.PlanName,&item.Status,&item.StartsAt,&ends,&item.AutoRenew,&item.PriceKopecks); err != nil {
            rows.Close(); return AccountTariffs{}, fmt.Errorf("read subscription: %w",err)
        }
        if ends.Valid { item.EndsAt=&ends.Time }
        result.Subscriptions=append(result.Subscriptions,item)
    }
    if err := rows.Err(); err != nil { rows.Close(); return AccountTariffs{},err }
    if err := rows.Close(); err != nil { return AccountTariffs{},err }

    purchases, err := s.db.Query(`SELECT id::text,plan_id,plan_name_snapshot,status,price_kopecks,purchased_at,activated_at,subscription_id::text
        FROM tariff_purchases WHERE account_id=$1::uuid ORDER BY purchased_at DESC,id DESC`,accountID)
    if err != nil { return AccountTariffs{},fmt.Errorf("list tariff purchase history: %w",err) }
    defer purchases.Close()
    for purchases.Next() {
        var item TariffPurchase
        var activated sql.NullTime
        var subscriptionID sql.NullString
        if err := purchases.Scan(&item.ID,&item.PlanID,&item.PlanName,&item.Status,&item.PriceKopecks,&item.PurchasedAt,&activated,&subscriptionID); err != nil {
            return AccountTariffs{},fmt.Errorf("read tariff purchase: %w",err)
        }
        if activated.Valid { item.ActivatedAt=&activated.Time }
        if subscriptionID.Valid { item.SubscriptionID=&subscriptionID.String }
        result.PurchaseHistory=append(result.PurchaseHistory,item)
        if item.Status=="pending_activation" { result.PendingPurchases=append(result.PendingPurchases,item) }
    }
    if err := purchases.Err(); err != nil { return AccountTariffs{},err }
    return result,nil
}

// SetSubscriptionAutoRenew changes exactly one subscription owned by the session.
func (s *PostgresStore) SetSubscriptionAutoRenew(token, subscriptionID string, enabled bool) error {
    hash := sha256.Sum256([]byte(token))
    result, err := s.db.Exec(`UPDATE subscriptions sub SET auto_renew=$1
        FROM account_sessions x JOIN accounts a ON a.id=x.account_id
        WHERE sub.account_id=x.account_id AND sub.id=$2::uuid AND x.token_hash=$3
          AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
          AND sub.status IN ('trial','active','past_due')`,enabled,subscriptionID,hash[:])
    if err != nil { return fmt.Errorf("update subscription auto-renew: %w",err) }
    count, err := result.RowsAffected()
    if err != nil { return err }
    if count != 1 { return ErrSubscriptionNotFound }
    return nil
}

// PurchaseTariff debits the current balance once and creates either an active
// subscription or a prepaid entitlement waiting for explicit activation.
func (s *PostgresStore) PurchaseTariff(token, planID, idempotencyKey string, activateNow bool) (TariffPurchase,error) {
    if len(idempotencyKey)<8 || len(idempotencyKey)>128 { return TariffPurchase{},errors.New("idempotency_key must contain 8-128 characters") }
    hash := sha256.Sum256([]byte(token))
    tx, err := s.db.Begin()
    if err != nil { return TariffPurchase{},err }
    defer tx.Rollback()

    var accountID string
    if err=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
        WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
        FOR UPDATE OF a`,hash[:]).Scan(&accountID); err != nil {
        return TariffPurchase{},errors.New("invalid or expired session")
    }
    var existing TariffPurchase
    var existingActivateImmediately bool
    var activated sql.NullTime
    var subscriptionID sql.NullString
    err=tx.QueryRow(`SELECT id::text,plan_id,plan_name_snapshot,status,price_kopecks,purchased_at,activated_at,subscription_id::text,activate_immediately
        FROM tariff_purchases WHERE account_id=$1::uuid AND idempotency_key=$2`,accountID,idempotencyKey).
        Scan(&existing.ID,&existing.PlanID,&existing.PlanName,&existing.Status,&existing.PriceKopecks,&existing.PurchasedAt,&activated,&subscriptionID,&existingActivateImmediately)
    if err == nil {
        if existing.PlanID != planID || existingActivateImmediately != activateNow { return TariffPurchase{},ErrIdempotencyConflict }
        if activated.Valid { existing.ActivatedAt=&activated.Time }
        if subscriptionID.Valid { existing.SubscriptionID=&subscriptionID.String }
        return existing,tx.Commit()
    }
    if !errors.Is(err,sql.ErrNoRows) { return TariffPurchase{},fmt.Errorf("check tariff purchase idempotency: %w",err) }

    var name string
    var price int64
    var quota sql.NullInt64
    if err=tx.QueryRow(`SELECT name,monthly_price_kopecks,traffic_quota_bytes FROM plans WHERE id=$1 AND is_active=TRUE`,planID).Scan(&name,&price,&quota); err != nil {
        if errors.Is(err,sql.ErrNoRows) { return TariffPurchase{},ErrTariffUnavailable }
        return TariffPurchase{},fmt.Errorf("load tariff: %w",err)
    }
    var balance int64
    if err=tx.QueryRow(`SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid`,accountID).Scan(&balance); err != nil {
        return TariffPurchase{},err
    }
    if balance<price { return TariffPurchase{},ErrInsufficientBalance }

    purchaseID,err:=newUUID(); if err!=nil{return TariffPurchase{},err}
    subID:=""
    status:="pending_activation"
    var activatedAt *time.Time
    if activateNow {
        subID,err=newUUID(); if err!=nil{return TariffPurchase{},err}
        status="activated"
        now:=time.Now().UTC(); activatedAt=&now
        _,err=tx.Exec(`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,billing_price_kopecks,plan_name_snapshot)
            VALUES($1::uuid,$2::uuid,$3,'active',now(),now()+interval '1 month',$4,TRUE,$5,$6)`,subID,accountID,planID,nullInt64(quota),price,name)
        if err!=nil{return TariffPurchase{},fmt.Errorf("create subscription: %w",err)}
    }
    ledgerID,err:=newUUID(); if err!=nil{return TariffPurchase{},err}
    _,err=tx.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
        VALUES($1::uuid,$2::uuid,'subscription_charge',$3,'RUB','tariff_purchase',$4,$5)`,ledgerID,accountID,-price,purchaseID,"Tariff purchase: "+name)
    if err!=nil{return TariffPurchase{},fmt.Errorf("charge tariff purchase: %w",err)}
    _,err=tx.Exec(`INSERT INTO tariff_purchases(id,account_id,plan_id,idempotency_key,status,price_kopecks,plan_name_snapshot,traffic_quota_bytes,activated_at,subscription_id,activate_immediately)
        VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11)`,purchaseID,accountID,planID,idempotencyKey,status,price,name,nullInt64(quota),activatedAt,subID,activateNow)
    if err!=nil{return TariffPurchase{},fmt.Errorf("save tariff purchase: %w",err)}
    if err=tx.Commit();err!=nil{return TariffPurchase{},err}
    out:=TariffPurchase{ID:purchaseID,PlanID:planID,PlanName:name,Status:status,PriceKopecks:price,PurchasedAt:time.Now().UTC()}
    if activatedAt!=nil { out.ActivatedAt=activatedAt; out.SubscriptionID=&subID }
    return out,nil
}

func nullInt64(value sql.NullInt64) any { if value.Valid { return value.Int64 }; return nil }

// ActivateTariffPurchase is concurrency-safe: the purchase row is locked and
// the status transition and subscription creation share one transaction.
func (s *PostgresStore) ActivateTariffPurchase(token,purchaseID string) (TariffPurchase,error) {
    hash:=sha256.Sum256([]byte(token))
    tx,err:=s.db.Begin(); if err!=nil{return TariffPurchase{},err}
    defer tx.Rollback()
    var accountID,planID,name,status string
    var price int64
    var quota sql.NullInt64
    var purchased time.Time
    var activated sql.NullTime
    var existingSubscriptionID sql.NullString
    err=tx.QueryRow(`SELECT a.id::text FROM account_sessions x JOIN accounts a ON a.id=x.account_id
        WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
        FOR UPDATE OF a`,hash[:]).Scan(&accountID)
    if err!=nil{return TariffPurchase{},errors.New("invalid or expired session")}
    err=tx.QueryRow(`SELECT id::text,plan_id,plan_name_snapshot,status,price_kopecks,purchased_at,traffic_quota_bytes,activated_at,subscription_id::text
        FROM tariff_purchases WHERE id=$1::uuid AND account_id=$2::uuid FOR UPDATE`,purchaseID,accountID).
        Scan(&purchaseID,&planID,&name,&status,&price,&purchased,&quota,&activated,&existingSubscriptionID)
    if errors.Is(err,sql.ErrNoRows){return TariffPurchase{},ErrTariffPurchaseNotFound}
    if err!=nil{return TariffPurchase{},fmt.Errorf("load tariff purchase: %w",err)}
    if status=="activated" {
        if !activated.Valid || !existingSubscriptionID.Valid { return TariffPurchase{},errors.New("activated tariff purchase has incomplete activation data") }
        return TariffPurchase{ID:purchaseID,PlanID:planID,PlanName:name,Status:status,PriceKopecks:price,PurchasedAt:purchased,ActivatedAt:&activated.Time,SubscriptionID:&existingSubscriptionID.String},nil
    }
    if status=="cancelled" { return TariffPurchase{},ErrTariffPurchaseCancelled }
    if status!="pending_activation" { return TariffPurchase{},ErrTariffPurchaseNotFound }
    var earlier int
    if err=tx.QueryRow(`SELECT COUNT(*) FROM tariff_purchases WHERE account_id=$1::uuid AND status='pending_activation' AND (purchased_at,id)<(SELECT purchased_at,id FROM tariff_purchases WHERE id=$2::uuid)`,accountID,purchaseID).Scan(&earlier);err!=nil{return TariffPurchase{},fmt.Errorf("check prepaid activation order: %w",err)}
    if earlier>0{return TariffPurchase{},ErrTariffPurchaseNotNext}
    subID,err:=newUUID(); if err!=nil{return TariffPurchase{},err}
    _,err=tx.Exec(`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,billing_price_kopecks,plan_name_snapshot)
        VALUES($1::uuid,$2::uuid,$3,'active',now(),now()+interval '1 month',$4,TRUE,$5,$6)`,subID,accountID,planID,nullInt64(quota),price,name)
    if err!=nil{return TariffPurchase{},fmt.Errorf("activate tariff: %w",err)}
    now:=time.Now().UTC()
    _,err=tx.Exec(`UPDATE tariff_purchases SET status='activated',activated_at=$1,subscription_id=$2::uuid
        WHERE id=$3::uuid AND status='pending_activation'`,now,subID,purchaseID)
    if err!=nil{return TariffPurchase{},fmt.Errorf("mark tariff purchase activated: %w",err)}
    if err=tx.Commit();err!=nil{return TariffPurchase{},err}
    return TariffPurchase{ID:purchaseID,PlanID:planID,PlanName:name,Status:"activated",PriceKopecks:price,PurchasedAt:purchased,ActivatedAt:&now,SubscriptionID:&subID},nil
}
