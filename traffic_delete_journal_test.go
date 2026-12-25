package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminDeletePasswordPreservesFinalTrafficUntilCentralAcknowledgement(t *testing.T) {
	configDir:=t.TempDir()
	const password="ABCDEFGHJKLMNPQR"
	const sessionID="AbCdEf0123456789_-AbCd"
	entry:=&PasswordEntry{
		TrafficSessionID:sessionID,
		TrafficGeneration:4,
		DownBytes:120,
		UpBytes:340,
		TrafficHistory:[]TrafficGenerationSnapshot{{Generation:3,DownBytes:80,UpBytes:90,ObservedAt:100}},
	}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{}}
	if _,err:=adminDeletePassword(configDir,loaded,[]string{"--password="+password});err!=nil{t.Fatal(err)}
	if loaded.Passwords[password]!=nil{t.Fatal("deleted credential remained active")}
	key:=trafficCredentialHistoryKey(password)
	tombstone,ok:=loaded.DeletedTraffic[key]
	if !ok||tombstone.TrafficSessionID!=sessionID||len(tombstone.TrafficHistory)!=2{
		t.Fatalf("deleted credential traffic tombstone=%+v",tombstone)
	}
	if tombstone.TrafficHistory[0].Generation!=3||tombstone.TrafficHistory[1].Generation!=4||
		tombstone.TrafficHistory[1].DownBytes!=120||tombstone.TrafficHistory[1].UpBytes!=340{
		t.Fatalf("deleted credential final generations=%+v",tombstone.TrafficHistory)
	}
	raw,err:=os.ReadFile(filepath.Join(configDir,"passwords.json"))
	if err!=nil{t.Fatal(err)}
	var persisted Database
	if err:=json.Unmarshal(raw,&persisted);err!=nil{t.Fatal(err)}
	if got:=persisted.DeletedTraffic[key];got.TrafficSessionID!=sessionID||len(got.TrafficHistory)!=2{
		t.Fatalf("deleted traffic tombstone was not persisted: %+v",got)
	}
	for _,generation:=range []string{"3","4"}{
		if _,err:=adminAcknowledgeTrafficGeneration(configDir,&persisted,[]string{"--password="+password,"--session-id="+sessionID,"--generation="+generation});err!=nil{t.Fatal(err)}
	}
	if _,ok:=persisted.DeletedTraffic[key];ok{t.Fatal("fully acknowledged deleted credential tombstone remains")}
}

func TestDeletedTrafficAcknowledgementCannotPruneRecreatedCredential(t *testing.T) {
	configDir:=t.TempDir()
	const password="ABCDEFGHJKLMNPQR"
	oldSession:="AbCdEf0123456789_-AbCd"
	newSession:="ZbCdEf0123456789_-AbCd"
	key:=trafficCredentialHistoryKey(password)
	loaded:=&Database{
		Passwords:map[string]*PasswordEntry{password:{TrafficSessionID:newSession,TrafficGeneration:8}},
		Devices:map[string]*ClientDevice{},
		DeletedTraffic:map[string]DeletedTrafficCredential{key:{TrafficSessionID:oldSession,TrafficHistory:[]TrafficGenerationSnapshot{{Generation:7,DownBytes:1,UpBytes:2,ObservedAt:100}}}},
	}
	if _,err:=adminAcknowledgeTrafficGeneration(configDir,loaded,[]string{"--password="+password,"--session-id="+oldSession,"--generation=7"});err!=nil{t.Fatal(err)}
	if _,ok:=loaded.DeletedTraffic[key];ok{t.Fatal("old deleted session tombstone was not acknowledged")}
	if loaded.Passwords[password].TrafficSessionID!=newSession{t.Fatal("old acknowledgement changed recreated credential")}
}

func TestAdminDeletePasswordRollsBackWhenTombstoneCannotBeSaved(t *testing.T) {
	blockedPath:=filepath.Join(t.TempDir(),"not-a-directory")
	if err:=os.WriteFile(blockedPath,[]byte("block"),0600);err!=nil{t.Fatal(err)}
	const password="ABCDEFGHJKLMNPQR"
	entry:=&PasswordEntry{TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficGeneration:2,DownBytes:5,UpBytes:6}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{}}
	if _,err:=adminDeletePassword(filepath.Join(blockedPath,"child"),loaded,[]string{"--password="+password});err==nil{t.Fatal("delete unexpectedly succeeded with an unwritable database path")}
	if loaded.Passwords[password]!=entry||entry.DownBytes!=5||entry.UpBytes!=6||len(loaded.DeletedTraffic)!=0{
		t.Fatalf("failed deletion lost credential or counters: entry=%+v db=%+v",entry,loaded)
	}
}

func TestAdminDeletePasswordFailsClosedWhenDeletedTrafficJournalIsFull(t *testing.T) {
	deleted:=make(map[string]DeletedTrafficCredential,maxDeletedTrafficCredentials)
	for i:=0;i<maxDeletedTrafficCredentials;i++{deleted[fmt.Sprintf("hash-%d",i)]=DeletedTrafficCredential{TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficHistory:[]TrafficGenerationSnapshot{{Generation:1,DownBytes:1,UpBytes:1,ObservedAt:100}}}}
	const password="ABCDEFGHJKLMNPQR"
	entry:=&PasswordEntry{TrafficSessionID:"ZbCdEf0123456789_-AbCd",TrafficGeneration:2,DownBytes:5,UpBytes:6}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{},DeletedTraffic:deleted}
	if _,err:=adminDeletePassword(t.TempDir(),loaded,[]string{"--password="+password});err==nil{t.Fatal("delete unexpectedly exceeded the bounded deleted traffic journal")}
	if loaded.Passwords[password]!=entry||entry.DownBytes!=5||entry.UpBytes!=6{t.Fatal("failed deletion changed the active credential")}
}
