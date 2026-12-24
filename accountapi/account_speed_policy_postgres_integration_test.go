package accountapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

func TestPostgresAccountSpeedPolicyIdempotencyAndLatestState(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createRegionMoveIntegrationFixture(t, store, false)
	deviceID, err := newUUID()
	if err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`INSERT INTO account_devices
		(id,account_id,device_key_hash,display_name,platform,billing_status)
		VALUES($1::uuid,$2::uuid,$3,'speed policy device','android','active')`,
		deviceID,fixture.accountID,make([]byte,32)); err != nil { t.Fatal(err) }

	token := "speed-policy-integration-session-token"
	sessionHash := sha256.Sum256([]byte(token))
	if _, err := store.db.Exec(`INSERT INTO account_sessions(token_hash,account_id,expires_at)
		VALUES($1,$2::uuid,$3)`,sessionHash[:],fixture.accountID,time.Now().UTC().Add(time.Hour)); err != nil { t.Fatal(err) }

	const key = "speed-policy-integration-idempotency-0001"
	first, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key,0.1,"integration-admin")
	if err != nil { t.Fatal(err) }
	if first.State!="pending" || first.RegionID!=fixture.sourceRegionID || first.RemoteAccountRef!=fixture.accountID {
		t.Fatalf("unexpected first operation: %+v",first)
	}
	repeated, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key,0.1,"integration-admin")
	if err != nil { t.Fatal(err) }
	if repeated.OperationID!=first.OperationID { t.Fatalf("idempotent retry changed operation ID: first=%s retry=%s",first.OperationID,repeated.OperationID) }
	if _, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key,0.2,"integration-admin"); !errors.Is(err,ErrAccountSpeedPolicyConflict) {
		t.Fatalf("reused key with changed speed error=%v",err)
	}
	latest, err := store.LatestAccountSpeedPolicy(context.Background(),token)
	if err != nil { t.Fatal(err) }
	if latest.OperationID!=first.OperationID || latest.State!="pending" || latest.IdempotencyKey!=key {
		t.Fatalf("unexpected pending status: %+v",latest)
	}
	applied := 2
	if err := store.CompleteAccountSpeedPolicy(context.Background(),first.OperationID,&applied); err != nil { t.Fatal(err) }
	latest, err = store.LatestAccountSpeedPolicy(context.Background(),token)
	if err != nil { t.Fatal(err) }
	if latest.State!="committed" || latest.AppliedDevices==nil || *latest.AppliedDevices!=2 {
		t.Fatalf("unexpected committed status: %+v",latest)
	}
}
