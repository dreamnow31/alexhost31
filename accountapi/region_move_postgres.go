package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PostgresRegionMoveStore persists migration intent and binding changes. The
// account row lock serializes competing relocations for the same account.
type PostgresRegionMoveStore struct { db *sql.DB }

func NewPostgresRegionMoveStore(store *PostgresStore) (*PostgresRegionMoveStore, error) {
	if store == nil || store.db == nil { return nil, errors.New("PostgreSQL account store is required") }
	return &PostgresRegionMoveStore{db: store.db}, nil
}

func (s *PostgresRegionMoveStore) BeginRegionMove(ctx context.Context, accountID, targetRegionID, idempotencyKey string) (RegionMove, error) {
	if s == nil || s.db == nil { return RegionMove{}, errors.New("region move store is not configured") }
	if !clientConfigUUIDPattern.MatchString(accountID) || !regionIDPattern.MatchString(targetRegionID) ||
		len(idempotencyKey) < 16 || len(idempotencyKey) > 128 {
		return RegionMove{}, errors.New("invalid region move request")
	}
	tx, err := s.executor(ctx).BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return RegionMove{}, fmt.Errorf("begin region move: %w", err) }
	defer tx.Rollback()

	// Repeated requests return the same durable operation. A key cannot be
	// reused to move the same account to a different region.
	var existing RegionMove
	var existingExpiry sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT operation_id::text, account_id::text, source_region_id,
		target_region_id, idempotency_key, status, COALESCE(source_remote_ref,''), COALESCE(target_remote_ref,''),
		COALESCE(failure_code,''), subscription_expires_at, subscription_is_perpetual
		FROM account_region_moves m WHERE account_id=$1::uuid AND idempotency_key=$2`,
		accountID, idempotencyKey).Scan(&existing.OperationID,&existing.AccountID,&existing.SourceRegionID,
		&existing.TargetRegionID,&existing.IdempotencyKey,&existing.Status,&existing.SourceRemoteRef,
		&existing.TargetRemoteRef,&existing.FailureCode,&existingExpiry,&existing.Perpetual)
	if err == nil {
		if existing.TargetRegionID != targetRegionID { return RegionMove{}, ErrRegionMoveConflict }
		if existingExpiry.Valid { existing.ExpiresAt=existingExpiry.Time }
		if err=tx.Commit();err!=nil{return RegionMove{},fmt.Errorf("finish idempotent region move lookup: %w",err)}
		return existing,nil
	}
	if !errors.Is(err,sql.ErrNoRows) { return RegionMove{},fmt.Errorf("load existing region move: %w",err) }

	// Lock the central account so two different idempotency keys cannot start
	// concurrent relocations or race subscription changes.
	var active bool
	err = tx.QueryRowContext(ctx,`SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`,accountID).Scan(&active)
	if errors.Is(err,sql.ErrNoRows)||!active { return RegionMove{},ErrClientConfigSessionInvalid }
	if err!=nil{return RegionMove{},fmt.Errorf("lock account for region move: %w",err)}

	var inFlight string
	err=tx.QueryRowContext(ctx,`SELECT operation_id::text FROM account_region_moves
		WHERE account_id=$1::uuid AND status NOT IN ('completed','rolled_back','failed')
		LIMIT 1 FOR UPDATE`,accountID).Scan(&inFlight)
	if err==nil{return RegionMove{},ErrRegionMoveConflict}
	if !errors.Is(err,sql.ErrNoRows){return RegionMove{},fmt.Errorf("check in-flight region move: %w",err)}

	var pendingSpeedPolicy string
	err=tx.QueryRowContext(ctx,`SELECT operation_id::text FROM account_speed_policy_operations
		WHERE account_id=$1::uuid AND state='pending' LIMIT 1 FOR UPDATE`,accountID).Scan(&pendingSpeedPolicy)
	if err==nil{return RegionMove{},ErrRegionMoveConflict}
	if !errors.Is(err,sql.ErrNoRows){return RegionMove{},fmt.Errorf("check pending account speed policy: %w",err)}

	var subscriptionExpiry sql.NullTime
	err=tx.QueryRowContext(ctx,`SELECT ends_at FROM subscriptions WHERE account_id=$1::uuid
		AND status IN ('trial','active') AND (ends_at IS NULL OR ends_at>now())
		ORDER BY starts_at DESC LIMIT 1 FOR UPDATE`,accountID).Scan(&subscriptionExpiry)
	if errors.Is(err,sql.ErrNoRows){return RegionMove{},ErrClientConfigSubscriptionRequired}
	if err!=nil{return RegionMove{},fmt.Errorf("load active subscription expiry: %w",err)}
	var expiresAt time.Time
	perpetual := !subscriptionExpiry.Valid
	if subscriptionExpiry.Valid {
		expiresAt = subscriptionExpiry.Time
		if !expiresAt.After(time.Now()) { return RegionMove{}, ErrClientConfigSubscriptionRequired }
	}

	var available bool
	err=tx.QueryRowContext(ctx,`SELECT is_enabled AND last_heartbeat_at IS NOT NULL
		AND last_heartbeat_at>=now()-interval '2 minutes'
		AND (capacity_clients=0 OR active_clients + (
			SELECT COUNT(*) FROM account_region_moves pending
			WHERE pending.target_region_id=regions.id
			AND pending.status NOT IN ('completed','rolled_back','failed')
		)<capacity_clients)
		FROM regions WHERE id=$1 FOR UPDATE`,targetRegionID).Scan(&available)
	if errors.Is(err,sql.ErrNoRows)||!available{return RegionMove{},ErrRegionMoveUnavailable}
	if err!=nil{return RegionMove{},fmt.Errorf("check target region availability: %w",err)}

	var sourceRegionID,sourceRemoteRef string
	bindings,err:=tx.QueryContext(ctx,`SELECT region_id,remote_account_ref FROM vpn_account_bindings
		WHERE account_id=$1::uuid AND status='active' ORDER BY updated_at DESC FOR UPDATE`,accountID)
	if err!=nil{return RegionMove{},fmt.Errorf("lock active VPN bindings: %w",err)}
	activeBindings:=0
	for bindings.Next() {
		var regionID,remoteRef string
		if scanErr:=bindings.Scan(&regionID,&remoteRef);scanErr!=nil{bindings.Close();return RegionMove{},fmt.Errorf("read active VPN binding: %w",scanErr)}
		activeBindings++
		if activeBindings==1 { sourceRegionID,sourceRemoteRef=regionID,remoteRef }
	}
	rowsErr:=bindings.Err()
	_ = bindings.Close()
	if rowsErr!=nil{return RegionMove{},fmt.Errorf("iterate active VPN bindings: %w",rowsErr)}
	if activeBindings==0{return RegionMove{},ErrRegionBindingNotFound}
	if activeBindings!=1{return RegionMove{},errors.New("account has multiple active VPN region bindings; manual reconciliation is required")}
	if sourceRegionID==targetRegionID{return RegionMove{},errors.New("account is already assigned to the requested region")}

	operationID,err:=newUUID();if err!=nil{return RegionMove{},err}
	_,err=tx.ExecContext(ctx,`INSERT INTO account_region_moves
		(operation_id,account_id,source_region_id,target_region_id,idempotency_key,status,source_remote_ref,subscription_expires_at,subscription_is_perpetual)
		VALUES($1::uuid,$2::uuid,$3,$4,$5,'requested',$6,$7,$8)`,
		operationID,accountID,sourceRegionID,targetRegionID,idempotencyKey,sourceRemoteRef,nullTimeValue(subscriptionExpiry),perpetual)
	if err!=nil{return RegionMove{},fmt.Errorf("create region move journal: %w",err)}
	if err=tx.Commit();err!=nil{return RegionMove{},fmt.Errorf("commit region move request: %w",err)}
	return RegionMove{OperationID:operationID,AccountID:accountID,SourceRegionID:sourceRegionID,
		TargetRegionID:targetRegionID,IdempotencyKey:idempotencyKey,Status:regionMoveRequested,
		SourceRemoteRef:sourceRemoteRef,ExpiresAt:expiresAt,Perpetual:perpetual},nil
}

func (s *PostgresRegionMoveStore) SaveRegionMoveProgress(ctx context.Context, move RegionMove) error {
	if s==nil||s.db==nil{return errors.New("region move store is not configured")}
	result,err:=s.executor(ctx).ExecContext(ctx,`UPDATE account_region_moves SET status=$1,
		target_remote_ref=NULLIF($2,''),failure_code=NULLIF($3,''),updated_at=now()
		WHERE operation_id=$4::uuid AND account_id=$5::uuid AND target_region_id=$6`,
		move.Status,move.TargetRemoteRef,move.FailureCode,move.OperationID,move.AccountID,move.TargetRegionID)
	if err!=nil{return fmt.Errorf("save region move progress: %w",err)}
	n,err:=result.RowsAffected();if err!=nil{return err};if n!=1{return ErrRegionMoveNotFound}
	return nil
}

func (s *PostgresRegionMoveStore) CompleteRegionMove(ctx context.Context, move RegionMove) error {
	if s==nil||s.db==nil{return errors.New("region move store is not configured")}
	tx,err:=s.executor(ctx).BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelSerializable})
	if err!=nil{return fmt.Errorf("begin region move completion: %w",err)}
	defer tx.Rollback()
	var status string
	err=tx.QueryRowContext(ctx,`SELECT status FROM account_region_moves
		WHERE operation_id=$1::uuid AND account_id=$2::uuid FOR UPDATE`,move.OperationID,move.AccountID).Scan(&status)
	if errors.Is(err,sql.ErrNoRows){return ErrRegionMoveNotFound}
	if err!=nil{return fmt.Errorf("lock region move journal: %w",err)}
	if status==regionMoveCompleted{return tx.Commit()}
	if status!=regionMoveCommitting{return ErrRegionMoveConflict}
	if move.TargetRemoteRef==""||move.TargetRemoteRef!=move.AccountID{return errors.New("verified target account reference is invalid")}

	bindingID,err:=newUUID()
	if err!=nil{return err}
	_,err=tx.ExecContext(ctx,`INSERT INTO vpn_account_bindings
		(id,account_id,region_id,remote_account_ref,status)
		VALUES($1::uuid,$2::uuid,$3,$4,'active')
		ON CONFLICT(account_id,region_id) DO UPDATE SET
		remote_account_ref=EXCLUDED.remote_account_ref,status='active',updated_at=now()`,
		bindingID,move.AccountID,move.TargetRegionID,move.TargetRemoteRef)
	if err!=nil{return fmt.Errorf("activate target VPN binding: %w",err)}
	result,err:=tx.ExecContext(ctx,`UPDATE vpn_account_bindings SET status='disabled',updated_at=now()
		WHERE account_id=$1::uuid AND region_id=$2 AND remote_account_ref=$3 AND status='active'`,
		move.AccountID,move.SourceRegionID,move.SourceRemoteRef)
	if err!=nil{return fmt.Errorf("disable source VPN binding: %w",err)}
	n,err:=result.RowsAffected();if err!=nil{return err};if n!=1{return errors.New("source VPN binding changed during region move")}
	result,err=tx.ExecContext(ctx,`UPDATE account_region_moves SET status='completed',failure_code=NULL,
		completed_at=now(),updated_at=now() WHERE operation_id=$1::uuid AND status='committing'`,move.OperationID)
	if err!=nil{return fmt.Errorf("complete region move journal: %w",err)}
	n,err=result.RowsAffected();if err!=nil{return err};if n!=1{return ErrRegionMoveConflict}
	if err=tx.Commit();err!=nil{return fmt.Errorf("commit region binding switch: %w",err)}
	return nil
}


func nullTimeValue(value sql.NullTime) any {
	if !value.Valid { return nil }
	return value.Time
}
