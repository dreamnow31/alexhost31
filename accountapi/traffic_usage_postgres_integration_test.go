package accountapi

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPostgresTrafficIntegrationAccumulatesRegionalCounterDeltas(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	_, username := uniqueRegistrationIdentity(t)
	if err := store.CreateUser(username, "correct-horse-battery-42"); err != nil {
		t.Fatal(err)
	}
	var accountID string
	if err := store.db.QueryRow("SELECT id::text FROM accounts WHERE username_normalized=$1", strings.ToLower(username)).Scan(&accountID); err != nil {
		t.Fatal(err)
	}
	regionSuffix, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	regionID := "traffic-" + strings.ReplaceAll(regionSuffix, "-", "")
	bindingID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	remoteRef, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO regions(id,display_name,country_code,api_base_url,is_enabled)
		VALUES($1,'Traffic test region','DE','https://region.invalid',TRUE)`, regionID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO vpn_account_bindings(id,account_id,region_id,remote_account_ref,status)
		VALUES($1::uuid,$2::uuid,$3,$4,'active')`, bindingID, accountID, regionID, remoteRef); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM traffic_usage WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM account_audit_events WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM account_ledger WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM payments WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM subscriptions WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM account_devices WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM account_sessions WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM vpn_account_bindings WHERE id=$1::uuid", bindingID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM regions WHERE id=$1", regionID)
		_, _ = store.db.ExecContext(context.Background(), "DELETE FROM accounts WHERE id=$1::uuid", accountID)
	})

	observedAt := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	sample := RegionalTrafficSample{
		BindingID: bindingID, AccountID: accountID, RegionID: regionID, RemoteAccountRef: remoteRef,
		BillingDownBytes: 100, BillingUpBytes: 200, ObservedAt: observedAt,
	}
	first, err := store.RecordRegionalTrafficSample(context.Background(), sample)
	if err != nil {
		t.Fatal(err)
	}
	if first.DownloadBytes != 100 || first.UploadBytes != 200 || first.TotalBytes != 300 {
		t.Fatalf("first sample delta=%+v, want 100/200/300", first)
	}

	repeated, err := store.RecordRegionalTrafficSample(context.Background(), sample)
	if err != nil {
		t.Fatal(err)
	}
	if repeated.TotalBytes != 0 {
		t.Fatalf("repeated sample delta=%+v, want zero", repeated)
	}

	sample.BillingDownBytes = 150
	sample.BillingUpBytes = 250
	sample.ObservedAt = observedAt.Add(time.Minute)
	next, err := store.RecordRegionalTrafficSample(context.Background(), sample)
	if err != nil {
		t.Fatal(err)
	}
	if next.DownloadBytes != 50 || next.UploadBytes != 50 || next.TotalBytes != 100 {
		t.Fatalf("incremental sample delta=%+v, want 50/50/100", next)
	}

	periodStart := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var bytesUsed int64
	if err := store.db.QueryRow("SELECT bytes_used FROM traffic_usage WHERE account_id=$1::uuid AND period_start=$2::date", accountID, periodStart).Scan(&bytesUsed); err != nil {
		t.Fatal(err)
	}
	if bytesUsed != 400 {
		t.Fatalf("monthly bytes_used=%d, want 400", bytesUsed)
	}

	sample.BillingDownBytes = 175
	sample.BillingUpBytes = 275
	sample.ObservedAt = observedAt.Add(2 * time.Minute)
	const concurrentSamples = 8
	var wg sync.WaitGroup
	deltas := make(chan RegionalTrafficDelta, concurrentSamples)
	errs := make(chan error, concurrentSamples)
	for i := 0; i < concurrentSamples; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			delta, sampleErr := store.RecordRegionalTrafficSample(context.Background(), sample)
			if sampleErr != nil {
				errs <- sampleErr
				return
			}
			deltas <- delta
		}()
	}
	wg.Wait()
	close(deltas)
	close(errs)
	for sampleErr := range errs {
		t.Fatalf("concurrent sample failed: %v", sampleErr)
	}
	var concurrentTotal int64
	for delta := range deltas {
		concurrentTotal += delta.TotalBytes
	}
	if concurrentTotal != 50 {
		t.Fatalf("concurrent samples counted %d bytes, want exactly 50", concurrentTotal)
	}
	if err := store.db.QueryRow("SELECT bytes_used FROM traffic_usage WHERE account_id=$1::uuid AND period_start=$2::date", accountID, periodStart).Scan(&bytesUsed); err != nil {
		t.Fatal(err)
	}
	if bytesUsed != 450 {
		t.Fatalf("monthly bytes_used after concurrent samples=%d, want 450", bytesUsed)
	}

	sample.BillingDownBytes = 174
	sample.ObservedAt = observedAt.Add(3 * time.Minute)
	if _, err := store.RecordRegionalTrafficSample(context.Background(), sample); !errors.Is(err, ErrRegionalTrafficCounterRegression) {
		t.Fatalf("decreased counter error=%v, want regression", err)
	}
	var checkpointDown int64
	if err := store.db.QueryRow("SELECT billing_down_bytes FROM account_region_traffic_counters WHERE binding_id=$1::uuid", bindingID).Scan(&checkpointDown); err != nil {
		t.Fatal(err)
	}
	if checkpointDown != 175 {
		t.Fatalf("checkpoint after rejected regression=%d, want 175", checkpointDown)
	}

	if _, err := store.db.Exec("UPDATE vpn_account_bindings SET status='disabled' WHERE id=$1::uuid", bindingID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRegionalTrafficSample(context.Background(), sample); !errors.Is(err, ErrRegionalTrafficBindingInactive) {
		t.Fatalf("inactive binding error=%v, want inactive binding", err)
	}
}
