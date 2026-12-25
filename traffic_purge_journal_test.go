package main

import "testing"

func TestAutomaticCredentialPurgePreservesFinalTrafficTombstone(t *testing.T) {
	const password="ABCDEFGHJKLMNPQR"
	entry:=&PasswordEntry{
		TrafficSessionID:"AbCdEf0123456789_-AbCd",
		TrafficGeneration:5,
		DownBytes:70,
		UpBytes:90,
		TrafficHistory:[]TrafficGenerationSnapshot{{Generation:4,DownBytes:30,UpBytes:40,ObservedAt:100}},
	}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{}}
	removed:=cleanupPasswordsAdminAt(loaded,200,func(*PasswordEntry,int64)bool{return true})
	if removed!=1||loaded.Passwords[password]!=nil{t.Fatalf("purge removed=%d active=%v",removed,loaded.Passwords[password])}
	tombstone,ok:=loaded.DeletedTraffic[trafficCredentialHistoryKey(password)]
	if !ok||tombstone.TrafficSessionID!=entry.TrafficSessionID||len(tombstone.TrafficHistory)!=2{
		t.Fatalf("automatic purge lost traffic history: %+v",tombstone)
	}
	if tombstone.TrafficHistory[1].Generation!=5||tombstone.TrafficHistory[1].DownBytes!=70||tombstone.TrafficHistory[1].UpBytes!=90{
		t.Fatalf("automatic purge final counters=%+v",tombstone.TrafficHistory)
	}
}

func TestAutomaticCredentialPurgeRetainsCredentialWhenTrafficJournalCannotAcceptIt(t *testing.T) {
	const password="ABCDEFGHJKLMNPQR"
	entry:=&PasswordEntry{TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficGeneration:5,DownBytes:70,UpBytes:90}
	deleted:=make(map[string]DeletedTrafficCredential,maxDeletedTrafficCredentials)
	for i:=0;i<maxDeletedTrafficCredentials;i++{deleted[string(rune('a'+i))]=DeletedTrafficCredential{TrafficSessionID:"ZbCdEf0123456789_-AbCd"}}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{},DeletedTraffic:deleted}
	removed:=cleanupPasswordsAdminAt(loaded,200,func(*PasswordEntry,int64)bool{return true})
	if removed!=0||loaded.Passwords[password]!=entry{t.Fatalf("purge discarded credential despite full journal: removed=%d",removed)}
}
