package main

import "testing"

func TestRuntimeCredentialPurgePreservesTrafficTombstone(t *testing.T) {
	previous:=db
	defer func(){db=previous}()
	const password="Runt1mePurgeABC12"
	entry:=&PasswordEntry{
		TrafficSessionID:"AbCdEf0123456789_-AbCd",
		TrafficGeneration:6,
		DownBytes:70,
		UpBytes:90,
		TrafficHistory:[]TrafficGenerationSnapshot{{Generation:5,DownBytes:30,UpBytes:40,ObservedAt:100}},
	}
	db=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{}}
	removed:=cleanupPasswordsLockedAt(nil,200,func(*PasswordEntry,int64)bool{return true})
	if removed!=1||db.Passwords[password]!=nil{t.Fatalf("runtime cleanup removed=%d active=%v",removed,db.Passwords[password])}
	tombstone,ok:=db.DeletedTraffic[trafficCredentialHistoryKey(password)]
	if !ok||tombstone.TrafficSessionID!=entry.TrafficSessionID||len(tombstone.TrafficHistory)!=2{
		t.Fatalf("runtime cleanup lost final traffic: %+v",tombstone)
	}
}
