package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminResetTrafficJournalsFinalGenerationAndAcknowledgesSafely(t *testing.T) {
	configDir:=t.TempDir()
	const password="ABCDEFGHJKLMNPQR"
	const sessionID="AbCdEf0123456789_-AbCd"
	entry:=&PasswordEntry{
		TrafficSessionID:sessionID,
		TrafficGeneration:7,
		DownBytes:1200,
		UpBytes:3400,
		Traffic:[]TrafficBucket{{Date:"2026-12-24",DownBytes:1200,UpBytes:3400}},
	}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{}}
	if _,err:=adminResetTraffic(configDir,loaded);err!=nil{t.Fatal(err)}
	if entry.TrafficGeneration!=8||entry.DownBytes!=0||entry.UpBytes!=0||len(entry.Traffic)!=0{
		t.Fatalf("current generation was not reset: %+v",entry)
	}
	if len(entry.TrafficHistory)!=1{t.Fatalf("final generation history=%+v",entry.TrafficHistory)}
	final:=entry.TrafficHistory[0]
	if final.Generation!=7||final.DownBytes!=1200||final.UpBytes!=3400||final.ObservedAt<=0{
		t.Fatalf("final generation snapshot=%+v",final)
	}

	raw,err:=os.ReadFile(filepath.Join(configDir,"passwords.json"))
	if err!=nil{t.Fatal(err)}
	var persisted Database
	if err:=json.Unmarshal(raw,&persisted);err!=nil{t.Fatal(err)}
	if got:=persisted.Passwords[password];got==nil||len(got.TrafficHistory)!=1||got.TrafficHistory[0]!=final{
		t.Fatalf("final generation was not durably persisted: %+v",got)
	}
	info:=buildAdminPasswordInfo(&persisted,password,persisted.Passwords[password])
	if len(info.TrafficHistory)!=1||info.TrafficHistory[0]!=final{
		t.Fatalf("admin list/details omitted final generation history: %+v",info.TrafficHistory)
	}

	args:=[]string{"--password="+password,"--session-id="+sessionID,"--generation=7"}
	if _,err:=adminAcknowledgeTrafficGeneration(configDir,&persisted,args);err!=nil{t.Fatal(err)}
	if len(persisted.Passwords[password].TrafficHistory)!=0{t.Fatalf("acknowledged history retained: %+v",persisted.Passwords[password].TrafficHistory)}
	if _,err:=adminAcknowledgeTrafficGeneration(configDir,&persisted,args);err!=nil{t.Fatalf("duplicate acknowledgement should be idempotent: %v",err)}
}

func TestAdminAcknowledgeTrafficGenerationCannotPruneRecreatedSession(t *testing.T) {
	configDir:=t.TempDir()
	const password="ABCDEFGHJKLMNPQR"
	entry:=&PasswordEntry{
		TrafficSessionID:"ZbCdEf0123456789_-AbCd",
		TrafficGeneration:8,
		TrafficHistory:[]TrafficGenerationSnapshot{{Generation:7,DownBytes:10,UpBytes:20,ObservedAt:100}},
	}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{password:entry},Devices:map[string]*ClientDevice{}}
	_,err:=adminAcknowledgeTrafficGeneration(configDir,loaded,[]string{
		"--password="+password,
		"--session-id=AbCdEf0123456789_-AbCd",
		"--generation=7",
	})
	if err!=nil{t.Fatal(err)}
	if len(entry.TrafficHistory)!=1{t.Fatal("old-session acknowledgement removed recreated-session history")}
}

func TestAdminResetTrafficFailsClosedWhenResetJournalIsFull(t *testing.T) {
	configDir:=t.TempDir()
	history:=make([]TrafficGenerationSnapshot,maxPendingTrafficGenerations)
	for i:=range history{history[i]=TrafficGenerationSnapshot{Generation:uint64(i),DownBytes:1,UpBytes:1,ObservedAt:100}}
	entry:=&PasswordEntry{
		TrafficSessionID:"AbCdEf0123456789_-AbCd",
		TrafficGeneration:65,
		DownBytes:50,
		UpBytes:75,
		TrafficHistory:history,
	}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{"ABCDEFGHJKLMNPQR":entry},Devices:map[string]*ClientDevice{}}
	if _,err:=adminResetTraffic(configDir,loaded);err==nil{t.Fatal("reset unexpectedly discarded a full unacknowledged journal")}
	if entry.TrafficGeneration!=65||entry.DownBytes!=50||entry.UpBytes!=75||len(entry.TrafficHistory)!=maxPendingTrafficGenerations{
		t.Fatalf("failed reset mutated counters or history: %+v",entry)
	}
}

func TestAdminResetTrafficRequiresStableSessionForNonzeroCounters(t *testing.T) {
	entry:=&PasswordEntry{TrafficGeneration:2,DownBytes:1,UpBytes:2}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{"ABCDEFGHJKLMNPQR":entry},Devices:map[string]*ClientDevice{}}
	if _,err:=adminResetTraffic(t.TempDir(),loaded);err==nil{t.Fatal("reset discarded counters without a stable traffic session")}
	if entry.TrafficGeneration!=2||entry.DownBytes!=1||entry.UpBytes!=2{t.Fatalf("failed reset mutated entry: %+v",entry)}
}

func TestTrafficResetAndAcknowledgementRollBackOnPersistenceFailure(t *testing.T) {
	blockedPath:=filepath.Join(t.TempDir(),"not-a-directory")
	if err:=os.WriteFile(blockedPath,[]byte("block"),0600);err!=nil{t.Fatal(err)}
	entry:=&PasswordEntry{
		TrafficSessionID:"AbCdEf0123456789_-AbCd",
		TrafficGeneration:4,
		DownBytes:11,
		UpBytes:22,
	}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{"ABCDEFGHJKLMNPQR":entry},Devices:map[string]*ClientDevice{},AdminDownBytes:33,AdminUpBytes:44}
	if _,err:=adminResetTraffic(filepath.Join(blockedPath,"child"),loaded);err==nil{t.Fatal("reset unexpectedly succeeded with an unwritable database path")}
	if entry.TrafficGeneration!=4||entry.DownBytes!=11||entry.UpBytes!=22||len(entry.TrafficHistory)!=0||loaded.AdminDownBytes!=33||loaded.AdminUpBytes!=44{
		t.Fatalf("failed reset did not roll back memory: entry=%+v admin=%+v",entry,loaded)
	}

	entry.TrafficHistory=[]TrafficGenerationSnapshot{{Generation:2,DownBytes:4,UpBytes:5,ObservedAt:90},{Generation:3,DownBytes:5,UpBytes:6,ObservedAt:100},{Generation:4,DownBytes:7,UpBytes:8,ObservedAt:110}}
	if _,err:=adminAcknowledgeTrafficGeneration(filepath.Join(blockedPath,"child"),loaded,[]string{
		"--password=ABCDEFGHJKLMNPQR","--session-id="+entry.TrafficSessionID,"--generation=3",
	});err==nil{t.Fatal("acknowledgement unexpectedly succeeded with an unwritable database path")}
	if len(entry.TrafficHistory)!=3||entry.TrafficHistory[0].Generation!=2||entry.TrafficHistory[1].Generation!=3||entry.TrafficHistory[2].Generation!=4{
		t.Fatalf("failed acknowledgement did not restore reset history: %+v",entry.TrafficHistory)
	}
}

func TestAdminResetTrafficRejectsGenerationOutsideCentralBigintRange(t *testing.T) {
	entry:=&PasswordEntry{TrafficGeneration:uint64(^uint64(0)>>1)}
	loaded:=&Database{Passwords:map[string]*PasswordEntry{"ABCDEFGHJKLMNPQR":entry},Devices:map[string]*ClientDevice{}}
	if _,err:=adminResetTraffic(t.TempDir(),loaded);err==nil{t.Fatal("reset allowed generation to exceed central BIGINT range")}
	if entry.TrafficGeneration!=uint64(^uint64(0)>>1){t.Fatalf("generation changed on rejected reset: %d",entry.TrafficGeneration)}
}
