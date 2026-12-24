package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// BillingHistoryItem is a normalized ledger or payment event for the account timeline.
// AmountKopecks preserves the signed ledger value; pending payment intents are positive.
type BillingHistoryItem struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"`
	Status         string    `json:"status"`
	AmountKopecks  int64     `json:"amount_kopecks"`
	Currency       string    `json:"currency"`
	Description    string    `json:"description"`
	ReferenceType  string    `json:"reference_type,omitempty"`
	ReferenceID    string    `json:"reference_id,omitempty"`
	Provider       string    `json:"provider,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type BillingHistory struct {
	Items []BillingHistoryItem `json:"items"`
}

type BillingHistoryStore interface {
	ListBillingHistory(token string, limit int) (BillingHistory, error)
}

func (s *PostgresStore) ListBillingHistory(token string, limit int) (BillingHistory, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	tokenHash := sha256.Sum256([]byte(token))
	var accountID string
	err := s.db.QueryRow(`SELECT a.id::text
		FROM account_sessions s
		JOIN accounts a ON a.id = s.account_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL
		  AND s.expires_at > now() AND a.is_active = TRUE`, tokenHash[:]).Scan(&accountID)
	if err != nil {
		return BillingHistory{}, errors.New("invalid or expired session")
	}

	rows, err := s.db.Query(`
		SELECT id, kind, status, amount_kopecks, currency, description,
		       reference_type, reference_id, provider, created_at
		FROM (
			SELECT l.id::text AS id, l.entry_type AS kind, 'completed'::text AS status,
			       l.amount_kopecks, l.currency::text AS currency, l.description,
			       l.reference_type, l.reference_id, ''::text AS provider, l.created_at
			FROM account_ledger l
			WHERE l.account_id = $1::uuid
			UNION ALL
			SELECT p.id::text AS id, 'payment'::text AS kind, p.status,
			       p.amount_kopecks, p.currency::text AS currency,
			       CASE p.status
			         WHEN 'pending' THEN 'Ожидает оплаты'
			         WHEN 'manual_review' THEN 'Проверяется вручную'
			         WHEN 'failed' THEN 'Платёж не выполнен'
			         WHEN 'cancelled' THEN 'Платёж отменён'
			         WHEN 'refunded' THEN 'Платёж возвращён'
			         ELSE 'Платёж'
			       END AS description,
			       'payment'::text AS reference_type, p.id::text AS reference_id,
			       p.provider, COALESCE(p.confirmed_at, p.created_at) AS created_at
			FROM payments p
			WHERE p.account_id = $1::uuid
			  AND NOT (
			    p.status IN ('confirmed', 'refunded')
			    AND EXISTS (
			      SELECT 1 FROM account_ledger l
			      WHERE l.account_id = p.account_id
			        AND l.reference_type = 'payment'
			        AND l.reference_id = p.id::text
			        AND l.entry_type IN ('top_up', 'refund')
			    )
			  )
		) history
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, accountID, limit)
	if err != nil {
		return BillingHistory{}, fmt.Errorf("query account billing history: %w", err)
	}
	defer rows.Close()

	result := BillingHistory{Items: make([]BillingHistoryItem, 0)}
	for rows.Next() {
		var item BillingHistoryItem
		if err := rows.Scan(&item.ID, &item.Kind, &item.Status, &item.AmountKopecks,
			&item.Currency, &item.Description, &item.ReferenceType, &item.ReferenceID,
			&item.Provider, &item.CreatedAt); err != nil {
			return BillingHistory{}, fmt.Errorf("scan account billing history: %w", err)
		}
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return BillingHistory{}, fmt.Errorf("read account billing history: %w", err)
	}
	return result, nil
}

var _ BillingHistoryStore = (*PostgresStore)(nil)

// Keep database/sql referenced in this file's compile-time contract on all supported builds.
var _ *sql.DB
