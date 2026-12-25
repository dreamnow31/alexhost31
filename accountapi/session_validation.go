package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var ErrAccountSessionInvalid = errors.New("invalid or expired account session")

type AccountSessionValidator interface {
	ValidateAccountSession(token string) error
}

func (s *Store) ValidateAccountSession(token string) error {
	if _, err := s.SummaryForToken(token); err != nil {
		return fmt.Errorf("%w: %v", ErrAccountSessionInvalid, err)
	}
	return nil
}

func (s *PostgresStore) ValidateAccountSession(token string) error {
	hash := sha256.Sum256([]byte(token))
	var expiresAt time.Time
	var revokedAt sql.NullTime
	var active bool
	err := s.db.QueryRow(`SELECT x.expires_at, x.revoked_at, a.is_active
		FROM account_sessions x
		JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1`, hash[:]).Scan(&expiresAt, &revokedAt, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountSessionInvalid
	}
	if err != nil {
		return fmt.Errorf("validate account session: %w", err)
	}
	if !active || revokedAt.Valid || !time.Now().UTC().Before(expiresAt) {
		return ErrAccountSessionInvalid
	}
	return nil
}
