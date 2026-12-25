package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
)

var ErrBillingHistorySessionInvalid = errors.New("invalid or expired account session")

type BillingHistoryItem struct {
	ID string `json:"id"`
	Kind string `json:"kind"`
	Status string `json:"status"`
	AmountKopecks int64 `json:"amount_kopecks"`
	Currency string `json:"currency"`
	Description string `json:"description"`
	ReferenceType *string `json:"reference_type,omitempty"`
	ReferenceID *string `json:"reference_id,omitempty"`
	Provider *string `json:"provider,omitempty"`
	CreatedAt string `json:"created_at"`
}

type AccountBillingHistory struct {
	Items []BillingHistoryItem `json:"items"`
}

type BillingHistoryStore interface {
	ListAccountBillingHistory(token string) (AccountBillingHistory, error)
}

func (s *PostgresStore) ListAccountBillingHistory(token string) (AccountBillingHistory, error) {
	hash := sha256.Sum256([]byte(token))
	var accountID string
	err := s.db.QueryRow(`SELECT a.id::text
		FROM account_sessions x
		JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1 AND x.revoked_at IS NULL
		  AND x.expires_at>now() AND a.is_active=TRUE`, hash[:]).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountBillingHistory{}, ErrBillingHistorySessionInvalid
	}
	if err != nil {
		return AccountBillingHistory{}, fmt.Errorf("validate billing history session: %w", err)
	}

	rows, err := s.db.Query(`SELECT history.id, history.kind, history.status,
		history.amount_kopecks, history.currency, history.description,
		history.reference_type, history.reference_id, history.provider, history.created_at
		FROM (
			SELECT l.id::text AS id, l.entry_type AS kind, 'completed'::text AS status,
				l.amount_kopecks, l.currency::text AS currency, l.description,
				l.reference_type, l.reference_id, COALESCE(p.provider, '') AS provider,
				l.created_at
			FROM account_ledger l
			LEFT JOIN payments p
				ON l.reference_type='payment' AND l.reference_id=p.id::text
			WHERE l.account_id=$1::uuid
			UNION ALL
			SELECT p.id::text AS id, 'payment'::text AS kind, p.status,
				p.amount_kopecks, p.currency::text AS currency,
				'Payment awaiting confirmation'::text AS description,
				'payment'::text AS reference_type, p.id::text AS reference_id,
				p.provider, p.created_at
			FROM payments p
			WHERE p.account_id=$1::uuid AND p.status<>'confirmed'
		) history
		ORDER BY history.created_at DESC, history.id DESC
		LIMIT 100`, accountID)
	if err != nil {
		return AccountBillingHistory{}, fmt.Errorf("query account billing history: %w", err)
	}
	defer rows.Close()

	result := AccountBillingHistory{Items: make([]BillingHistoryItem, 0)}
	for rows.Next() {
		var item BillingHistoryItem
		var referenceType, referenceID sql.NullString
		var provider string
		var createdAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.Kind, &item.Status, &item.AmountKopecks,
			&item.Currency, &item.Description, &referenceType, &referenceID,
			&provider, &createdAt); err != nil {
			return AccountBillingHistory{}, fmt.Errorf("read account billing history item: %w", err)
		}
		if referenceType.Valid {
			item.ReferenceType = &referenceType.String
		}
		if referenceID.Valid {
			item.ReferenceID = &referenceID.String
		}
		if provider != "" {
			item.Provider = &provider
		}
		if createdAt.Valid {
			item.CreatedAt = createdAt.Time.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
		}
		result.Items = append(result.Items, item)
	}
	if err := rows.Err(); err != nil {
		return AccountBillingHistory{}, fmt.Errorf("iterate account billing history: %w", err)
	}
	return result, nil
}
