package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RecoverableRegionMoveStore lists durable operations that were interrupted
// before reaching a terminal state.
type RecoverableRegionMoveStore interface {
	ListRecoverableRegionMoves(context.Context, int) ([]RegionMove, error)
}

func (s *PostgresRegionMoveStore) ListRecoverableRegionMoves(ctx context.Context, limit int) ([]RegionMove, error) {
	if s == nil || s.db == nil { return nil, errors.New("region move store is not configured") }
	if limit < 1 || limit > 500 { limit = 100 }
	rows, err := s.db.QueryContext(ctx, `SELECT m.operation_id::text,m.account_id::text,m.source_region_id,
		m.target_region_id,m.idempotency_key,m.status,COALESCE(m.source_remote_ref,''),
		COALESCE(m.target_remote_ref,''),COALESCE(m.failure_code,''),sub.ends_at
		FROM account_region_moves m
		LEFT JOIN LATERAL (
			SELECT ends_at FROM subscriptions
			WHERE account_id=m.account_id AND status IN ('trial','active')
			ORDER BY starts_at DESC LIMIT 1
		) sub ON TRUE
		WHERE m.status IN ('requested','provisioning','verifying','committing','rolling_back')
		ORDER BY m.updated_at ASC LIMIT $1`, limit)
	if err != nil { return nil, fmt.Errorf("list recoverable region moves: %w", err) }
	defer rows.Close()
	moves := make([]RegionMove, 0)
	for rows.Next() {
		var move RegionMove
		var expiry sql.NullTime
		if err := rows.Scan(&move.OperationID,&move.AccountID,&move.SourceRegionID,&move.TargetRegionID,
			&move.IdempotencyKey,&move.Status,&move.SourceRemoteRef,&move.TargetRemoteRef,&move.FailureCode,&expiry); err != nil {
			return nil, fmt.Errorf("read recoverable region move: %w", err)
		}
		if expiry.Valid { move.ExpiresAt = expiry.Time }
		moves = append(moves, move)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate recoverable region moves: %w", err) }
	return moves, nil
}

// RegionMoveRecoveryWorker retries durable operations after restarts and
// temporary region outages. It performs no work until Run is explicitly started.
type RegionMoveRecoveryWorker struct {
	Store RecoverableRegionMoveStore
	Coordinator *RegionMoveCoordinator
	Interval time.Duration
	BatchSize int
	OnError func(error)
	OnProcessed func(int)
}

func (w *RegionMoveRecoveryWorker) Run(ctx context.Context) error {
	if w == nil || w.Store == nil || w.Coordinator == nil { return errors.New("region move recovery worker is not configured") }
	interval := w.Interval
	if interval <= 0 { interval = 30 * time.Second }
	if count, err := w.RunOnce(ctx); err != nil {
		if w.OnError != nil { w.OnError(err) }
	} else if count > 0 && w.OnProcessed != nil { w.OnProcessed(count) }
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done(): return ctx.Err()
		case <-ticker.C:
			if count, err := w.RunOnce(ctx); err != nil {
				if w.OnError != nil { w.OnError(err) }
			} else if count > 0 && w.OnProcessed != nil { w.OnProcessed(count) }
		}
	}
}

func (w *RegionMoveRecoveryWorker) RunOnce(ctx context.Context) (int, error) {
	if w == nil || w.Store == nil || w.Coordinator == nil { return 0, errors.New("region move recovery worker is not configured") }
	limit := w.BatchSize
	if limit <= 0 { limit = 100 }
	moves, err := w.Store.ListRecoverableRegionMoves(ctx, limit)
	if err != nil { return 0, err }
	processed := 0
	var failures int
	for _, move := range moves {
		if ctx.Err() != nil { return processed, ctx.Err() }
		_, moveErr := w.Coordinator.MoveAccount(ctx, move.AccountID, move.TargetRegionID, move.IdempotencyKey)
		processed++
		if moveErr != nil { failures++ }
	}
	if failures > 0 { return processed, fmt.Errorf("%d region move recovery attempt(s) remain pending", failures) }
	return processed, nil
}
