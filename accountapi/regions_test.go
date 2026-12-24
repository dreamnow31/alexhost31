package accountapi

import (
 "database/sql"
 "testing"
 "time"
)

func TestRegionHealth(t *testing.T){
 now:=time.Date(2026,12,23,12,0,0,0,time.UTC)
 cases:=[]struct{name string;last sql.NullTime;enabled bool;wantStatus string;wantOnline bool}{
  {"fresh",sql.NullTime{Time:now.Add(-time.Minute),Valid:true},true,"online",true},
  {"stale",sql.NullTime{Time:now.Add(-3*time.Minute),Valid:true},true,"offline",false},
  {"missing",sql.NullTime{},true,"offline",false},
  {"disabled",sql.NullTime{Time:now,Valid:true},false,"offline",false},
  {"future clock",sql.NullTime{Time:now.Add(time.Minute),Valid:true},true,"offline",false},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){got,online:=regionHealth(tc.last,tc.enabled,now);if got!=tc.wantStatus||online!=tc.wantOnline{t.Fatalf("regionHealth()=(%q,%v), want (%q,%v)",got,online,tc.wantStatus,tc.wantOnline)}})}
}

func TestValidateRegionHeartbeat(t *testing.T){
 valid:=RegionHeartbeat{LoadPercent:75,ActiveClients:75,CapacityClients:100,AgentVersion:"23.1"}
 if err:=validateRegionHeartbeat(valid);err!=nil{t.Fatalf("valid heartbeat rejected: %v",err)}
 cases:=[]RegionHeartbeat{
  {LoadPercent:-1,ActiveClients:0,CapacityClients:10},
  {LoadPercent:101,ActiveClients:0,CapacityClients:10},
  {LoadPercent:0,ActiveClients:-1,CapacityClients:10},
  {LoadPercent:0,ActiveClients:11,CapacityClients:10},
  {LoadPercent:0,ActiveClients:0,CapacityClients:-1},
  {LoadPercent:0,ActiveClients:0,CapacityClients:10,AgentVersion:string(make([]byte,65))},
 }
 for i,h:=range cases{if err:=validateRegionHeartbeat(h);err==nil{t.Errorf("case %d: expected validation error",i)}}
}
