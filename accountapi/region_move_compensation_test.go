package accountapi

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRegionMoveCoordinatorTreatsMissingTargetAsCompensated(t *testing.T) {
	events:=[]string{}
	accountID:="123e4567-e89b-12d3-a456-426614174000"
	store:=&fakeRegionMoveStore{events:&events}
	source:=&fakeRegionMoveAgent{region:"de-old",events:&events}
	target:=&fakeRegionMoveAgent{region:"nl-new",events:&events,statusErr:errors.New("provision request timed out"),actionErr:ErrRegionalAccountNotFound}
	coordinator:=RegionMoveCoordinator{Store:store,Agents:fakeRegionMoveAgents{"de-old":source,"nl-new":target}}
	got,err:=coordinator.MoveAccount(context.Background(),accountID,"nl-new","idempotency-key-0005")
	if err==nil { t.Fatal("expected provisioning timeout to be returned") }
	if got.Status!=regionMoveRolledBack { t.Fatalf("status=%q, want rolled_back",got.Status) }
	if indexOfEvent(events,"deactivate:nl-new")<0 { t.Fatalf("target compensation was not attempted: %v",events) }
	if got.TargetRemoteRef!=accountID { t.Fatalf("target ref was not journaled before provision: %q",got.TargetRemoteRef) }
	_ = time.Second
}
