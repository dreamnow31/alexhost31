package accountapi

import (
    "context"
    "database/sql"
    "database/sql/driver"
    "time"
    "errors"
    "fmt"
)

// RegionMoveExecutionLocker serializes remote side effects for one account
// across API requests and recovery workers, including separate API instances.
type RegionMoveExecutionLocker interface {
    AcquireRegionMoveLock(context.Context, string) (lockedContext context.Context, release func(), acquired bool, err error)
}

func (s *PostgresRegionMoveStore) AcquireRegionMoveLock(ctx context.Context, accountID string) (context.Context, func(), bool, error) {
    if s == nil || s.db == nil { return nil, nil, false, errors.New("region move store is not configured") }
    if !clientConfigUUIDPattern.MatchString(accountID) { return nil, nil, false, errors.New("invalid account id") }
    conn, err := s.db.Conn(ctx)
    if err != nil { return nil, nil, false, fmt.Errorf("acquire region move connection: %w", err) }
    var acquired bool
    if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1, 731905))", accountID).Scan(&acquired); err != nil {
        _ = conn.Close()
        return nil, nil, false, fmt.Errorf("acquire region move advisory lock: %w", err)
    }
    if !acquired { _ = conn.Close(); return nil, nil, false, nil }
    release := func() {
        unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
        defer cancel()
        var unlocked bool
        unlockErr := conn.QueryRowContext(unlockCtx, "SELECT pg_advisory_unlock(hashtextextended($1, 731905))", accountID).Scan(&unlocked)
        if unlockErr != nil || !unlocked {
            // Never return a possibly locked session to database/sql's pool.
            _ = conn.Raw(func(any) error { return driver.ErrBadConn })
        }
        _ = conn.Close()
    }
    return context.WithValue(ctx, regionMoveConnContextKey{}, conn), release, true, nil
}

type regionMoveConnContextKey struct{}

type regionMoveDBExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

func (s *PostgresRegionMoveStore) executor(ctx context.Context) regionMoveDBExecutor {
	if conn, ok := ctx.Value(regionMoveConnContextKey{}).(*sql.Conn); ok && conn != nil {
		return conn
	}
	return s.db
}
