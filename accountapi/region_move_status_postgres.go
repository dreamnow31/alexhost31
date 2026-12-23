package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// RegionMoveStatusStore retrieves the latest operation belonging to one account.
type RegionMoveStatusStore interface {
	LatestRegionMove(context.Context, string) (RegionMove, error)
}

func (s *PostgresRegionMoveStore) LatestRegionMove(ctx context.Context, accountID string) (RegionMove, error) {
	if s == nil || s.db == nil { return RegionMove{}, errors.New("region move store is not configured") }
	if !clientConfigUUIDPattern.MatchString(accountID) { return RegionMove{}, errors.New("invalid account id") }
	var move RegionMove
	var expiry sql.NullTime
	err := s.executor(ctx).QueryRowContext(ctx, `SELECT operation_id::text,account_id::text,source_region_id,target_region_id,
		idempotency_key,status,COALESCE(source_remote_ref,''),COALESCE(target_remote_ref,''),
		COALESCE(failure_code,''),(SELECT ends_at FROM subscriptions
			WHERE account_id=m.account_id AND status IN ('trial','active')
			ORDER BY starts_at DESC LIMIT 1)
		FROM account_region_moves m WHERE account_id=$1::uuid
		ORDER BY updated_at DESC LIMIT 1`, accountID).Scan(&move.OperationID,&move.AccountID,&move.SourceRegionID,
		&move.TargetRegionID,&move.IdempotencyKey,&move.Status,&move.SourceRemoteRef,&move.TargetRemoteRef,
		&move.FailureCode,&expiry)
	if errors.Is(err, sql.ErrNoRows) { return RegionMove{}, ErrRegionMoveNotFound }
	if err != nil { return RegionMove{}, fmt.Errorf("load latest region move: %w", err) }
	if expiry.Valid { move.ExpiresAt = expiry.Time }
	return move, nil
}
