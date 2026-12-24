package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrAdminAccountNotFound = errors.New("admin account not found")
	ErrAdminPlanNotFound = errors.New("admin tariff not found")
	ErrAdminSubscriptionNotFound = errors.New("admin subscription not found")
	ErrLastAdministrator = errors.New("cannot deactivate the last active administrator")
)

type AdminAccount struct {
	ID string `json:"id"`
	Username string `json:"username"`
	Role string `json:"role"`
	Active bool `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	BalanceKopecks int64 `json:"balance_kopecks"`
	SubscriptionStatus *string `json:"subscription_status,omitempty"`
	PlanID *string `json:"plan_id,omitempty"`
	PlanName *string `json:"plan_name,omitempty"`
	TrafficUsedBytes int64 `json:"traffic_used_bytes"`
	TrafficQuotaBytes *int64 `json:"traffic_quota_bytes,omitempty"`
	MaxClientMbps *int `json:"max_client_mbps,omitempty"`
	ActiveDevices int `json:"active_devices"`
	MaxActiveDevices int `json:"max_active_devices"`
}

type AdminPlan struct {
	ID string `json:"id"`
	Name string `json:"name"`
	MonthlyPriceKopecks int64 `json:"monthly_price_kopecks"`
	TrafficQuotaBytes *int64 `json:"traffic_quota_bytes,omitempty"`
	MaxClientMbps *int `json:"max_client_mbps,omitempty"`
	IsActive bool `json:"is_active"`
	IncludedDevices int `json:"included_devices"`
	MaxDevices int `json:"max_devices"`
	ExtraDeviceMonthlyKopecks int64 `json:"extra_device_monthly_kopecks"`
}

type AdminSubscriptionRequest struct {
	PlanID string `json:"plan_id"`
	DurationDays int `json:"duration_days"`
	TrafficQuotaBytes *int64 `json:"traffic_quota_bytes,omitempty"`
	AutoRenew bool `json:"auto_renew"`
}

type AdminSubscriptionUpdate struct {
	Status string `json:"status"`
	EndsAt *time.Time `json:"ends_at"`
	TrafficQuotaBytes *int64 `json:"traffic_quota_bytes"`
	AutoRenew bool `json:"auto_renew"`
}

type AdminAccountUpdate struct {
	Username *string `json:"username"`
	Active *bool `json:"active"`
	TrafficQuotaBytes *int64 `json:"traffic_quota_bytes"`
	MaxClientMbps *int `json:"max_client_mbps"`
	MaxActiveDevices *int `json:"max_active_devices"`
}

type AdminStore interface {
	IsAdminSession(token string) (bool, error)
	ListAdminAccounts(token, query string) ([]AdminAccount, error)
	CreateAdminAccount(token, username, password string) (AdminAccount, error)
	UpdateAdminAccount(token, accountID string, update AdminAccountUpdate) (AdminAccount, error)
	DeactivateAdminAccount(token, accountID string) error
	ResetAdminAccountPassword(token, accountID, password string, revokeSessions bool) error
	ListAdminPlans(token string) ([]AdminPlan, error)
	CreateAdminPlan(token string, plan AdminPlan) (AdminPlan, error)
	UpdateAdminPlan(token, planID string, plan AdminPlan) (AdminPlan, error)
	DeactivateAdminPlan(token, planID string) error
	AssignAdminSubscription(token, accountID string, request AdminSubscriptionRequest) (AccountSubscription, error)
	UpdateAdminSubscription(token, subscriptionID string, update AdminSubscriptionUpdate) (AccountSubscription, error)
}


func (s *PostgresStore) SetAccountAdmin(username string, enabled bool) error {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) { return errors.New("invalid username") }
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	var accountID, role string
	var active bool
	err = tx.QueryRow("SELECT id::text,role,is_active FROM accounts WHERE username_normalized=$1 FOR UPDATE",username).Scan(&accountID,&role,&active)
	if errors.Is(err,sql.ErrNoRows) { return ErrAdminAccountNotFound }
	if err != nil { return err }
	if !enabled && role=="admin" && active {
		var admins int
		if err=tx.QueryRow("SELECT COUNT(*) FROM accounts WHERE role='admin' AND is_active=TRUE").Scan(&admins);err!=nil{return err}
		if admins<=1{return ErrLastAdministrator}
	}
	nextRole:="client";if enabled{nextRole="admin"}
	if _,err=tx.Exec("UPDATE accounts SET role=$2,updated_at=now() WHERE id=$1::uuid",accountID,nextRole);err!=nil{return err}
	event:="admin.role_revoked";if enabled{event="admin.role_granted"}
	data,_:=json.Marshal(map[string]any{"role":nextRole,"active":active})
	auditID,err:=newUUID();if err!=nil{return err}
	if _,err=tx.Exec(`INSERT INTO account_audit_events(id,account_id,actor_type,actor_id,event_type,event_data)
		VALUES($1::uuid,$2::uuid,'system','account-admin CLI',$3,$4::jsonb)`,auditID,accountID,event,string(data));err!=nil{return err}
	return tx.Commit()
}

func (s *PostgresStore) IsAdminSession(token string) (bool, error) {
	hash := sha256.Sum256([]byte(token))
	var allowed bool
	err := s.db.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM account_sessions x
		JOIN accounts a ON a.id = x.account_id
		WHERE x.token_hash = $1 AND x.revoked_at IS NULL
		  AND x.expires_at > now() AND a.is_active = TRUE AND a.role = 'admin'
	)`, hash[:]).Scan(&allowed)
	if err != nil { return false, fmt.Errorf("check administrator session: %w", err) }
	return allowed, nil
}

func adminActorID(tx *sql.Tx, token string) (string, error) {
	hash := sha256.Sum256([]byte(token))
	var actorID string
	err := tx.QueryRow(`SELECT a.id::text FROM account_sessions x
		JOIN accounts a ON a.id = x.account_id
		WHERE x.token_hash = $1 AND x.revoked_at IS NULL
		  AND x.expires_at > now() AND a.is_active = TRUE AND a.role = 'admin'
		FOR UPDATE OF a`, hash[:]).Scan(&actorID)
	if errors.Is(err, sql.ErrNoRows) { return "", errors.New("administrator session required") }
	if err != nil { return "", fmt.Errorf("validate administrator session: %w", err) }
	return actorID, nil
}

func writeAdminAudit(tx *sql.Tx, actorID, targetID, event string, data any) error {
	encoded, err := json.Marshal(data)
	if err != nil { return fmt.Errorf("encode administrator audit data: %w", err) }
	id, err := newUUID()
	if err != nil { return fmt.Errorf("generate administrator audit ID: %w", err) }
	_, err = tx.Exec(`INSERT INTO account_audit_events
		(id, account_id, actor_type, actor_id, event_type, event_data)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, 'admin', $3, $4, $5::jsonb)`,
		id, targetID, actorID, event, string(encoded))
	if err != nil { return fmt.Errorf("write administrator audit event: %w", err) }
	return nil
}

func (s *PostgresStore) ListAdminAccounts(token, query string) ([]AdminAccount, error) {
	if _, err := s.requireAdmin(token); err != nil { return nil, err }
	query = strings.TrimSpace(query)
	rows, err := s.db.Query(`SELECT a.id::text, a.username, a.role, a.is_active, a.created_at,
		COALESCE((SELECT SUM(l.amount_kopecks) FROM account_ledger l WHERE l.account_id = a.id), 0),
		sub.status, sub.plan_id, sub.plan_name, COALESCE(t.bytes_used, 0),
		COALESCE(a.traffic_quota_override_bytes, sub.traffic_quota_bytes),
		a.max_client_mbps_override, (SELECT COUNT(*) FROM account_devices d WHERE d.account_id=a.id AND d.revoked_at IS NULL),
		a.max_active_devices
		FROM accounts a
		LEFT JOIN LATERAL (SELECT s.status, s.plan_id, COALESCE(s.plan_name_snapshot,p.name) AS plan_name,
			s.traffic_quota_bytes FROM subscriptions s LEFT JOIN plans p ON p.id=s.plan_id
			WHERE s.account_id=a.id AND s.status IN ('trial','active','past_due')
			ORDER BY s.starts_at DESC LIMIT 1) sub ON TRUE
		LEFT JOIN traffic_usage t ON t.account_id=a.id AND t.period_start=date_trunc('month',CURRENT_DATE)::date
		WHERE ($1 = '' OR a.username ILIKE '%' || $1 || '%' OR a.id::text = $1)
		ORDER BY a.created_at DESC, a.id LIMIT 200`, query)
	if err != nil { return nil, fmt.Errorf("list administrator accounts: %w", err) }
	defer rows.Close()
	result := make([]AdminAccount, 0)
	for rows.Next() {
		var item AdminAccount
		var status, planID, planName sql.NullString
		var quota sql.NullInt64
		var speed sql.NullInt64
		if err := rows.Scan(&item.ID,&item.Username,&item.Role,&item.Active,&item.CreatedAt,
			&item.BalanceKopecks,&status,&planID,&planName,&item.TrafficUsedBytes,&quota,
			&speed,&item.ActiveDevices,&item.MaxActiveDevices); err != nil {
			return nil, fmt.Errorf("read administrator account: %w", err)
		}
		if status.Valid { item.SubscriptionStatus = &status.String }
		if planID.Valid { item.PlanID = &planID.String }
		if planName.Valid { item.PlanName = &planName.String }
		if quota.Valid { value := quota.Int64; item.TrafficQuotaBytes = &value }
		if speed.Valid { value := int(speed.Int64); item.MaxClientMbps = &value }
		result = append(result,item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate administrator accounts: %w", err) }
	return result,nil
}

func (s *PostgresStore) CreateAdminAccount(token, username, password string) (AdminAccount, error) {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) { return AdminAccount{}, errors.New("invalid username") }
	if len(password) < 12 || len(password) > 72 { return AdminAccount{}, errors.New("password must contain 12-72 bytes") }
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil { return AdminAccount{}, fmt.Errorf("hash account password: %w", err) }
	id, err := newUUID()
	if err != nil { return AdminAccount{}, err }
	tx, err := s.db.Begin()
	if err != nil { return AdminAccount{}, err }
	defer tx.Rollback()
	actorID, err := adminActorID(tx, token)
	if err != nil { return AdminAccount{}, err }
	_, err = tx.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash,is_active,role)
		VALUES($1::uuid,$2,$2,$3,TRUE,'client')`, id, username, string(hash))
	if err != nil { return AdminAccount{}, fmt.Errorf("create client account: %w", err) }
	if err = writeAdminAudit(tx,actorID,id,"account.created",map[string]any{"username":username}); err != nil { return AdminAccount{}, err }
	if err = tx.Commit(); err != nil { return AdminAccount{}, err }
	return AdminAccount{ID:id,Username:username,Role:"client",Active:true,CreatedAt:time.Now().UTC(),MaxActiveDevices:maximumDeviceCount},nil
}

func (s *PostgresStore) UpdateAdminAccount(token, accountID string, update AdminAccountUpdate) (AdminAccount, error) {
	if !isCanonicalUUID(accountID) { return AdminAccount{}, errors.New("invalid account id") }
	if update.Username != nil {
		value := normalizeUsername(*update.Username)
		if !usernamePattern.MatchString(value) { return AdminAccount{}, errors.New("invalid username") }
		update.Username = &value
	}
	if update.TrafficQuotaBytes != nil && *update.TrafficQuotaBytes < 0 { return AdminAccount{}, errors.New("traffic quota cannot be negative") }
	if update.MaxClientMbps != nil && *update.MaxClientMbps < 0 { return AdminAccount{}, errors.New("speed limit cannot be negative") }
	if update.MaxActiveDevices != nil && (*update.MaxActiveDevices < 1 || *update.MaxActiveDevices > maximumDeviceCount) { return AdminAccount{}, errors.New("device limit must be between 1 and 50") }
	tx, err := s.db.Begin()
	if err != nil { return AdminAccount{}, err }
	defer tx.Rollback()
	actorID, err := adminActorID(tx, token)
	if err != nil { return AdminAccount{}, err }
	var beforeRole string
	err = tx.QueryRow("SELECT role FROM accounts WHERE id=$1::uuid FOR UPDATE",accountID).Scan(&beforeRole)
	if errors.Is(err,sql.ErrNoRows) { return AdminAccount{},ErrAdminAccountNotFound }
	if err != nil { return AdminAccount{},err }
	if update.Active != nil && !*update.Active && beforeRole == "admin" {
		var admins int
		if err=tx.QueryRow("SELECT COUNT(*) FROM accounts WHERE role='admin' AND is_active=TRUE").Scan(&admins);err!=nil{return AdminAccount{},err}
		if admins <= 1 { return AdminAccount{},ErrLastAdministrator }
	}
	var username sql.NullString
	if update.Username != nil { username.String=*update.Username; username.Valid=true }
	var active sql.NullBool
	if update.Active != nil { active.Bool=*update.Active; active.Valid=true }
	var quota sql.NullInt64
	if update.TrafficQuotaBytes != nil { quota.Int64=*update.TrafficQuotaBytes; quota.Valid=true }
	var speed sql.NullInt64
	if update.MaxClientMbps != nil { speed.Int64=int64(*update.MaxClientMbps); speed.Valid=true }
	var deviceLimit sql.NullInt64
	if update.MaxActiveDevices != nil { deviceLimit.Int64=int64(*update.MaxActiveDevices); deviceLimit.Valid=true }
	_,err=tx.Exec(`UPDATE accounts SET username=COALESCE($2,username), username_normalized=COALESCE($2,username_normalized),
		is_active=COALESCE($3,is_active), traffic_quota_override_bytes=COALESCE($4,traffic_quota_override_bytes),
		max_client_mbps_override=COALESCE($5,max_client_mbps_override), max_active_devices=COALESCE($6,max_active_devices),
		updated_at=now() WHERE id=$1::uuid`,accountID,nullableString(username),nullableBool(active),nullableInt64(quota),nullableInt64(speed),nullableInt64(deviceLimit))
	if err != nil { return AdminAccount{},fmt.Errorf("update account: %w",err) }
	if update.Active != nil && !*update.Active {
		if _,err=tx.Exec("UPDATE account_sessions SET revoked_at=now() WHERE account_id=$1::uuid AND revoked_at IS NULL",accountID);err!=nil{return AdminAccount{},err}
	}
	if err=writeAdminAudit(tx,actorID,accountID,"account.updated",map[string]any{
		"username_changed":update.Username!=nil,"active_changed":update.Active!=nil,
		"traffic_quota_changed":update.TrafficQuotaBytes!=nil,"speed_limit_changed":update.MaxClientMbps!=nil,
		"device_limit_changed":update.MaxActiveDevices!=nil,
	});err!=nil{return AdminAccount{},err}
	if err=tx.Commit();err!=nil{return AdminAccount{},err}
	var result AdminAccount
	var quota, speed sql.NullInt64
	err=s.db.QueryRow(`SELECT id::text,username,role,is_active,created_at,max_active_devices,
		traffic_quota_override_bytes,max_client_mbps_override FROM accounts WHERE id=$1::uuid`,accountID).
		Scan(&result.ID,&result.Username,&result.Role,&result.Active,&result.CreatedAt,&result.MaxActiveDevices,&quota,&speed)
	if err != nil {
		// The mutation is committed; return a minimal authoritative snapshot
		// rather than turning a successful update into an ambiguous retry.
		result.ID,result.Role=accountID,beforeRole
		if update.Username!=nil { result.Username=*update.Username }
		if update.Active!=nil { result.Active=*update.Active }
		return result,nil
	}
	if quota.Valid { value:=quota.Int64; result.TrafficQuotaBytes=&value }
	if speed.Valid { value:=int(speed.Int64); result.MaxClientMbps=&value }
	return result,nil
}

func (s *PostgresStore) DeactivateAdminAccount(token, accountID string) error {
	_,err:=s.UpdateAdminAccount(token,accountID,AdminAccountUpdate{Active:ptrBool(false)})
	return err
}

func (s *PostgresStore) ResetAdminAccountPassword(token, accountID, password string, revokeSessions bool) error {
	if !isCanonicalUUID(accountID) { return errors.New("invalid account id") }
	if len(password)<12||len(password)>72{return errors.New("password must contain 12-72 bytes")}
	hash,err:=bcrypt.GenerateFromPassword([]byte(password),12);if err!=nil{return err}
	tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
	actorID,err:=adminActorID(tx,token);if err!=nil{return err}
	result,err:=tx.Exec("UPDATE accounts SET password_hash=$2,updated_at=now() WHERE id=$1::uuid",accountID,string(hash))
	if err!=nil{return err};count,err:=result.RowsAffected();if err!=nil{return err};if count!=1{return ErrAdminAccountNotFound}
	if revokeSessions { if _,err=tx.Exec("UPDATE account_sessions SET revoked_at=now() WHERE account_id=$1::uuid AND revoked_at IS NULL",accountID);err!=nil{return err} }
	if err=writeAdminAudit(tx,actorID,accountID,"account.password_reset",map[string]any{"sessions_revoked":revokeSessions});err!=nil{return err}
	return tx.Commit()
}

func (s *PostgresStore) ListAdminPlans(token string) ([]AdminPlan,error) {
	if _,err:=s.requireAdmin(token);err!=nil{return nil,err}
	rows,err:=s.db.Query(`SELECT id,name,monthly_price_kopecks,traffic_quota_bytes,max_client_mbps,is_active,
		included_devices,max_devices,extra_device_monthly_kopecks FROM plans ORDER BY is_active DESC,name,id`)
	if err!=nil{return nil,err};defer rows.Close()
	result:=make([]AdminPlan,0)
	for rows.Next(){var p AdminPlan;var quota,speed sql.NullInt64
		if err=rows.Scan(&p.ID,&p.Name,&p.MonthlyPriceKopecks,&quota,&speed,&p.IsActive,&p.IncludedDevices,&p.MaxDevices,&p.ExtraDeviceMonthlyKopecks);err!=nil{return nil,err}
		if quota.Valid{v:=quota.Int64;p.TrafficQuotaBytes=&v};if speed.Valid{v:=int(speed.Int64);p.MaxClientMbps=&v};result=append(result,p)
	}
	return result,rows.Err()
}

func validateAdminPlan(plan AdminPlan) error {
	plan.ID=strings.TrimSpace(plan.ID);plan.Name=strings.TrimSpace(plan.Name)
	if len(plan.ID)<2||len(plan.ID)>64{return errors.New("tariff ID must contain 2-64 characters")}
	for _,r:=range plan.ID{if !(r>='a'&&r<='z'||r>='0'&&r<='9'||r=='-'||r=='_'){return errors.New("tariff ID must use lowercase letters, digits, hyphens or underscores")}}
	if plan.Name==""||len(plan.Name)>120{return errors.New("tariff name must contain 1-120 characters")}
	if plan.MonthlyPriceKopecks<0{return errors.New("tariff price cannot be negative")}
	if plan.TrafficQuotaBytes!=nil&&*plan.TrafficQuotaBytes<0{return errors.New("traffic quota cannot be negative")}
	if plan.MaxClientMbps!=nil&&*plan.MaxClientMbps<0{return errors.New("speed limit cannot be negative")}
	return nil
}

func (s *PostgresStore) CreateAdminPlan(token string, plan AdminPlan) (AdminPlan,error) {
	if err:=validateAdminPlan(plan);err!=nil{return AdminPlan{},err}
	tx,err:=s.db.Begin();if err!=nil{return AdminPlan{},err};defer tx.Rollback()
	actor,err:=adminActorID(tx,token);if err!=nil{return AdminPlan{},err}
	_,err=tx.Exec(`INSERT INTO plans(id,name,monthly_price_kopecks,traffic_quota_bytes,max_client_mbps,is_active)
		VALUES($1,$2,$3,$4,$5,$6)`,plan.ID,plan.Name,plan.MonthlyPriceKopecks,nullablePointerInt64(plan.TrafficQuotaBytes),nullablePointerInt(plan.MaxClientMbps),plan.IsActive)
	if err!=nil{return AdminPlan{},fmt.Errorf("create tariff: %w",err)}
	if err=writeAdminAudit(tx,actor,"","plan.created",map[string]any{"plan_id":plan.ID,"name":plan.Name,"monthly_price_kopecks":plan.MonthlyPriceKopecks});err!=nil{return AdminPlan{},err}
	if err=tx.Commit();err!=nil{return AdminPlan{},err}
	return s.getAdminPlan(plan.ID)
}

func (s *PostgresStore) UpdateAdminPlan(token, planID string, plan AdminPlan) (AdminPlan,error) {
	plan.ID=planID
	if err:=validateAdminPlan(plan);err!=nil{return AdminPlan{},err}
	tx,err:=s.db.Begin();if err!=nil{return AdminPlan{},err};defer tx.Rollback()
	actor,err:=adminActorID(tx,token);if err!=nil{return AdminPlan{},err}
	result,err:=tx.Exec(`UPDATE plans SET name=$2,monthly_price_kopecks=$3,traffic_quota_bytes=$4,
		max_client_mbps=$5,is_active=$6 WHERE id=$1`,planID,plan.Name,plan.MonthlyPriceKopecks,
		nullablePointerInt64(plan.TrafficQuotaBytes),nullablePointerInt(plan.MaxClientMbps),plan.IsActive)
	if err!=nil{return AdminPlan{},err};count,err:=result.RowsAffected();if err!=nil{return AdminPlan{},err};if count!=1{return AdminPlan{},ErrAdminPlanNotFound}
	if err=writeAdminAudit(tx,actor,"","plan.updated",map[string]any{"plan_id":planID,"name":plan.Name,"monthly_price_kopecks":plan.MonthlyPriceKopecks,"is_active":plan.IsActive});err!=nil{return AdminPlan{},err}
	if err=tx.Commit();err!=nil{return AdminPlan{},err}
	return s.getAdminPlan(planID)
}

func (s *PostgresStore) DeactivateAdminPlan(token, planID string) error {
	tx,err:=s.db.Begin();if err!=nil{return err};defer tx.Rollback()
	actor,err:=adminActorID(tx,token);if err!=nil{return err}
	result,err:=tx.Exec("UPDATE plans SET is_active=FALSE WHERE id=$1",planID);if err!=nil{return err}
	count,err:=result.RowsAffected();if err!=nil{return err};if count!=1{return ErrAdminPlanNotFound}
	if err=writeAdminAudit(tx,actor,"","plan.deactivated",map[string]any{"plan_id":planID});err!=nil{return err}
	return tx.Commit()
}

func (s *PostgresStore) getAdminPlan(planID string) (AdminPlan,error) {
	var p AdminPlan;var quota,speed sql.NullInt64
	err:=s.db.QueryRow(`SELECT id,name,monthly_price_kopecks,traffic_quota_bytes,max_client_mbps,is_active,
		included_devices,max_devices,extra_device_monthly_kopecks FROM plans WHERE id=$1`,planID).
		Scan(&p.ID,&p.Name,&p.MonthlyPriceKopecks,&quota,&speed,&p.IsActive,&p.IncludedDevices,&p.MaxDevices,&p.ExtraDeviceMonthlyKopecks)
	if errors.Is(err,sql.ErrNoRows){return AdminPlan{},ErrAdminPlanNotFound};if err!=nil{return AdminPlan{},err}
	if quota.Valid{v:=quota.Int64;p.TrafficQuotaBytes=&v};if speed.Valid{v:=int(speed.Int64);p.MaxClientMbps=&v}
	return p,nil
}

func (s *PostgresStore) AssignAdminSubscription(token, accountID string, request AdminSubscriptionRequest) (AccountSubscription,error) {
	if !isCanonicalUUID(accountID){return AccountSubscription{},errors.New("invalid account id")}
	if strings.TrimSpace(request.PlanID)==""||request.DurationDays<1||request.DurationDays>3650{return AccountSubscription{},errors.New("plan ID and duration between 1 and 3650 days are required")}
	if request.TrafficQuotaBytes!=nil&&*request.TrafficQuotaBytes<0{return AccountSubscription{},errors.New("traffic quota cannot be negative")}
	tx,err:=s.db.Begin();if err!=nil{return AccountSubscription{},err};defer tx.Rollback()
	actor,err:=adminActorID(tx,token);if err!=nil{return AccountSubscription{},err}
	var username string;var active bool
	err=tx.QueryRow("SELECT username,is_active FROM accounts WHERE id=$1::uuid FOR UPDATE",accountID).Scan(&username,&active)
	if errors.Is(err,sql.ErrNoRows){return AccountSubscription{},ErrAdminAccountNotFound};if err!=nil{return AccountSubscription{},err};if !active{return AccountSubscription{},errors.New("cannot assign a tariff to an inactive account")}
	var name string;var price int64;var quota sql.NullInt64
	err=tx.QueryRow("SELECT name,monthly_price_kopecks,traffic_quota_bytes FROM plans WHERE id=$1 AND is_active=TRUE",request.PlanID).Scan(&name,&price,&quota)
	if errors.Is(err,sql.ErrNoRows){return AccountSubscription{},ErrTariffUnavailable};if err!=nil{return AccountSubscription{},err}
	quotaValue:=request.TrafficQuotaBytes;if quotaValue==nil&&quota.Valid{v:=quota.Int64;quotaValue=&v}
	id,err:=newUUID();if err!=nil{return AccountSubscription{},err}
	var subscription AccountSubscription
	err=tx.QueryRow(`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,auto_renew,billing_price_kopecks,plan_name_snapshot)
		VALUES($1::uuid,$2::uuid,$3,'active',now(),now()+($4::text||' days')::interval,$5,$6,$7,$8)
		RETURNING id::text,plan_id,plan_name_snapshot,status,starts_at,ends_at,auto_renew,billing_price_kopecks`,
		id,accountID,request.PlanID,request.DurationDays,nullablePointerInt64(quotaValue),request.AutoRenew,price,name).
		Scan(&subscription.ID,&subscription.PlanID,&subscription.PlanName,&subscription.Status,&subscription.StartsAt,&subscription.EndsAt,&subscription.AutoRenew,&subscription.PriceKopecks)
	if err!=nil{return AccountSubscription{},fmt.Errorf("assign tariff: %w",err)}
	if err=writeAdminAudit(tx,actor,accountID,"subscription.assigned",map[string]any{"subscription_id":id,"plan_id":request.PlanID,"duration_days":request.DurationDays,"traffic_quota_bytes":quotaValue});err!=nil{return AccountSubscription{},err}
	if err=tx.Commit();err!=nil{return AccountSubscription{},err}
	return subscription,nil
}

func (s *PostgresStore) UpdateAdminSubscription(token, subscriptionID string, update AdminSubscriptionUpdate) (AccountSubscription,error) {
	if !isCanonicalUUID(subscriptionID){return AccountSubscription{},errors.New("invalid subscription id")}
	switch update.Status{case "trial","active","past_due","expired","cancelled":default:return AccountSubscription{},errors.New("invalid subscription status")}
	if update.TrafficQuotaBytes!=nil&&*update.TrafficQuotaBytes<0{return AccountSubscription{},errors.New("traffic quota cannot be negative")}
	tx,err:=s.db.Begin();if err!=nil{return AccountSubscription{},err};defer tx.Rollback()
	actor,err:=adminActorID(tx,token);if err!=nil{return AccountSubscription{},err}
	var accountID string
	err=tx.QueryRow("SELECT account_id::text FROM subscriptions WHERE id=$1::uuid FOR UPDATE",subscriptionID).Scan(&accountID)
	if errors.Is(err,sql.ErrNoRows){return AccountSubscription{},ErrAdminSubscriptionNotFound};if err!=nil{return AccountSubscription{},err}
	var ends any;if update.EndsAt!=nil{ends=*update.EndsAt}
	result,err:=tx.Exec(`UPDATE subscriptions SET status=$2,ends_at=$3,traffic_quota_bytes=$4,auto_renew=$5 WHERE id=$1::uuid`,
		subscriptionID,update.Status,ends,nullablePointerInt64(update.TrafficQuotaBytes),update.AutoRenew)
	if err!=nil{return AccountSubscription{},err};count,err:=result.RowsAffected();if err!=nil{return AccountSubscription{},err};if count!=1{return AccountSubscription{},ErrAdminSubscriptionNotFound}
	var sub AccountSubscription
	err=tx.QueryRow(`SELECT s.id::text,s.plan_id,COALESCE(s.plan_name_snapshot,p.name),s.status,s.starts_at,s.ends_at,s.auto_renew,
		COALESCE(s.billing_price_kopecks,p.monthly_price_kopecks) FROM subscriptions s LEFT JOIN plans p ON p.id=s.plan_id WHERE s.id=$1::uuid`,subscriptionID).
		Scan(&sub.ID,&sub.PlanID,&sub.PlanName,&sub.Status,&sub.StartsAt,&sub.EndsAt,&sub.AutoRenew,&sub.PriceKopecks)
	if err!=nil{return AccountSubscription{},err}
	if err=writeAdminAudit(tx,actor,accountID,"subscription.updated",map[string]any{"subscription_id":subscriptionID,"status":update.Status,"auto_renew":update.AutoRenew,"ends_at":update.EndsAt,"traffic_quota_changed":update.TrafficQuotaBytes!=nil});err!=nil{return AccountSubscription{},err}
	if err=tx.Commit();err!=nil{return AccountSubscription{},err}
	return sub,nil
}

func (s *PostgresStore) requireAdmin(token string) (bool,error) {
	ok,err:=s.IsAdminSession(token);if err!=nil{return false,err};if !ok{return false,errors.New("administrator session required")};return true,nil
}

func nullableString(v sql.NullString) any { if v.Valid{return v.String};return nil }
func nullableBool(v sql.NullBool) any { if v.Valid{return v.Bool};return nil }
func nullableInt64(v sql.NullInt64) any { if v.Valid{return v.Int64};return nil }
func nullablePointerInt64(v *int64) any { if v==nil{return nil};return *v }
func nullablePointerInt(v *int) any { if v==nil{return nil};return *v }
func ptrBool(v bool) *bool { return &v }
