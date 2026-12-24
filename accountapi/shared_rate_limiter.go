package accountapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	RateLimitWindow = 15 * time.Minute
	RateLimitMaxAttempts = 5
)

var ErrRateLimitBackendUnavailable = errors.New("shared rate limiter unavailable")

// SharedRateLimiter stores only keyed subject digests; raw identifiers are never persisted.
type SharedRateLimiter struct { store *PostgresStore; key []byte }

func NewSharedRateLimiter(store *PostgresStore, key []byte) (*SharedRateLimiter, error) {
	if store == nil || len(key) < 32 { return nil, errors.New("PostgreSQL store and HMAC key of at least 32 bytes are required") }
	return &SharedRateLimiter{store: store, key: append([]byte(nil), key...)}, nil
}

func (l *SharedRateLimiter) subjectHash(scope, subject string) ([]byte, error) {
	scope, subject = strings.TrimSpace(scope), strings.TrimSpace(subject)
	if scope == "" || len(scope) > 48 || subject == "" || len(subject) > 512 { return nil, errors.New("invalid rate-limit scope or subject") }
	mac := hmac.New(sha256.New, l.key)
	_, _ = mac.Write([]byte(scope)); _, _ = mac.Write([]byte{0}); _, _ = mac.Write([]byte(subject))
	return mac.Sum(nil), nil
}

func (l *SharedRateLimiter) Check(ctx context.Context, scope, subject string) (time.Duration, bool, error) {
	hash, err := l.subjectHash(scope, subject); if err != nil { return 0, false, err }
	var blockedUntil sql.NullTime
	err = l.store.db.QueryRowContext(ctx, `SELECT blocked_until FROM api_rate_limits WHERE scope=$1 AND subject_hash=$2 AND expires_at>now()`, scope, hash).Scan(&blockedUntil)
	if errors.Is(err, sql.ErrNoRows) { return 0, false, nil }
	if err != nil { return 0, false, fmt.Errorf("%w: check counter", ErrRateLimitBackendUnavailable) }
	if !blockedUntil.Valid || !time.Now().UTC().Before(blockedUntil.Time) { return 0, false, nil }
	return time.Until(blockedUntil.Time).Round(time.Second), true, nil
}

func (l *SharedRateLimiter) Fail(ctx context.Context, scope, subject string) error {
	hash, err := l.subjectHash(scope, subject); if err != nil { return err }
	_, err = l.store.db.ExecContext(ctx, `INSERT INTO api_rate_limits
		(scope,subject_hash,window_started_at,attempt_count,blocked_until,expires_at,updated_at)
		VALUES($1,$2,now(),1,NULL,now()+interval '30 minutes',now())
		ON CONFLICT(scope,subject_hash) DO UPDATE SET
		window_started_at=CASE WHEN api_rate_limits.window_started_at <= now()-interval '15 minutes' THEN now() ELSE api_rate_limits.window_started_at END,
		attempt_count=CASE WHEN api_rate_limits.window_started_at <= now()-interval '15 minutes' THEN 1 ELSE api_rate_limits.attempt_count+1 END,
		blocked_until=CASE WHEN api_rate_limits.window_started_at <= now()-interval '15 minutes' THEN NULL
			WHEN api_rate_limits.attempt_count+1 >= 5 THEN now()+interval '15 minutes' ELSE api_rate_limits.blocked_until END,
		expires_at=now()+interval '30 minutes',updated_at=now()`, scope, hash)
	if err != nil { return fmt.Errorf("%w: record failed attempt", ErrRateLimitBackendUnavailable) }
	return nil
}

func (l *SharedRateLimiter) Success(ctx context.Context, scope, subject string) error {
	hash, err := l.subjectHash(scope, subject); if err != nil { return err }
	if _, err = l.store.db.ExecContext(ctx, `DELETE FROM api_rate_limits WHERE scope=$1 AND subject_hash=$2`, scope, hash); err != nil {
		return fmt.Errorf("%w: clear successful subject", ErrRateLimitBackendUnavailable)
	}
	return nil
}

func (s *PostgresStore) CleanupRateLimits(ctx context.Context, batchSize int) (int64, error) {
	if batchSize < 1 || batchSize > 10000 { return 0, errors.New("rate-limit cleanup batch must be 1..10000") }
	result, err := s.db.ExecContext(ctx, `DELETE FROM api_rate_limits WHERE (scope,subject_hash) IN
		(SELECT scope,subject_hash FROM api_rate_limits WHERE expires_at<=now() ORDER BY expires_at LIMIT $1)`, batchSize)
	if err != nil { return 0, fmt.Errorf("cleanup shared rate limits: %w", err) }
	return result.RowsAffected()
}
