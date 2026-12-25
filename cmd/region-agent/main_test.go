package main

import (
 "testing"

 "wg-turn-client/regionagent"
)

func TestRequireLoopback(t *testing.T) {
 for _,address:=range []string{"127.0.0.1:8787","[::1]:8787"}{if err:=requireLoopback(address);err!=nil{t.Errorf("%s rejected: %v",address,err)}}
 for _,address:=range []string{"0.0.0.0:8787","192.0.2.1:8787","localhost:8787","bad"}{if err:=requireLoopback(address);err==nil{t.Errorf("%s should be rejected",address)}}
}


func TestValidTrafficSnapshotAcknowledgementRequiresExactSequence(t *testing.T) {
 snapshot := regionagent.TrafficSnapshot{Sequence: 5}
 tests := []struct {
  name string
  ack trafficSnapshotAcknowledgement
  want bool
 }{
  {name: "accepted exact", ack: trafficSnapshotAcknowledgement{Accepted: true, Sequence: 5}, want: true},
  {name: "duplicate exact", ack: trafficSnapshotAcknowledgement{Accepted: true, Duplicate: true, Sequence: 5}, want: true},
  {name: "duplicate wrong sequence", ack: trafficSnapshotAcknowledgement{Accepted: true, Duplicate: true, Sequence: 6}, want: false},
  {name: "stale newer high water mark", ack: trafficSnapshotAcknowledgement{Accepted: true, Stale: true, Sequence: 6}, want: true},
  {name: "stale equal sequence", ack: trafficSnapshotAcknowledgement{Accepted: true, Stale: true, Sequence: 5}, want: false},
  {name: "stale lower sequence", ack: trafficSnapshotAcknowledgement{Accepted: true, Stale: true, Sequence: 4}, want: false},
  {name: "both duplicate and stale", ack: trafficSnapshotAcknowledgement{Accepted: true, Duplicate: true, Stale: true, Sequence: 5}, want: false},
  {name: "not accepted", ack: trafficSnapshotAcknowledgement{Sequence: 5}, want: false},
  {name: "fresh wrong sequence", ack: trafficSnapshotAcknowledgement{Accepted: true, Sequence: 4}, want: false},
 }
 for _, tt := range tests {
  t.Run(tt.name, func(t *testing.T) {
   if got := validTrafficSnapshotAcknowledgement(tt.ack, snapshot); got != tt.want {
    t.Fatalf("validTrafficSnapshotAcknowledgement() = %v, want %v", got, tt.want)
   }
  })
 }
}
