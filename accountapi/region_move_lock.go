package accountapi

import (
    "context"
    "errors"
    "fmt"
)

// RegionMoveExecutionLocker serializes remote side effects for one account
// across API requests and recovery workers, including separate API instances.
type RegionMoveExecutionLocker interface {
    AcquireRegionMoveLock(context.Context, string) (release func(), acquired bool, err error)
}

func (s *PostgresRegionMoveStore) AcquireRegionMoveLock(ctx context.Context, accountID string) (func(), bool, error) {
    if s == nil || s.db == nil { return nil, false, errors.New("region move store is not configured") }
    if !clientConfigUUIDPattern.MatchString(accountID) { return nil, false, errors.New("invalid account id") }
    conn, err := s.db.Conn(ctx)
    if err != nil { return nil, false, fmt.Errorf("acquire region move connection: %w", err) }
    var acquired bool
    if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1, 731905))", accountID).Scan(&acquired); err != nil {
        _ = conn.Close()
        return nil, false, fmt.Errorf("acquire region move advisory lock: %w", err)
    }
    if !acquired { _ = conn.Close(); return nil, false, nil }
    release := func() {
        var unlocked bool
        _ = conn.QueryRowContext(context.Background(), "SELECT pg_advisory_unlock(hashtextextended($1, 731905))", accountID).Scan(&unlocked)
        _ = conn.Close()
    }
    return release, true, nil
}
