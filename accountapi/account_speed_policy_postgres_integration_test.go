package accountapi

import (
	"context"
	"errors"
	"testing"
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


	const key = "speed-policy-integration-idempotency-0001"
	first, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key,0.1,"integration-admin")
	if err != nil { t.Fatal(err) }
	if first.State!="pending" || first.RegionID!=fixture.sourceRegionID || first.RemoteAccountRef!=fixture.accountID {
		t.Fatalf("unexpected first operation: %+v",first)
	}
	var actorType,actorID,eventType string
	var speedValue float64
	if err:=store.db.QueryRow(`SELECT actor_type,actor_id,event_type,(event_data->>'speed_mbps')::float8
		FROM account_audit_events WHERE account_id=$1::uuid AND event_type='account_speed_policy_requested'
		ORDER BY created_at DESC LIMIT 1`,fixture.accountID).Scan(&actorType,&actorID,&eventType,&speedValue);err!=nil{t.Fatal(err)}
	if actorType!="admin"||actorID!="integration-admin"||eventType!="account_speed_policy_requested"||speedValue!=0.1{
		t.Fatalf("unexpected speed policy audit event: actor=%s/%s event=%s speed=%v",actorType,actorID,eventType,speedValue)
	}
	repeated, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key,0.1,"integration-admin")
	if err != nil { t.Fatal(err) }
	if repeated.OperationID!=first.OperationID { t.Fatalf("idempotent retry changed operation ID: first=%s retry=%s",first.OperationID,repeated.OperationID) }
	if _, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key,0.2,"integration-admin"); !errors.Is(err,ErrAccountSpeedPolicyConflict) {
		t.Fatalf("reused key with changed speed error=%v",err)
	}
	if _, err := store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key+"-second",0.2,"integration-admin"); !errors.Is(err,ErrAccountSpeedPolicyConflict) {
		t.Fatalf("second pending operation for account error=%v",err)
	}
	latest, err := store.LatestAccountSpeedPolicyForAccount(context.Background(),fixture.accountID)
	if err != nil { t.Fatal(err) }
	if latest.OperationID!=first.OperationID || latest.State!="pending" || latest.IdempotencyKey!=key {
		t.Fatalf("unexpected pending status: %+v",latest)
	}
	applied := 2
	if err := store.CompleteAccountSpeedPolicy(context.Background(),first.OperationID,&applied); err != nil { t.Fatal(err) }
	latest, err = store.LatestAccountSpeedPolicyForAccount(context.Background(),fixture.accountID)
	if err != nil { t.Fatal(err) }
	if latest.State!="committed" || latest.AppliedDevices==nil || *latest.AppliedDevices!=2 {
		t.Fatalf("unexpected committed status: %+v",latest)
	}
	secondBindingID,err:=newUUID()
	if err!=nil{t.Fatal(err)}
	if _,err:=store.db.Exec(`INSERT INTO vpn_account_bindings(id,account_id,region_id,remote_account_ref,status)
		VALUES($1::uuid,$2::uuid,$3,$2,'active')`,secondBindingID,fixture.accountID,fixture.targetRegionID);err!=nil{t.Fatal(err)}
	if _,err:=store.BeginAccountSpeedPolicyForAdmin(context.Background(),fixture.accountID,deviceID,key+"-multiple-region",0.2,"integration-admin");err==nil{
		t.Fatal("speed policy accepted account with multiple active region bindings")
	}
}
