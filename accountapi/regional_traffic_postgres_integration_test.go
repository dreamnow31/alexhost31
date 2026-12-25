package accountapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type regionalTrafficIntegrationFixture struct {
	accountID string
	regionID string
	remoteRef string
	token string
	sessionID string
}

func createRegionalTrafficIntegrationFixture(t *testing.T, store *PostgresStore) regionalTrafficIntegrationFixture {
	t.Helper()
	accountID, err := newUUID()
	if err != nil { t.Fatal(err) }
	compact := strings.ReplaceAll(accountID, "-", "")
	fixture := regionalTrafficIntegrationFixture{
		accountID: accountID,
		regionID: "rt-" + compact[:16],
		remoteRef: "remote-" + compact[:20],
		token: "integration-region-token-" + compact,
		sessionID: "AbCdEf0123456789_-AbCd",
	}
	username := "rt" + compact[:20]
	tokenHash := sha256.Sum256([]byte(fixture.token))
	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM regional_traffic_snapshots WHERE region_id=$1", fixture.regionID)
		_, _ = store.db.Exec("DELETE FROM regional_traffic_streams WHERE region_id=$1", fixture.regionID)
		_, _ = store.db.Exec("DELETE FROM regional_traffic_sessions WHERE region_id=$1", fixture.regionID)
		_, _ = store.db.Exec("DELETE FROM vpn_account_bindings WHERE account_id=$1::uuid", fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM regions WHERE id=$1", fixture.regionID)
		_, _ = store.db.Exec("DELETE FROM accounts WHERE id=$1::uuid", fixture.accountID)
	})
	if _, err := store.db.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash)
		VALUES($1::uuid,$2,$2,'integration-test-hash')`, fixture.accountID, username); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO regions
		(id,display_name,country_code,api_base_url,is_enabled,agent_token_hash)
		VALUES($1,'Traffic integration region','DE','https://region.example.test',TRUE,$2)`,
		fixture.regionID, tokenHash[:]); err != nil { t.Fatal(err) }
	bindingID, err := newUUID()
	if err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO vpn_account_bindings
		(id,account_id,region_id,remote_account_ref,status)
		VALUES($1::uuid,$2::uuid,$3,$4,'active')`,
		bindingID, fixture.accountID, fixture.regionID, fixture.remoteRef); err != nil { t.Fatal(err) }
	return fixture
}

func TestPostgresRegionalTrafficIntegrationIdempotencyAndGeneration(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createRegionalTrafficIntegrationFixture(t, store)
	ctx := context.Background()
	observed := time.Now().UTC().Truncate(time.Microsecond)
	base := RegionalTrafficSnapshot{
		RemoteAccountRef: fixture.remoteRef, TrafficSessionID: fixture.sessionID,
		CounterGeneration: 0, Sequence: 1, UploadedBytes: 100, DownloadedBytes: 250,
		ObservedAt: observed,
	}
	first, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, base)
	if err != nil || !first.Accepted || first.Duplicate { t.Fatalf("first snapshot result=%+v err=%v", first, err) }

	// A region shutdown must not strand an already-associated session, but
	// it must not permit creation of a new account/session association.
	if _, err := store.db.Exec("UPDATE regions SET is_enabled=FALSE WHERE id=$1", fixture.regionID); err != nil { t.Fatal(err) }
	newSession := base
	newSession.TrafficSessionID = "Z" + fixture.sessionID[:21]
	if _, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, newSession); !errors.Is(err, ErrRegionNotFound) {
		t.Fatalf("disabled region accepted a new session: %v", err)
	}

	retry, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, base)
	if err != nil || !retry.Accepted || !retry.Duplicate { t.Fatalf("exact retry result=%+v err=%v", retry, err) }

	conflict := base
	conflict.UploadedBytes++
	if _, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, conflict); !errors.Is(err, ErrRegionalTrafficConflict) {
		t.Fatalf("same sequence with changed payload error=%v", err)
	}

	second := base
	second.Sequence = 2
	second.UploadedBytes = 180
	second.DownloadedBytes = 400
	second.ObservedAt = observed.Add(10*time.Second)
	if result, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, second); err != nil || !result.Accepted || result.Duplicate {
		t.Fatalf("second snapshot result=%+v err=%v", result, err)
	}
	gap := second
	gap.Sequence = 4
	gap.UploadedBytes = 200
	gap.DownloadedBytes = 450
	gap.ObservedAt = observed.Add(15*time.Second)
	if result, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, gap); err != nil || !result.Accepted {
		t.Fatalf("coalesced sequence gap result=%+v err=%v", result, err)
	}
	stale := second
	stale.Sequence = 3
	stale.UploadedBytes = 190
	stale.DownloadedBytes = 425
	staleResult, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, stale)
	if err != nil || !staleResult.Accepted || !staleResult.Stale || staleResult.Sequence != 4 {
		t.Fatalf("unseen lower sequence acknowledgement=%+v err=%v", staleResult, err)
	}
	staleBeyondHighWater := stale
	staleBeyondHighWater.UploadedBytes = 201
	if _, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, staleBeyondHighWater); !errors.Is(err, ErrRegionalTrafficConflict) {
		t.Fatalf("stale snapshot above committed cumulative counters error=%v", err)
	}
	decreasing := gap
	decreasing.Sequence = 5
	decreasing.UploadedBytes = 199
	decreasing.DownloadedBytes = 451
	if _, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, decreasing); !errors.Is(err, ErrRegionalTrafficConflict) {
		t.Fatalf("decreasing cumulative counter error=%v", err)
	}

	reset := second
	reset.CounterGeneration = 1
	reset.Sequence = 1
	reset.UploadedBytes = 0
	reset.DownloadedBytes = 0
	reset.ObservedAt = observed.Add(20*time.Second)
	if result, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, reset); err != nil || !result.Accepted {
		t.Fatalf("reset generation result=%+v err=%v", result, err)
	}
	oldRetry, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, second)
	if err != nil || !oldRetry.Duplicate { t.Fatalf("old generation exact retry result=%+v err=%v", oldRetry, err) }
	// A delayed report from the previous generation remains deliverable
	// after the reset generation has already been accepted centrally.
	lateOldGeneration := second
	lateOldGeneration.Sequence = 5
	lateOldGeneration.UploadedBytes = 250
	lateOldGeneration.DownloadedBytes = 600
	lateOldGeneration.ObservedAt = observed.Add(30*time.Second)
	if result, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, lateOldGeneration); err != nil || !result.Accepted {
		t.Fatalf("late previous-generation snapshot result=%+v err=%v", result, err)
	}

	// A coalesced outbox can legitimately report a generation after multiple
	// resets; each generation has an independent sequence stream.
	skippedGeneration := reset
	skippedGeneration.CounterGeneration = 3
	skippedGeneration.Sequence = 4
	skippedGeneration.UploadedBytes = 10
	skippedGeneration.DownloadedBytes = 20
	skippedGeneration.ObservedAt = observed.Add(40*time.Second)
	if result, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, skippedGeneration); err != nil || !result.Accepted {
		t.Fatalf("coalesced later generation result=%+v err=%v", result, err)
	}

	var streamCount, snapshotCount int
	if err := store.db.QueryRow("SELECT count(*) FROM regional_traffic_streams WHERE region_id=$1", fixture.regionID).Scan(&streamCount); err != nil { t.Fatal(err) }
	if err := store.db.QueryRow("SELECT count(*) FROM regional_traffic_snapshots WHERE region_id=$1", fixture.regionID).Scan(&snapshotCount); err != nil { t.Fatal(err) }
	if streamCount != 3 || snapshotCount != 6 { t.Fatalf("streams=%d snapshots=%d, want 3 and 6", streamCount, snapshotCount) }
	periodStart := time.Date(observed.Year(), observed.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	var used int64
	if err := store.db.QueryRow("SELECT bytes_used FROM traffic_usage WHERE account_id=$1::uuid AND period_start=$2::date", fixture.accountID, periodStart).Scan(&used); err != nil {
		t.Fatal(err)
	}
	// 350 initial + 230 + 70 coalesced + 200 late old generation + 30
	// skipped-generation snapshot. Duplicate, stale, reset-zero and rejected
	// decreasing snapshots contribute no additional usage.
	if used != 880 {
		t.Fatalf("monthly traffic usage = %d bytes, want 880", used)
	}

	// A stream high-water mark without its matching digest row cannot prove
	// that an equal-sequence payload is the one previously committed.
	if _, err := store.db.Exec(`DELETE FROM regional_traffic_snapshots
		WHERE region_id=$1 AND traffic_session_id=$2 AND counter_generation=0 AND sequence=5`,
		fixture.regionID, fixture.sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRegionalTrafficSnapshot(ctx, fixture.regionID, fixture.token, lateOldGeneration); !errors.Is(err, ErrRegionalTrafficConflict) {
		t.Fatalf("equal high-water sequence without digest row error=%v", err)
	}
}

func TestPostgresRegionalTrafficIntegrationRejectsUnauthorizedAndUnboundReports(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createRegionalTrafficIntegrationFixture(t, store)
	in := RegionalTrafficSnapshot{
		RemoteAccountRef: fixture.remoteRef, TrafficSessionID: fixture.sessionID,
		CounterGeneration: 0, Sequence: 1, UploadedBytes: 1, DownloadedBytes: 2,
		ObservedAt: time.Now().UTC(),
	}
	if _, err := store.RecordRegionalTrafficSnapshot(context.Background(), fixture.regionID, "wrong-token-with-enough-length-000", in); !errors.Is(err, ErrRegionalTrafficUnauthorized) {
		t.Fatalf("unauthorized token error=%v", err)
	}
	unbound := in
	unbound.RemoteAccountRef = "unbound-" + strings.TrimPrefix(fixture.remoteRef, "remote-")
	if _, err := store.RecordRegionalTrafficSnapshot(context.Background(), fixture.regionID, fixture.token, unbound); !errors.Is(err, ErrRegionalTrafficBinding) {
		t.Fatalf("unbound account reference error=%v", err)
	}
	disabled := in
	disabled.TrafficSessionID = fmt.Sprintf("X%s", fixture.sessionID[:21])
	if _, err := store.RecordRegionalTrafficSnapshot(context.Background(), "unknown-region", fixture.token, disabled); !errors.Is(err, ErrRegionNotFound) {
		t.Fatalf("unknown region error=%v", err)
	}
}

func TestPostgresRegionalTrafficIntegrationSerializesConcurrentDuplicates(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createRegionalTrafficIntegrationFixture(t, store)
	in := RegionalTrafficSnapshot{
		RemoteAccountRef: fixture.remoteRef, TrafficSessionID: fixture.sessionID,
		CounterGeneration: 0, Sequence: 1, UploadedBytes: 123, DownloadedBytes: 456,
		ObservedAt: time.Now().UTC(),
	}
	const contenders = 6
	start := make(chan struct{})
	type outcome struct { result RegionalTrafficSnapshotResult; err error }
	results := make(chan outcome, contenders)
	for i := 0; i < contenders; i++ {
		go func() {
			<-start
			result, err := store.RecordRegionalTrafficSnapshot(context.Background(), fixture.regionID, fixture.token, in)
			results <- outcome{result, err}
		}()
	}
	close(start)
	accepted, duplicates := 0, 0
	for i := 0; i < contenders; i++ {
		got := <-results
		if got.err != nil { t.Fatalf("concurrent duplicate error=%v", got.err) }
		if got.result.Accepted { accepted++ }
		if got.result.Duplicate { duplicates++ }
	}
	if accepted != contenders || duplicates != contenders-1 {
		t.Fatalf("accepted=%d duplicates=%d, want %d and %d", accepted, duplicates, contenders, contenders-1)
	}
	var count int
	if err := store.db.QueryRow("SELECT count(*) FROM regional_traffic_snapshots WHERE region_id=$1", fixture.regionID).Scan(&count); err != nil { t.Fatal(err) }
	if count != 1 { t.Fatalf("persisted snapshots=%d, want exactly 1", count) }
}

func TestPostgresRegionalTrafficBindingsIntegrationAuthenticatesAndIncludesRetiredBindings(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createRegionalTrafficIntegrationFixture(t, store)
	ctx := context.Background()
	got, err := store.ListRegionalTrafficBindings(ctx, fixture.regionID, fixture.token)
	if err != nil { t.Fatal(err) }
	if len(got.RemoteAccountRefs) != 1 || got.RemoteAccountRefs[0] != fixture.remoteRef {
		t.Fatalf("remote account refs=%v, want [%s]", got.RemoteAccountRefs, fixture.remoteRef)
	}
	if _, err := store.ListRegionalTrafficBindings(ctx, fixture.regionID, "wrong-token-with-enough-length-000"); !errors.Is(err, ErrRegionalTrafficUnauthorized) {
		t.Fatalf("unauthorized token error=%v", err)
	}
	if _, err := store.ListRegionalTrafficBindings(ctx, "missing-region", fixture.token); !errors.Is(err, ErrRegionNotFound) {
		t.Fatalf("unknown region error=%v", err)
	}
	traffic := RegionalTrafficSnapshot{
		RemoteAccountRef:fixture.remoteRef,TrafficSessionID:fixture.sessionID,
		CounterGeneration:0,Sequence:1,UploadedBytes:5,DownloadedBytes:9,ObservedAt:time.Now().UTC(),
	}
	if _,err:=store.RecordRegionalTrafficSnapshot(ctx,fixture.regionID,fixture.token,traffic);err!=nil{t.Fatalf("associate historical traffic session: %v",err)}
	if _, err := store.db.Exec("UPDATE vpn_account_bindings SET status='disabled' WHERE region_id=$1", fixture.regionID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec("UPDATE regions SET is_enabled=FALSE WHERE id=$1", fixture.regionID); err != nil { t.Fatal(err) }
	retired, err := store.ListRegionalTrafficBindings(ctx, fixture.regionID, fixture.token)
	if err != nil { t.Fatalf("disabled region could not list retained bindings: %v", err) }
	if len(retired.RemoteAccountRefs) != 1 || retired.RemoteAccountRefs[0] != fixture.remoteRef {
		t.Fatalf("retired binding refs=%v", retired.RemoteAccountRefs)
	}
	if _,err:=store.db.Exec("DELETE FROM vpn_account_bindings WHERE region_id=$1",fixture.regionID);err!=nil{t.Fatal(err)}
	afterBindingRemoval,err:=store.ListRegionalTrafficBindings(ctx,fixture.regionID,fixture.token)
	if err!=nil{t.Fatalf("historical session reference disappeared after binding removal: %v",err)}
	if len(afterBindingRemoval.RemoteAccountRefs)!=1||afterBindingRemoval.RemoteAccountRefs[0]!=fixture.remoteRef{
		t.Fatalf("historical session refs=%v",afterBindingRemoval.RemoteAccountRefs)
	}
}
