package regionagent

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestReadAccountTrafficSnapshotsUsesOneAdminListAndMapsDirections(t *testing.T) {
	key:=[]byte(strings.Repeat("k",32))
	refA:="123e4567-e89b-12d3-a456-426614174000"
	refB:="123e4567-e89b-12d3-a456-426614174001"
	executor:=&recordingExecutor{responses:[]AdminResponse{{
		OK:true,
		Passwords:[]AdminPassword{
			{Password:deriveClientPassword(key,refA),TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficGeneration:2,UpBytes:100,DownBytes:200,TrafficHistory:[]AdminTrafficGenerationSnapshot{{Generation:1,UpBytes:80,DownBytes:150,ObservedAt:time.Now().Add(-time.Hour).Unix()}}},
			{Password:deriveClientPassword(key,refB),TrafficSessionID:"ZbCdEf0123456789_-AbCd",TrafficGeneration:0,UpBytes:300,DownBytes:400},
			{Password:"unrelated",TrafficSessionID:"QbCdEf0123456789_-AbCd",TrafficGeneration:0,UpBytes:1,DownBytes:2},
		},
	}}}
	got,err:=ReadAccountTrafficSnapshots(context.Background(),executor,key,[]string{refA,refB})
	if err!=nil{t.Fatal(err)}
	if len(got)!=3{t.Fatalf("observations=%+v",got)}
	if got[0].RemoteAccountRef!=refA||got[0].UploadedBytes!=80||got[0].DownloadedBytes!=150||got[0].CounterGeneration!=1||!got[0].Finalized{
		t.Fatalf("finalized generation observation mismatch: %+v",got[0])
	}
	if got[1].RemoteAccountRef!=refA||got[1].UploadedBytes!=100||got[1].DownloadedBytes!=200||got[1].CounterGeneration!=2{
		t.Fatalf("current generation direction or identity mismatch: %+v",got[1])
	}
	if got[2].RemoteAccountRef!=refB||got[2].UploadedBytes!=300||got[2].DownloadedBytes!=400{
		t.Fatalf("second account observation mismatch: %+v",got[2])
	}
	if len(executor.calls)!=1||len(executor.calls[0])!=1||executor.calls[0][0]!="list"{t.Fatalf("expected one list command, got %#v",executor.calls)}
}

func TestReadAccountTrafficSnapshotsRejectsInvalidCentralBinding(t *testing.T) {
	executor:=&recordingExecutor{}
	if _,err:=ReadAccountTrafficSnapshots(context.Background(),executor,[]byte(strings.Repeat("k",32)),[]string{"not-a-uuid"});err==nil{
		t.Fatal("invalid central account reference was accepted")
	}
	if len(executor.calls)!=0{t.Fatal("invalid binding triggered local admin access")}
}

func TestAcknowledgeTrafficGenerationUsesSessionBoundLocalCommand(t *testing.T) {
	key:=[]byte(strings.Repeat("k",32))
	ref:="123e4567-e89b-12d3-a456-426614174000"
	executor:=&recordingExecutor{responses:[]AdminResponse{{OK:true}}}
	snapshot:=TrafficSnapshot{RemoteAccountRef:ref,TrafficSessionID:"AbCdEf0123456789_-AbCd",CounterGeneration:7,Sequence:2}
	if err:=AcknowledgeTrafficGeneration(context.Background(),executor,key,snapshot);err!=nil{t.Fatal(err)}
	if len(executor.calls)!=1||len(executor.calls[0])!=6{t.Fatalf("unexpected acknowledgement command: %#v",executor.calls)}
	joined:=strings.Join(executor.calls[0]," ")
	for _,expected:=range []string{"ack-traffic-generation","--password="+deriveClientPassword(key,ref),"--session-id="+snapshot.TrafficSessionID,"--generation=7","--uploaded-bytes=0","--downloaded-bytes=0"}{
		if !strings.Contains(joined,expected){t.Fatalf("ack command missing %s: %s",expected,joined)}
	}
}
