package regionagent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ClientConfigurationReconciliationAdapter is a strictly read-only counterpart
// to ClientConfigurationAdapter. Query must inspect authoritative external state;
// it must never prepare, validate, activate, deactivate, revoke, or otherwise
// mutate a remote configuration. Implementations must not infer NotApplied from
// timeouts, connection resets, or missing responses.
type ClientConfigurationReconciliationAdapter interface {
	Capabilities() []AdapterCapability
	Query(context.Context, JournalReconciliationClaim) (ReconciliationOutcome, ClientConfigurationOperationResult, error)
}

// JournalReconciler runs one explicitly requested reconciliation attempt. It is
// deliberately not installed by region-agent startup. A concrete adapter must
// be independently reviewed and verified before any caller enables this path.
type JournalReconciler struct {
	Journal  *PostgresClientConfigurationJournal
	Adapter  ClientConfigurationReconciliationAdapter
	Lease    time.Duration
}

// ReconcileExpired claims an expired operation, performs one authoritative
// read-only query under a renewable fencing lease, and resolves only an Applied
// outcome. NotApplied and Unknown remain pending and are returned as errors.
func (r *JournalReconciler) ReconcileExpired(ctx context.Context, configurationID, operationID string) error {
	if r == nil || r.Journal == nil || r.Adapter == nil {
		return errors.New("regional journal reconciler is not configured")
	}

	claim, err := r.Journal.ClaimExpiredForReconciliation(ctx, configurationID, operationID)
	if err != nil {
		return err
	}

	verifiedVersion := ""
	for _, capability := range r.Adapter.Capabilities() {
		if capability.Mode == claim.Input.ProtocolMode && capability.Verified && strings.TrimSpace(capability.AdapterVersion) != "" {
			verifiedVersion = capability.AdapterVersion
			break
		}
	}
	if verifiedVersion == "" {
		return errors.New("reconciliation adapter has no verified capability for requested mode")
	}

	lease := r.Lease
	if lease == 0 {
		lease = journalExecutionLease
	}
	if lease < 10*time.Second || lease > 5*time.Minute {
		return errors.New("invalid regional reconciliation lease")
	}

	outcome, result, err := r.queryWithLeaseHeartbeat(ctx, claim, lease)
	if err != nil {
		return err
	}
	if outcome == ReconciliationApplied {
		if strings.TrimSpace(result.Status) == "" || strings.TrimSpace(result.AdapterVersion) == "" {
			return errors.New("reconciliation adapter returned incomplete applied-state metadata")
		}
		if result.AdapterVersion != verifiedVersion {
			return errors.New("reconciliation adapter result version does not match verified capability")
		}
	}

	if err := r.Journal.ResolveReconciliation(ctx, claim.OperationID, claim.ExecutionToken, claim.ExecutionGeneration, outcome, result); err != nil {
		return fmt.Errorf("resolve regional reconciliation outcome: %w", err)
	}
	return nil
}

func (r *JournalReconciler) queryWithLeaseHeartbeat(ctx context.Context, claim JournalReconciliationClaim, lease time.Duration) (ReconciliationOutcome, ClientConfigurationOperationResult, error) {
	queryCtx, cancelQuery := context.WithCancel(ctx)
	defer cancelQuery()

	heartbeatCtx, cancelHeartbeat := context.WithCancel(ctx)
	heartbeatDone := make(chan struct{})
	heartbeatErr := make(chan error, 1)
	ticker := time.NewTicker(lease / 3)
	defer ticker.Stop()

	go func() {
		defer close(heartbeatDone)
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				renewCtx, cancel := context.WithTimeout(heartbeatCtx, 5*time.Second)
				err := r.Journal.RenewReconciliationLease(renewCtx, claim.OperationID, claim.ExecutionToken, claim.ExecutionGeneration, lease)
				cancel()
				if err != nil {
					select {
					case heartbeatErr <- err:
					default:
					}
					cancelQuery()
					return
				}
			}
		}
	}()

	outcome, result, queryErr := r.Adapter.Query(queryCtx, claim)
	cancelHeartbeat()
	<-heartbeatDone

	select {
	case err := <-heartbeatErr:
		return "", ClientConfigurationOperationResult{}, fmt.Errorf("%w: reconciliation lease renewal failed: %v", ErrJournalLeaseLost, err)
	default:
	}
	if queryErr != nil {
		return "", ClientConfigurationOperationResult{}, queryErr
	}
	switch outcome {
	case ReconciliationApplied, ReconciliationNotApplied, ReconciliationUnknown:
		return outcome, result, nil
	default:
		return "", ClientConfigurationOperationResult{}, errors.New("reconciliation adapter returned an invalid outcome")
	}
}
