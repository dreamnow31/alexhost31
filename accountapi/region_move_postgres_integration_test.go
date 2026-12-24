package accountapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type regionMoveIntegrationFixture struct {
	accountID string
	planID string
	subscriptionID string
	sourceRegionID string
	targetRegionID string
}

func createRegionMoveIntegrationFixture(t *testing.T, store *PostgresStore, perpetual bool) regionMoveIntegrationFixture {
	t.Helper()
	accountID, err := newUUID()
	if err != nil { t.Fatal(err) }
	compact := strings.ReplaceAll(accountID, "-", "")
	fixture := regionMoveIntegrationFixture{
		accountID: accountID,
		planID: "region-move-" + compact[:20],
		subscriptionID: accountID,
		sourceRegionID: "de-" + compact[:16],
		targetRegionID: "nl-" + compact[:16],
	}
	username := "rm" + compact[:20]
	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM account_speed_policy_operations WHERE account_id=$1::uuid",fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM account_audit_events WHERE account_id=$1::uuid",fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM account_region_moves WHERE account_id=$1::uuid",fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM vpn_account_bindings WHERE account_id=$1::uuid",fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM subscriptions WHERE account_id=$1::uuid",fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM accounts WHERE id=$1::uuid",fixture.accountID)
		_, _ = store.db.Exec("DELETE FROM plans WHERE id=$1",fixture.planID)
		_, _ = store.db.Exec("DELETE FROM regions WHERE id IN ($1,$2)",fixture.sourceRegionID,fixture.targetRegionID)
	})
	if _, err := store.db.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash)
		VALUES($1::uuid,$2,$2,'integration-test-hash')`, fixture.accountID, username); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO plans(id,name,monthly_price_kopecks)
		VALUES($1,'Region move integration',1000)`, fixture.planID); err != nil { t.Fatal(err) }
	var expiry any
	if !perpetual { expiry = time.Now().UTC().Add(48*time.Hour).Truncate(time.Microsecond) }
	if _, err := store.db.Exec(`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at)
		VALUES($1::uuid,$2::uuid,$3,'active',now()-interval '1 hour',$4)`,
		fixture.subscriptionID, fixture.accountID, fixture.planID, expiry); err != nil { t.Fatal(err) }
	for _, region := range []struct{id,name,country string}{
		{fixture.sourceRegionID,"Source test region","DE"},
		{fixture.targetRegionID,"Target test region","NL"},
	} {
		if _, err := store.db.Exec(`INSERT INTO regions
			(id,display_name,country_code,api_base_url,is_enabled,load_percent,active_clients,capacity_clients,last_heartbeat_at)
			VALUES($1,$2,$3,'https://region.example.test',TRUE,5,0,20,now())`,
			region.id,region.name,region.country); err != nil { t.Fatal(err) }
	}
	bindingID, err := newUUID()
	if err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO vpn_account_bindings
		(id,account_id,region_id,remote_account_ref,status)
		VALUES($1::uuid,$2::uuid,$3,$4,'active')`,
		bindingID,fixture.accountID,fixture.sourceRegionID,fixture.accountID); err != nil { t.Fatal(err) }

	return fixture
}

func TestPostgresRegionMoveIntegrationSnapshotsFiniteAndPerpetualExpiry(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	moveStore, err := NewPostgresRegionMoveStore(store)
	if err != nil { t.Fatal(err) }
	for _, perpetual := range []bool{false,true} {
		name := "finite"
		if perpetual { name = "perpetual" }
		t.Run(name,func(t *testing.T) {
			fixture := createRegionMoveIntegrationFixture(t,store,perpetual)
			key := fmt.Sprintf("region-move-key-%s",strings.ReplaceAll(fixture.accountID,"-",""))
			move, err := moveStore.BeginRegionMove(context.Background(),fixture.accountID,fixture.targetRegionID,key)
			if err != nil { t.Fatal(err) }
			if move.Perpetual != perpetual { t.Fatalf("Perpetual=%v, want %v",move.Perpetual,perpetual) }
			if perpetual && !move.ExpiresAt.IsZero() { t.Fatalf("perpetual move has expiry %v",move.ExpiresAt) }
			if !perpetual && (move.ExpiresAt.IsZero() || !move.ExpiresAt.After(time.Now())) { t.Fatalf("finite move has invalid expiry %v",move.ExpiresAt) }

			repeated, err := moveStore.BeginRegionMove(context.Background(),fixture.accountID,fixture.targetRegionID,key)
			if err != nil { t.Fatal(err) }
			if repeated.OperationID != move.OperationID || repeated.Perpetual != move.Perpetual || !repeated.ExpiresAt.Equal(move.ExpiresAt) {
				t.Fatalf("idempotent retry changed expiry snapshot: first=%+v retry=%+v",move,repeated)
			}
			if _, err := moveStore.BeginRegionMove(context.Background(),fixture.accountID,fixture.sourceRegionID,key); !errors.Is(err,ErrRegionMoveConflict) {
				t.Fatalf("reusing idempotency key for another region error=%v",err)
			}
			if _, err := moveStore.BeginRegionMove(context.Background(),fixture.accountID,fixture.targetRegionID,key+"-different"); !errors.Is(err,ErrRegionMoveConflict) {
				t.Fatalf("second in-flight operation error=%v",err)
			}

			// A later subscription edit must not change the already-accepted move.
			if _, err := store.db.Exec(`UPDATE subscriptions SET status='cancelled',ends_at=now()+interval '72 hours'
				WHERE id=$1::uuid`,fixture.subscriptionID); err != nil { t.Fatal(err) }
			recoverable, err := moveStore.ListRecoverableRegionMoves(context.Background(),10)
			if err != nil { t.Fatal(err) }
			var recovered *RegionMove
			for i := range recoverable {
				if recoverable[i].OperationID == move.OperationID { recovered = &recoverable[i]; break }
			}
			if recovered == nil { t.Fatal("queued move was not returned by recovery query") }
			if recovered.Perpetual != perpetual || !recovered.ExpiresAt.Equal(move.ExpiresAt) {
				t.Fatalf("recovery recalculated subscription expiry: original=%+v recovered=%+v",move,*recovered)
			}
			latest, err := moveStore.LatestRegionMove(context.Background(),fixture.accountID)
			if err != nil { t.Fatal(err) }
			if latest.Perpetual != perpetual || !latest.ExpiresAt.Equal(move.ExpiresAt) {
				t.Fatalf("status endpoint snapshot mismatch: original=%+v latest=%+v",move,latest)
			}
		})
	}
}


func TestPostgresRegionMoveWaitsForPendingSpeedPolicy(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	moveStore, err := NewPostgresRegionMoveStore(store)
	if err != nil { t.Fatal(err) }
	fixture := createRegionMoveIntegrationFixture(t, store, false)
	deviceID, err := newUUID()
	if err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO account_devices
		(id,account_id,device_key_hash,display_name,platform,billing_status)
		VALUES($1::uuid,$2::uuid,$3,'integration device','android','active')`,
		deviceID,fixture.accountID,make([]byte,32)); err != nil { t.Fatal(err) }
	operationID, err := newUUID()
	if err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO account_speed_policy_operations
		(operation_id,account_id,device_id,region_id,remote_account_ref,idempotency_key,speed_mbps,state)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,$2,'speed-policy-integration-0001',0.1,'pending')`,
		operationID,fixture.accountID,deviceID,fixture.sourceRegionID); err != nil { t.Fatal(err) }

	key := "region-move-speed-policy-integration-0001"
	if _, err := moveStore.BeginRegionMove(context.Background(),fixture.accountID,fixture.targetRegionID,key); !errors.Is(err,ErrRegionMoveConflict) {
		t.Fatalf("region move while speed policy pending returned %v, want conflict",err)
	}
	if _, err := store.db.Exec(`UPDATE account_speed_policy_operations SET state='committed' WHERE operation_id=$1::uuid`,operationID); err != nil { t.Fatal(err) }
	if _, err := moveStore.BeginRegionMove(context.Background(),fixture.accountID,fixture.targetRegionID,key); err != nil {
		t.Fatalf("region move after speed policy commit failed: %v",err)
	}
}
