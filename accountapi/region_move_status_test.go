package accountapi

import (
	"context"
	"errors"
	"testing"
)

type regionMoveStatusFakeStore struct { move RegionMove; err error }
func (s regionMoveStatusFakeStore) LatestRegionMove(context.Context,string)(RegionMove,error){return s.move,s.err}

func TestRegionMoveStatusStoreMissingOperation(t *testing.T) {
	store:=regionMoveStatusFakeStore{err:ErrRegionMoveNotFound}
	if _,err:=store.LatestRegionMove(context.Background(),"123e4567-e89b-12d3-a456-426614174000");!errors.Is(err,ErrRegionMoveNotFound) {
		t.Fatalf("error=%v, want ErrRegionMoveNotFound",err)
	}
}
