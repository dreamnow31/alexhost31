package accountapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrRegionMoveNotFound = errors.New("region move not found")
	ErrRegionMoveConflict = errors.New("region move idempotency conflict")
	ErrRegionMoveUnavailable = errors.New("target region is unavailable")
)

const (
	regionMoveRequested = "requested"
	regionMoveProvisioning = "provisioning"
	regionMoveVerifying = "verifying"
	regionMoveCommitting = "committing"
	regionMoveCompleted = "completed"
	regionMoveRollingBack = "rolling_back"
	regionMoveRolledBack = "rolled_back"
	regionMoveFailed = "failed"
)

// RegionMove is the durable, non-secret state of one account relocation.
// The account's subscription, balance, ledger and device records are not copied:
// they remain attached to AccountID in the central database.
type RegionMove struct {
	OperationID string `json:"operation_id"`
	AccountID string `json:"-"`
	SourceRegionID string `json:"source_region_id"`
	TargetRegionID string `json:"target_region_id"`
	IdempotencyKey string `json:"-"`
	Status string `json:"status"`
	SourceRemoteRef string `json:"-"`
	TargetRemoteRef string `json:"-"`
	ExpiresAt time.Time `json:"expires_at"`
	Perpetual bool `json:"-"`
	FailureCode string `json:"failure_code,omitempty"`
}

// RegionMoveStore methods must use transactions for BeginRegionMove and
// CompleteRegionMove. Progress writes must be idempotent and durable.
type RegionMoveStore interface {
	BeginRegionMove(context.Context, string, string, string) (RegionMove, error)
	SaveRegionMoveProgress(context.Context, RegionMove) error
	CompleteRegionMove(context.Context, RegionMove) error
}

// RegionMoveAgentResolver returns the region-scoped account API client.
type RegionMoveAgentResolver interface {
	RegionalAccountAgentForRegion(string) (RegionalAccountAgent, error)
}

// RegionMoveCoordinator provisions and verifies the destination before it
// disables the source. It never handles or persists client passwords.
type RegionMoveCoordinator struct {
	Store RegionMoveStore
	Agents RegionMoveAgentResolver
}

// RequestAccountMove validates and durably queues a customer move without
// performing network calls in the HTTP request. The recovery worker executes it.
func (c *RegionMoveCoordinator) RequestAccountMove(ctx context.Context, accountID, targetRegionID, idempotencyKey string) (RegionMove, error) {
	if c == nil || c.Store == nil { return RegionMove{}, errors.New("region move coordinator is not configured") }
	accountID = strings.TrimSpace(accountID)
	targetRegionID = strings.TrimSpace(targetRegionID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if !clientConfigUUIDPattern.MatchString(accountID) || !regionIDPattern.MatchString(targetRegionID) ||
		len(idempotencyKey) < 16 || len(idempotencyKey) > 128 {
		return RegionMove{}, errors.New("invalid region move request")
	}
	return c.Store.BeginRegionMove(ctx, accountID, targetRegionID, idempotencyKey)
}

func (c *RegionMoveCoordinator) MoveAccount(ctx context.Context, accountID, targetRegionID, idempotencyKey string) (RegionMove, error) {
	if c == nil || c.Store == nil || c.Agents == nil {
		return RegionMove{}, errors.New("region move coordinator is not configured")
	}
	accountID = strings.TrimSpace(accountID)
	targetRegionID = strings.TrimSpace(targetRegionID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if !clientConfigUUIDPattern.MatchString(accountID) || !regionIDPattern.MatchString(targetRegionID) ||
		len(idempotencyKey) < 16 || len(idempotencyKey) > 128 {
		return RegionMove{}, errors.New("invalid region move request")
	}
	if locker, ok := c.Store.(RegionMoveExecutionLocker); ok {
		lockedCtx, release, acquired, lockErr := locker.AcquireRegionMoveLock(ctx, accountID)
		if lockErr != nil { return RegionMove{}, lockErr }
		if !acquired { return RegionMove{}, ErrRegionMoveConflict }
		if lockedCtx == nil { release(); return RegionMove{}, errors.New("region move lock returned no execution context") }
		ctx = lockedCtx
		defer release()
	}
	move, err := c.Store.BeginRegionMove(ctx, accountID, targetRegionID, idempotencyKey)
	if err != nil { return RegionMove{}, err }
	if move.Status == regionMoveCompleted || move.Status == regionMoveRolledBack {
		return move, nil
	}
	if move.Status == regionMoveRollingBack {
		return c.rollback(ctx, move, errors.New("resuming interrupted rollback"))
	}
	if move.Status == regionMoveFailed {
		return move, errors.New("region move is in a terminal failed state")
	}
	if move.AccountID != accountID || move.TargetRegionID != targetRegionID || move.IdempotencyKey != idempotencyKey {
		return RegionMove{}, ErrRegionMoveConflict
	}
	if move.Perpetual != move.ExpiresAt.IsZero() {
		return c.rollback(ctx, move, errors.New("subscription expiry snapshot is missing or inconsistent"))
	}
	if !move.Perpetual && !move.ExpiresAt.After(time.Now()) {
		return c.rollback(ctx, move, errors.New("account subscription expiry is not valid"))
	}

	targetAgent, err := c.Agents.RegionalAccountAgentForRegion(move.TargetRegionID)
	if err != nil { return c.rollback(ctx, move, errors.New("target region agent unavailable")) }
	sourceAgent := RegionalAccountAgent(nil)
	if move.SourceRegionID != "" && move.SourceRemoteRef != "" {
		sourceAgent, err = c.Agents.RegionalAccountAgentForRegion(move.SourceRegionID)
		if err != nil { return c.rollback(ctx, move, errors.New("source region agent unavailable")) }
	}

	if move.TargetRemoteRef == "" {
		move.Status = regionMoveProvisioning
		// The regional agent uses the central account UUID as its deterministic
		// remote reference. Persist it before the network call so an ambiguous
		// timeout can still be compensated safely.
		move.TargetRemoteRef = move.AccountID
		if err = c.Store.SaveRegionMoveProgress(ctx, move); err != nil { return move, err }
		status, provisionErr := targetAgent.ProvisionAccount(ctx, move.TargetRegionID, move.AccountID, move.ExpiresAt)
		if provisionErr != nil { return c.rollback(ctx, move, provisionErr) }
		if status.AccountRef != move.AccountID || status.Status != "active" || !regionalExpirySatisfies(status.ExpiresAt, move.ExpiresAt) {
			return c.rollback(ctx, move, errors.New("target agent did not confirm the requested active account"))
		}
		move.TargetRemoteRef = status.AccountRef
	}
	move.Status = regionMoveVerifying
	if err = c.Store.SaveRegionMoveProgress(ctx, move); err != nil {
		_ = targetAgent.SetAccountActive(ctx, move.TargetRegionID, move.TargetRemoteRef, false)
		return move, errors.New("could not persist target account reference")
	}
	verified, err := targetAgent.AccountStatus(ctx, move.TargetRegionID, move.TargetRemoteRef)
	if err != nil { return c.rollback(ctx, move, err) }
	if verified.AccountRef != move.TargetRemoteRef || verified.Status != "active" || !regionalExpirySatisfies(verified.ExpiresAt, move.ExpiresAt) {
		return c.rollback(ctx, move, errors.New("target account verification failed"))
	}

	move.Status = regionMoveCommitting
	if err = c.Store.SaveRegionMoveProgress(ctx, move); err != nil { return move, err }
	if sourceAgent != nil {
		if err = sourceAgent.SetAccountActive(ctx, move.SourceRegionID, move.SourceRemoteRef, false); err != nil {
			return c.rollback(ctx, move, fmt.Errorf("could not disable source account: %w", err))
		}
	}
	if err = c.Store.CompleteRegionMove(ctx, move); err != nil {
		// A database connection can fail after PostgreSQL has committed. Read
		// the durable journal before compensating remote state; never undo a
		// relocation whose central transaction actually succeeded.
		statusStore, supportsStatus := c.Store.(RegionMoveStatusStore)
		if !supportsStatus { return move, errors.New("central commit outcome is unknown; recovery must verify the journal before compensation") }
		persisted, statusErr := statusStore.LatestRegionMove(ctx, move.AccountID)
		if statusErr != nil { return move, errors.New("central commit outcome is unknown; recovery must verify the journal before compensation") }
		if persisted.OperationID == move.OperationID && persisted.Status == regionMoveCompleted {
			move.Status = regionMoveCompleted
			move.FailureCode = ""
			return move, nil
		}
		// The journal confirms the commit did not complete. Restore the source
		// first, then compensate the destination.
		if sourceAgent != nil {
			if restoreErr := sourceAgent.SetAccountActive(ctx, move.SourceRegionID, move.SourceRemoteRef, true); restoreErr != nil {
				move.Status = regionMoveRollingBack
				move.FailureCode = "source_restore_pending"
				_ = c.Store.SaveRegionMoveProgress(ctx, move)
				return move, errors.New("central commit failed; source restoration remains pending")
			}
		}
		return c.rollback(ctx, move, errors.New("central region binding commit failed"))
	}
	move.Status = regionMoveCompleted
	move.FailureCode = ""
	return move, nil
}

func (c *RegionMoveCoordinator) rollback(ctx context.Context, move RegionMove, cause error) (RegionMove, error) {
	move.Status = regionMoveRollingBack
	move.FailureCode = "remote_operation_failed"
	if err := c.Store.SaveRegionMoveProgress(ctx, move); err != nil {
		return move, errors.New("region move failed and rollback journal could not be saved")
	}
	// Restore the source before deactivating the destination. This also covers
	// ambiguous network timeouts on source deactivation and is safe to retry.
	if move.SourceRegionID != "" && move.SourceRemoteRef != "" {
		source, err := c.Agents.RegionalAccountAgentForRegion(move.SourceRegionID)
		if err != nil {
			move.FailureCode = "source_restore_pending"
			_ = c.Store.SaveRegionMoveProgress(ctx, move)
			return move, errors.New("source restoration is pending; destination remains available")
		}
		if err = source.SetAccountActive(ctx, move.SourceRegionID, move.SourceRemoteRef, true); err != nil {
			move.FailureCode = "source_restore_pending"
			_ = c.Store.SaveRegionMoveProgress(ctx, move)
			return move, errors.New("source restoration is pending; destination remains available")
		}
	}
	if move.TargetRemoteRef != "" {
		agent, err := c.Agents.RegionalAccountAgentForRegion(move.TargetRegionID)
		if err != nil {
			move.FailureCode = "target_deactivation_pending"
			_ = c.Store.SaveRegionMoveProgress(ctx, move)
			return move, errors.New("target deactivation is pending; retry is required")
		}
		if err = agent.SetAccountActive(ctx, move.TargetRegionID, move.TargetRemoteRef, false); err != nil && !errors.Is(err, ErrRegionalAccountNotFound) {
			move.FailureCode = "target_deactivation_pending"
			_ = c.Store.SaveRegionMoveProgress(ctx, move)
			return move, errors.New("target deactivation is pending; retry is required")
		}
	}
	move.Status = regionMoveRolledBack
	move.FailureCode = ""
	if err := c.Store.SaveRegionMoveProgress(ctx, move); err != nil {
		return move, errors.New("remote rollback succeeded but journal finalization failed")
	}
	return move, cause
}

func regionalExpirySatisfies(actual, requested time.Time) bool {
	if requested.IsZero() {
		return actual.IsZero()
	}
	return !actual.IsZero() && actual.Unix() >= requested.Unix()
}
