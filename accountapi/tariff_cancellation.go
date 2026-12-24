package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
)

var (
	ErrTariffPurchaseAlreadyActivated = errors.New("activated tariff purchase cannot be cancelled")
	ErrTariffRefundIntegrity = errors.New("cancelled tariff purchase has no matching refund")
)

// CancelPendingTariffPurchase atomically cancels an unactivated prepaid purchase
// and restores its exact purchase amount to the account's append-only ledger.
// Repeating the request after a successful cancellation is idempotent.
func (s *PostgresStore) CancelPendingTariffPurchase(token, purchaseID string) (TariffPurchase, error) {
	hash := sha256.Sum256([]byte(token))
	tx, err := s.db.Begin()
	if err != nil {
		return TariffPurchase{}, err
	}
	defer tx.Rollback()

	// Keep the same account -> purchase lock order as purchase and activation.
	var accountID string
	err = tx.QueryRow(`SELECT a.id::text
		FROM account_sessions x JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1 AND x.revoked_at IS NULL
		  AND x.expires_at>now() AND a.is_active=TRUE
		FOR UPDATE OF a`, hash[:]).Scan(&accountID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TariffPurchase{}, errors.New("invalid or expired session")
		}
		return TariffPurchase{}, fmt.Errorf("lock account for tariff cancellation: %w", err)
	}

	var purchase TariffPurchase
	var activated sql.NullTime
	var subscriptionID sql.NullString
	err = tx.QueryRow(`SELECT id::text,plan_id,plan_name_snapshot,status,
		price_kopecks,purchased_at,activated_at,subscription_id::text
		FROM tariff_purchases
		WHERE id=$1::uuid AND account_id=$2::uuid
		FOR UPDATE`, purchaseID, accountID).Scan(
		&purchase.ID, &purchase.PlanID, &purchase.PlanName, &purchase.Status,
		&purchase.PriceKopecks, &purchase.PurchasedAt, &activated, &subscriptionID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return TariffPurchase{}, ErrTariffPurchaseNotFound
	}
	if err != nil {
		return TariffPurchase{}, fmt.Errorf("lock tariff purchase: %w", err)
	}
	if activated.Valid {
		purchase.ActivatedAt = &activated.Time
	}
	if subscriptionID.Valid {
		purchase.SubscriptionID = &subscriptionID.String
	}

	if purchase.Status == "activated" {
		return TariffPurchase{}, ErrTariffPurchaseAlreadyActivated
	}
	if purchase.Status == "cancelled" {
		var refundAmount int64
		var refundRows int
		err = tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount_kopecks),0)
			FROM account_ledger
			WHERE account_id=$1::uuid AND entry_type='refund'
			  AND reference_type='tariff_purchase' AND reference_id=$2`,
			accountID, purchase.ID).Scan(&refundRows, &refundAmount)
		if err != nil {
			return TariffPurchase{}, fmt.Errorf("verify existing tariff refund: %w", err)
		}
		if refundRows != 1 || refundAmount != purchase.PriceKopecks {
			return TariffPurchase{}, ErrTariffRefundIntegrity
		}
		if err = tx.Commit(); err != nil {
			return TariffPurchase{}, err
		}
		return purchase, nil
	}
	if purchase.Status != "pending_activation" {
		return TariffPurchase{}, ErrTariffPurchaseNotFound
	}

	// The unique (reference_type, reference_id, entry_type) constraint is the
	// final duplicate-refund guard; account and purchase row locks serialize races.
	ledgerID, err := newUUID()
	if err != nil {
		return TariffPurchase{}, err
	}
	_, err = tx.Exec(`INSERT INTO account_ledger
		(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
		VALUES($1::uuid,$2::uuid,'refund',$3,'RUB','tariff_purchase',$4,$5)`,
		ledgerID, accountID, purchase.PriceKopecks, purchase.ID,
		"Refund for cancelled prepaid tariff: "+purchase.PlanName,
	)
	if err != nil {
		return TariffPurchase{}, fmt.Errorf("record tariff refund: %w", err)
	}

	result, err := tx.Exec(`UPDATE tariff_purchases
		SET status='cancelled'
		WHERE id=$1::uuid AND account_id=$2::uuid AND status='pending_activation'`,
		purchase.ID, accountID,
	)
	if err != nil {
		return TariffPurchase{}, fmt.Errorf("cancel tariff purchase: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return TariffPurchase{}, err
	}
	if changed != 1 {
		return TariffPurchase{}, errors.New("tariff purchase changed during cancellation")
	}

	auditID, err := newUUID()
	if err != nil {
		return TariffPurchase{}, err
	}
	if _, err = tx.Exec(`INSERT INTO account_audit_events
		(id,account_id,actor_type,actor_id,event_type,event_data)
		VALUES($1::uuid,$2::uuid,'account',$3,'tariff_purchase.cancelled',
			jsonb_build_object('purchase_id',$4::text,'refund_kopecks',$5::bigint))`,
		auditID, accountID, accountID, purchase.ID, purchase.PriceKopecks,
	); err != nil {
		return TariffPurchase{}, fmt.Errorf("audit tariff cancellation: %w", err)
	}

	purchase.Status = "cancelled"
	if err = tx.Commit(); err != nil {
		return TariffPurchase{}, err
	}
	return purchase, nil
}
