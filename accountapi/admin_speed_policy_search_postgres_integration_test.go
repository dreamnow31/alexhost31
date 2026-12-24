package accountapi

import (
	"context"
	"strings"
	"testing"
)

func TestPostgresAdminSpeedPolicyAccountAndDeviceDirectory(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createRegionMoveIntegrationFixture(t, store, false)
	username := "rm" + compactUUIDForTest(fixture.accountID)[:20]
	activeID, err := newUUID()
	if err != nil { t.Fatal(err) }
	expiredID, err := newUUID()
	if err != nil { t.Fatal(err) }
	revokedID, err := newUUID()
	if err != nil { t.Fatal(err) }
	for _, item := range []struct{id,name string; period any; revoked bool}{
		{activeID,"Active Android",nil,false},
		{expiredID,"Expired Windows","2000-01-01T00:00:00Z",false},
		{revokedID,"Revoked iOS",nil,true},
	} {
		var revoked any
		if item.revoked { revoked = "2026-01-01T00:00:00Z" }
		if _,err:=store.db.Exec(`INSERT INTO account_devices
			(id,account_id,device_key_hash,display_name,platform,billing_status,billing_period_ends_at,revoked_at)
			VALUES($1::uuid,$2::uuid,$3,$4,
				CASE WHEN $4='Active Android' THEN 'android' WHEN $4='Expired Windows' THEN 'windows' ELSE 'ios' END,
				'active',$5::timestamptz,$6::timestamptz)`,
			item.id,fixture.accountID,[]byte(item.id),item.name,item.period,revoked);err!=nil{t.Fatal(err)}
	}
	accounts,err:=store.SearchAdminSpeedPolicyAccounts(context.Background(),username,20)
	if err!=nil{t.Fatal(err)}
	if len(accounts)!=1 || accounts[0].ID!=fixture.accountID || accounts[0].Username!=username {
		t.Fatalf("unexpected account search result: %+v",accounts)
	}
	if accounts[0].ActiveDevices!=1 || accounts[0].SubscriptionStatus!="active" {
		t.Fatalf("search result should count eligible devices only for an active subscription: %+v",accounts[0])
	}
if !accounts[0].RegionAvailable || accounts[0].RegionName!="Source test region" {
		t.Fatalf("healthy active region should be reported as available: %+v",accounts[0])
	}
	if _,err:=store.db.Exec(`UPDATE regions SET last_heartbeat_at=now()-interval '5 minutes' WHERE id=$1`,fixture.sourceRegionID);err!=nil{t.Fatal(err)}
	offline,err:=store.SearchAdminSpeedPolicyAccounts(context.Background(),username,20)
	if err!=nil || len(offline)!=1 || offline[0].RegionAvailable {
		t.Fatalf("stale region heartbeat must be reported unavailable: results=%+v err=%v",offline,err)
	}
	if _,err:=store.db.Exec(`UPDATE regions SET last_heartbeat_at=now() WHERE id=$1`,fixture.sourceRegionID);err!=nil{t.Fatal(err)}
	byUppercaseUUID,err:=store.SearchAdminSpeedPolicyAccounts(context.Background(),strings.ToUpper(fixture.accountID),20)
	if err!=nil || len(byUppercaseUUID)!=1 || byUppercaseUUID[0].ID!=fixture.accountID {
		t.Fatalf("uppercase UUID search should find the same account: results=%+v err=%v",byUppercaseUUID,err)
	}
	secondBindingID,err:=newUUID()
	if err!=nil{t.Fatal(err)}
	if _,err:=store.db.Exec(`INSERT INTO vpn_account_bindings(id,account_id,region_id,remote_account_ref,status) VALUES($1::uuid,$2::uuid,$3,$4,'active')`,secondBindingID,fixture.accountID,fixture.targetRegionID,fixture.accountID);err!=nil{t.Fatal(err)}
	ambiguous,err:=store.SearchAdminSpeedPolicyAccounts(context.Background(),username,20)
	if err!=nil || len(ambiguous)!=1 || ambiguous[0].RegionName!="Несколько активных привязок" { t.Fatalf("multiple active regions must be flagged instead of selecting one: results=%+v err=%v",ambiguous,err) }
	devices,err:=store.ListAdminSpeedPolicyDevices(context.Background(),fixture.accountID)
	if err!=nil{t.Fatal(err)}
	if len(devices)!=1 || devices[0].ID!=activeID || devices[0].DisplayName!="Active Android" {
		t.Fatalf("device picker returned revoked or expired device: %+v",devices)
	}
	if _,err:=store.db.Exec(`UPDATE subscriptions SET status=$1 WHERE account_id=$2::uuid`,"cancelled",fixture.accountID);err!=nil{t.Fatal(err)}
	withoutSubscription,err:=store.ListAdminSpeedPolicyDevices(context.Background(),fixture.accountID)
	if err!=nil || len(withoutSubscription)!=0 { t.Fatalf("device picker must exclude devices without active subscription: devices=%+v err=%v",withoutSubscription,err) }
	if _,err:=store.SearchAdminSpeedPolicyAccounts(context.Background(),"x",20);err==nil {
		t.Fatal("one-character search query should be rejected")
	}
	if _,err:=store.ListAdminSpeedPolicyDevices(context.Background(),"not-a-uuid");err==nil {
		t.Fatal("invalid account UUID should be rejected")
	}
}

func compactUUIDForTest(value string) string {
	out := make([]byte,0,len(value))
	for i:=0;i<len(value);i++ { if value[i]!='-' { out=append(out,value[i]) } }
	return string(out)
}
