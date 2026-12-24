package regionagent

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testReadOnlyReconciliationAdapter struct {
	outcome ReconciliationOutcome
	result  ClientConfigurationOperationResult
	err     error
	calls   int
	claim   JournalReconciliationClaim
}

func (a *testReadOnlyReconciliationAdapter) Capabilities() []AdapterCapability {
	return []AdapterCapability{{Mode: "srtp-wrap-a", AdapterVersion: "reconcile-test-1", Verified: true}}
}

func (a *testReadOnlyReconciliationAdapter) Query(_ context.Context, claim JournalReconciliationClaim) (ReconciliationOutcome, ClientConfigurationOperationResult, error) {
	a.calls++
	a.claim = claim
	return a.outcome, a.result, a.err
}

func TestJournalReconcilerCompletesOnlyAuthoritativeAppliedOutcome(t *testing.T) {
	journal := openRegionAgentJournalIntegration(t)
	ctx := context.Background()
	configID := journalUniqueUUID(t)
	in := ClientConfigurationOperation{
		OperationID: journalUniqueUUID(t), ConfigurationID: configID,
		AccountID: journalUniqueUUID(t), DeviceID: journalUniqueUUID(t),
		RegionID: "journal-reconciler-test", ProtocolMode: "srtp-wrap-a", ConfigVersion: 1,
	}
	t.Cleanup(func() {
		_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid", configID)
		_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid", configID)
	})
	if _, err := journal.Reserve(ctx, "prepare", in); err != nil {
		t.Fatalf("reserve operation: %v", err)
	}
	if _, err := journal.pool.Exec(ctx, "UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid", in.OperationID); err != nil {
		t.Fatal(err)
	}

	adapter := &testReadOnlyReconciliationAdapter{
		outcome: ReconciliationApplied,
		result: ClientConfigurationOperationResult{Status: "active", AdapterVersion: "reconcile-test-1"},
	}
	reconciler := &JournalReconciler{Journal: journal, Adapter: adapter}
	if err := reconciler.ReconcileExpired(ctx, configID, in.OperationID); err != nil {
		t.Fatalf("reconcile applied operation: %v", err)
	}
	if adapter.calls != 1 {
		t.Fatalf("read-only query calls=%d, want 1", adapter.calls)
	}
	if adapter.claim.Input.AccountID != in.AccountID || adapter.claim.Input.DeviceID != in.DeviceID || adapter.claim.Input.RegionID != in.RegionID {
		t.Fatalf("adapter received incomplete persisted request context: %+v", adapter.claim.Input)
	}
	replay, err := journal.Reserve(ctx, "prepare", in)
	if err != nil || !replay.Completed || replay.Result.Status != "active" {
		t.Fatalf("applied reconciliation replay=%+v err=%v", replay, err)
	}
}

func TestJournalReconcilerDoesNotRetryNotAppliedOrUnknown(t *testing.T) {
	for _, outcome := range []ReconciliationOutcome{ReconciliationNotApplied, ReconciliationUnknown} {
		t.Run(string(outcome), func(t *testing.T) {
			journal := openRegionAgentJournalIntegration(t)
			ctx := context.Background()
			configID := journalUniqueUUID(t)
			in := ClientConfigurationOperation{
				OperationID: journalUniqueUUID(t), ConfigurationID: configID,
				AccountID: journalUniqueUUID(t), DeviceID: journalUniqueUUID(t),
				RegionID: "journal-reconciler-negative-test", ProtocolMode: "srtp-wrap-a", ConfigVersion: 1,
			}
			t.Cleanup(func() {
				_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid", configID)
				_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid", configID)
			})
			if _, err := journal.Reserve(ctx, "prepare", in); err != nil {
				t.Fatalf("reserve operation: %v", err)
			}
			if _, err := journal.pool.Exec(ctx, "UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid", in.OperationID); err != nil {
				t.Fatal(err)
			}
			adapter := &testReadOnlyReconciliationAdapter{outcome: outcome}
			reconciler := &JournalReconciler{Journal: journal, Adapter: adapter}
			if err := reconciler.ReconcileExpired(ctx, configID, in.OperationID); err == nil {
				t.Fatal("non-applied outcome unexpectedly succeeded")
			}
			if adapter.calls != 1 {
				t.Fatalf("read-only query calls=%d, want 1", adapter.calls)
			}
			var state string
			if err := journal.pool.QueryRow(ctx, "SELECT state FROM region_agent_operations WHERE operation_id=$1::uuid", in.OperationID).Scan(&state); err != nil {
				t.Fatal(err)
			}
			if state != "pending" {
				t.Fatalf("non-applied outcome changed journal state to %q", state)
			}
			if _, err := journal.Reserve(ctx, "prepare", in); !errors.Is(err, ErrJournalOperationPending) {
				t.Fatalf("operation retry error=%v, want pending rejection", err)
			}
		})
	}
}

func TestJournalReconcilerLeavesOperationPendingOnQueryError(t *testing.T) {
	journal := openRegionAgentJournalIntegration(t)
	ctx := context.Background()
	configID := journalUniqueUUID(t)
	in := ClientConfigurationOperation{
		OperationID: journalUniqueUUID(t), ConfigurationID: configID,
		AccountID: journalUniqueUUID(t), DeviceID: journalUniqueUUID(t),
		RegionID: "journal-reconciler-error-test", ProtocolMode: "srtp-wrap-a", ConfigVersion: 1,
	}
	t.Cleanup(func() {
		_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid", configID)
		_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid", configID)
	})
	if _, err := journal.Reserve(ctx, "prepare", in); err != nil {
		t.Fatalf("reserve operation: %v", err)
	}
	if _, err := journal.pool.Exec(ctx, "UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid", in.OperationID); err != nil {
		t.Fatal(err)
	}
	adapter := &testReadOnlyReconciliationAdapter{err: errors.New("remote state unavailable")}
	reconciler := &JournalReconciler{Journal: journal, Adapter: adapter}
	if err := reconciler.ReconcileExpired(ctx, configID, in.OperationID); err == nil {
		t.Fatal("query failure unexpectedly succeeded")
	}
	var state string
	if err := journal.pool.QueryRow(ctx, "SELECT state FROM region_agent_operations WHERE operation_id=$1::uuid", in.OperationID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("query failure changed journal state to %q", state)
	}
}


func TestJournalReconcilerKeepsMalformedOrInvalidAppliedResultsPending(t *testing.T) {
	tests := []struct {
		name    string
		outcome ReconciliationOutcome
		result  ClientConfigurationOperationResult
	}{
		{
			name:    "applied without status",
			outcome: ReconciliationApplied,
			result:  ClientConfigurationOperationResult{AdapterVersion: "reconcile-test-1"},
		},
		{
			name:    "applied without adapter version",
			outcome: ReconciliationApplied,
			result:  ClientConfigurationOperationResult{Status: "active"},
		},
		{
			name:    "applied with unverified adapter version",
			outcome: ReconciliationApplied,
			result:  ClientConfigurationOperationResult{Status: "active", AdapterVersion: "unverified-version"},
		},
		{
			name:    "invalid outcome",
			outcome: ReconciliationOutcome("maybe"),
			result:  ClientConfigurationOperationResult{Status: "active", AdapterVersion: "reconcile-test-1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			journal := openRegionAgentJournalIntegration(t)
			ctx := context.Background()
			configID := journalUniqueUUID(t)
			in := ClientConfigurationOperation{
				OperationID: journalUniqueUUID(t), ConfigurationID: configID,
				AccountID: journalUniqueUUID(t), DeviceID: journalUniqueUUID(t),
				RegionID: "journal-reconciler-malformed-test", ProtocolMode: "srtp-wrap-a", ConfigVersion: 1,
			}
			t.Cleanup(func() {
				_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid", configID)
				_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid", configID)
			})
			if _, err := journal.Reserve(ctx, "prepare", in); err != nil {
				t.Fatalf("reserve operation: %v", err)
			}
			if _, err := journal.pool.Exec(ctx, "UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid", in.OperationID); err != nil {
				t.Fatal(err)
			}

			adapter := &testReadOnlyReconciliationAdapter{outcome: tt.outcome, result: tt.result}
			reconciler := &JournalReconciler{Journal: journal, Adapter: adapter}
			if err := reconciler.ReconcileExpired(ctx, configID, in.OperationID); err == nil {
				t.Fatal("malformed reconciliation result unexpectedly succeeded")
			}
			if adapter.calls != 1 {
				t.Fatalf("read-only query calls=%d, want 1", adapter.calls)
			}

			var state string
			if err := journal.pool.QueryRow(ctx, "SELECT state FROM region_agent_operations WHERE operation_id=$1::uuid", in.OperationID).Scan(&state); err != nil {
				t.Fatal(err)
			}
			if state != "pending" {
				t.Fatalf("malformed reconciliation result changed journal state to %q", state)
			}
		})
	}
}


type blockingReadOnlyReconciliationAdapter struct {
	calls int
}

func (a *blockingReadOnlyReconciliationAdapter) Capabilities() []AdapterCapability {
	return []AdapterCapability{{Mode: "srtp-wrap-a", AdapterVersion: "reconcile-test-1", Verified: true}}
}

func (a *blockingReadOnlyReconciliationAdapter) Query(ctx context.Context, _ JournalReconciliationClaim) (ReconciliationOutcome, ClientConfigurationOperationResult, error) {
	a.calls++
	<-ctx.Done()
	return "", ClientConfigurationOperationResult{}, ctx.Err()
}

func TestJournalReconcilerStopsQueryWhenFencingLeaseIsLost(t *testing.T) {
	journal := openRegionAgentJournalIntegration(t)
	ctx := context.Background()
	configID := journalUniqueUUID(t)
	in := ClientConfigurationOperation{
		OperationID: journalUniqueUUID(t), ConfigurationID: configID,
		AccountID: journalUniqueUUID(t), DeviceID: journalUniqueUUID(t),
		RegionID: "journal-reconciler-lease-loss-test", ProtocolMode: "srtp-wrap-a", ConfigVersion: 1,
	}
	t.Cleanup(func() {
		_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_operations WHERE configuration_id=$1::uuid", configID)
		_, _ = journal.pool.Exec(context.Background(), "DELETE FROM region_agent_config_versions WHERE configuration_id=$1::uuid", configID)
	})
	if _, err := journal.Reserve(ctx, "prepare", in); err != nil {
		t.Fatalf("reserve operation: %v", err)
	}
	if _, err := journal.pool.Exec(ctx, "UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid", in.OperationID); err != nil {
		t.Fatal(err)
	}

	adapter := &blockingReadOnlyReconciliationAdapter{}
	reconciler := &JournalReconciler{Journal: journal, Adapter: adapter, Lease: 10 * time.Second}
	leaseExpired := make(chan error, 1)
	go func() {
		time.Sleep(4 * time.Second)
		_, err := journal.pool.Exec(context.Background(), "UPDATE region_agent_operations SET execution_lease_expires_at=now()-interval '1 second' WHERE operation_id=$1::uuid", in.OperationID)
		leaseExpired <- err
	}()

	err := reconciler.ReconcileExpired(ctx, configID, in.OperationID)
	if updateErr := <-leaseExpired; updateErr != nil {
		t.Fatalf("expire reconciliation lease: %v", updateErr)
	}
	if !errors.Is(err, ErrJournalLeaseLost) {
		t.Fatalf("reconciliation error=%v, want ErrJournalLeaseLost", err)
	}
	if adapter.calls != 1 {
		t.Fatalf("read-only query calls=%d, want 1", adapter.calls)
	}
	var state string
	if err := journal.pool.QueryRow(ctx, "SELECT state FROM region_agent_operations WHERE operation_id=$1::uuid", in.OperationID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "pending" {
		t.Fatalf("lease loss changed journal state to %q", state)
	}
}
