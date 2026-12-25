package regionagent

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestReadAccountTrafficSnapshotsIncludesDeletedCredentialTombstones(t *testing.T) {
	key:=[]byte(strings.Repeat("k",32))
	ref:="123e4567-e89b-12d3-a456-426614174000"
	password:=deriveClientPassword(key,ref)
	executor:=&recordingExecutor{responses:[]AdminResponse{{
		OK:true,
		DeletedTraffic:map[string]AdminDeletedTrafficCredential{
			trafficCredentialHistoryKey(password):{
				TrafficSessionID:"AbCdEf0123456789_-AbCd",
				TrafficHistory:[]AdminTrafficGenerationSnapshot{
					{Generation:2,UpBytes:100,DownBytes:200,ObservedAt:time.Now().Add(-time.Hour).Unix()},
					{Generation:3,UpBytes:150,DownBytes:250,ObservedAt:time.Now().Add(-time.Minute).Unix()},
				},
			},
		},
	}}}
	got,err:=ReadAccountTrafficSnapshots(context.Background(),executor,key,[]string{ref})
	if err!=nil{t.Fatal(err)}
	if len(got)!=2{t.Fatalf("deleted credential observations=%+v",got)}
	for i,want:=range []struct{generation,up,down int64}{{2,100,200},{3,150,250}}{
		if got[i].CounterGeneration!=want.generation||got[i].UploadedBytes!=want.up||got[i].DownloadedBytes!=want.down||!got[i].Finalized{
			t.Fatalf("deleted credential observation %d=%+v",i,got[i])
		}
	}
}
