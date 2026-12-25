package main

import "testing"

func TestRequireLoopback(t *testing.T) {
 for _,address:=range []string{"127.0.0.1:8787","[::1]:8787"}{if err:=requireLoopback(address);err!=nil{t.Errorf("%s rejected: %v",address,err)}}
 for _,address:=range []string{"0.0.0.0:8787","192.0.2.1:8787","localhost:8787","bad"}{if err:=requireLoopback(address);err==nil{t.Errorf("%s should be rejected",address)}}
}

func TestValidTrafficSnapshotAcknowledgement(t *testing.T) {
 tests := []struct {
  name string
  accepted, duplicate, stale bool
  acknowledged, sent int64
  want bool
 }{
  {name:"exact accepted",accepted:true,acknowledged:7,sent:7,want:true},
  {name:"exact duplicate",accepted:true,duplicate:true,acknowledged:7,sent:7,want:true},
  {name:"duplicate wrong sequence",accepted:true,duplicate:true,acknowledged:8,sent:7},
  {name:"stale higher high-water",accepted:true,stale:true,acknowledged:8,sent:7,want:true},
  {name:"stale equal sequence",accepted:true,stale:true,acknowledged:7,sent:7},
  {name:"stale lower sequence",accepted:true,stale:true,acknowledged:6,sent:7},
  {name:"duplicate and stale",accepted:true,duplicate:true,stale:true,acknowledged:8,sent:7},
  {name:"not accepted",acknowledged:7,sent:7},
  {name:"ordinary wrong sequence",accepted:true,acknowledged:8,sent:7},
  {name:"invalid sent sequence",accepted:true,acknowledged:0,sent:0},
 }
 for _,tt:=range tests {
  t.Run(tt.name,func(t *testing.T){
   if got:=validTrafficSnapshotAcknowledgement(tt.accepted,tt.duplicate,tt.stale,tt.acknowledged,tt.sent);got!=tt.want{
    t.Fatalf("validTrafficSnapshotAcknowledgement()=%v, want %v",got,tt.want)
   }
  })
 }
}
