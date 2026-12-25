package regionagent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testTrafficObservation() TrafficObservation {
	return TrafficObservation{
		RemoteAccountRef:"123e4567-e89b-12d3-a456-426614174000",
		TrafficSessionID:"AbCdEf0123456789_-AbCd",
		CounterGeneration:0,
		UploadedBytes:100,
		DownloadedBytes:250,
		ObservedAt:time.Now().UTC().Add(-time.Minute),
	}
}

func TestTrafficOutboxPersistsCoalescesAndAcknowledgesExactSnapshots(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state","traffic-outbox.json")
	outbox,err:=OpenTrafficOutbox(path)
	if err!=nil{t.Fatal(err)}
	first:=testTrafficObservation()
	changed,err:=outbox.Observe(first)
	if err!=nil||!changed{t.Fatalf("first Observe changed=%v err=%v",changed,err)}
	pending:=outbox.Pending()
	if len(pending)!=1||pending[0].Sequence!=1{t.Fatalf("first pending=%+v",pending)}
	firstSnapshot:=pending[0]

	// Restart restores the exact pending payload and sequence.
	reopened,err:=OpenTrafficOutbox(path)
	if err!=nil{t.Fatal(err)}
	pending=reopened.Pending()
	if len(pending)!=1||!sameTrafficSnapshot(pending[0],firstSnapshot){t.Fatalf("restored pending=%+v",pending)}

	// A later cumulative observation coalesces the pending item, but advances
	// the persisted sequence so an acknowledgement for the old item is inert.
	second:=first
	second.UploadedBytes=150
	second.DownloadedBytes=300
	second.ObservedAt=time.Now().UTC()
	changed,err=reopened.Observe(second)
	if err!=nil||!changed{t.Fatalf("second Observe changed=%v err=%v",changed,err)}
	pending=reopened.Pending()
	if len(pending)!=1||pending[0].Sequence!=2||pending[0].UploadedBytes!=150{t.Fatalf("coalesced pending=%+v",pending)}
	if acked,err:=reopened.Ack(firstSnapshot);err!=nil||acked{t.Fatalf("old acknowledgement acked=%v err=%v",acked,err)}

	// A reset generation has its own sequence and does not erase the old
	// generation's unacknowledged snapshot.
	reset:=second
	reset.CounterGeneration=1
	reset.UploadedBytes=0
	reset.DownloadedBytes=0
	reset.ObservedAt=time.Now().UTC()
	if changed,err:=reopened.Observe(reset);err!=nil||!changed{t.Fatalf("reset Observe changed=%v err=%v",changed,err)}
	pending=reopened.Pending()
	if len(pending)!=2||pending[0].CounterGeneration!=0||pending[0].Sequence!=2||pending[1].CounterGeneration!=1||pending[1].Sequence!=1{
		t.Fatalf("pending across generations=%+v",pending)
	}
	if acked,err:=reopened.Ack(pending[1]);err!=nil||!acked{t.Fatalf("reset acknowledgement acked=%v err=%v",acked,err)}
	if len(reopened.Pending())!=1{t.Fatalf("old generation pending was lost: %+v",reopened.Pending())}
	if !reopened.IsAcknowledged(reset){t.Fatal("durably acknowledged reset generation was not recognized")}
	if reopened.IsAcknowledged(first){t.Fatal("superseded old snapshot was incorrectly marked acknowledged")}

	if acked,err:=reopened.Ack(pending[0]);err!=nil||!acked{t.Fatalf("current acknowledgement acked=%v err=%v",acked,err)}
	next:=second
	next.UploadedBytes=175
	next.DownloadedBytes=325
	next.ObservedAt=time.Now().UTC()
	if changed,err:=reopened.Observe(next);err!=nil||!changed{t.Fatalf("post-ack Observe changed=%v err=%v",changed,err)}
	if got:=reopened.Pending();len(got)!=1||got[0].Sequence!=3{t.Fatalf("sequence was reused after ack: %+v",got)}

	// Recreating the same visible account gets a different lifecycle ID and a
	// separate sequence stream; prior session records are retained.
	recreated:=next
	recreated.TrafficSessionID="Z"+recreated.TrafficSessionID[:21]
	recreated.CounterGeneration=0
	recreated.UploadedBytes=5
	recreated.DownloadedBytes=7
	recreated.ObservedAt=time.Now().UTC()
	if changed,err:=reopened.Observe(recreated);err!=nil||!changed{t.Fatalf("recreated session Observe changed=%v err=%v",changed,err)}
	pending=reopened.Pending()
	if len(pending)!=2{t.Fatalf("recreated session did not retain both streams: %+v",pending)}
}

func TestTrafficOutboxRejectsCounterRollbackAndCorruptState(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"traffic-outbox.json")
	outbox,err:=OpenTrafficOutbox(path)
	if err!=nil{t.Fatal(err)}
	in:=testTrafficObservation()
	if _,err:=outbox.Observe(in);err!=nil{t.Fatal(err)}
	decreased:=in
	decreased.UploadedBytes--
	if _,err:=outbox.Observe(decreased);!errors.Is(err,ErrTrafficOutboxRollback){t.Fatalf("rollback error=%v",err)}

	corruptPath:=filepath.Join(t.TempDir(),"corrupt.json")
	if err:=os.WriteFile(corruptPath,[]byte("{not-json"),0600);err!=nil{t.Fatal(err)}
	if _,err:=OpenTrafficOutbox(corruptPath);err==nil{t.Fatal("corrupt outbox was accepted")}

	linkPath:=filepath.Join(t.TempDir(),"link.json")
	if err:=os.Symlink(path,linkPath);err!=nil{t.Skipf("symlink unavailable: %v",err)}
	if _,err:=OpenTrafficOutbox(linkPath);err==nil{t.Fatal("symlink outbox was accepted")}
}

func TestTrafficOutboxRejectsInvalidObservation(t *testing.T) {
	outbox,err:=OpenTrafficOutbox(filepath.Join(t.TempDir(),"outbox.json"))
	if err!=nil{t.Fatal(err)}
	cases:=[]struct{name string;mutate func(*TrafficObservation)}{
		{"invalid account",func(s *TrafficObservation){s.RemoteAccountRef="not-a-uuid"}},
		{"invalid session",func(s *TrafficObservation){s.TrafficSessionID="short"}},
		{"negative generation",func(s *TrafficObservation){s.CounterGeneration=-1}},
		{"negative upload",func(s *TrafficObservation){s.UploadedBytes=-1}},
		{"negative download",func(s *TrafficObservation){s.DownloadedBytes=-1}},
		{"missing time",func(s *TrafficObservation){s.ObservedAt=time.Time{}}},
		{"future time",func(s *TrafficObservation){s.ObservedAt=time.Now().UTC().Add(10*time.Minute)}},
	}
	for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){in:=testTrafficObservation();tc.mutate(&in);if _,err:=outbox.Observe(in);!errors.Is(err,ErrTrafficOutboxInvalid){t.Fatalf("error=%v",err)}})}
}

func TestTrafficOutboxMarksExistingPendingSnapshotFinalizedAfterReset(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"traffic-outbox.json")
	outbox,err:=OpenTrafficOutbox(path)
	if err!=nil{t.Fatal(err)}
	observation:=testTrafficObservation()
	if _,err:=outbox.Observe(observation);err!=nil{t.Fatal(err)}
	if pending:=outbox.Pending();len(pending)!=1||pending[0].Finalized{t.Fatalf("new active generation unexpectedly finalized: %+v",pending)}
	observation.Finalized=true
	if changed,err:=outbox.Observe(observation);err!=nil||changed{t.Fatalf("same counters finalization changed=%v err=%v",changed,err)}
	pending:=outbox.Pending()
	if len(pending)!=1||!pending[0].Finalized{t.Fatalf("pending snapshot was not marked finalized: %+v",pending)}
	reopened,err:=OpenTrafficOutbox(path)
	if err!=nil{t.Fatal(err)}
	pending=reopened.Pending()
	if len(pending)!=1||!pending[0].Finalized{t.Fatalf("finalized marker did not survive restart: %+v",pending)}
}

func TestTrafficOutboxFinalizedSnapshotRejectsStaleAcknowledgement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	outbox, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	observation := testTrafficObservation()
	if _, err := outbox.Observe(observation); err != nil { t.Fatal(err) }
	stale := outbox.Pending()[0]

	observation.Finalized = true
	if changed, err := outbox.Observe(observation); err != nil || changed {
		t.Fatalf("finalization update changed=%v err=%v", changed, err)
	}
	reopened, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	pending := reopened.Pending()
	if len(pending) != 1 || !pending[0].Finalized { t.Fatalf("finalized pending snapshot was not restored: %+v", pending) }
	if acked, err := reopened.Ack(stale); err != nil || acked {
		t.Fatalf("stale non-final acknowledgement cleared finalized snapshot: acked=%v err=%v", acked, err)
	}
	if len(reopened.Pending()) != 1 { t.Fatal("stale acknowledgement removed the pending finalized snapshot") }
	if acked, err := reopened.Ack(pending[0]); err != nil || !acked {
		t.Fatalf("exact finalized acknowledgement failed: acked=%v err=%v", acked, err)
	}
}

func TestTrafficOutboxMigratesLegacyStateToChecksum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	outbox, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	if _, err := outbox.Observe(testTrafficObservation()); err != nil { t.Fatal(err) }

	var legacy struct {
		Version int `json:"version"`
		Streams map[string]trafficOutboxStream `json:"streams"`
	}
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := json.Unmarshal(data, &legacy); err != nil { t.Fatal(err) }
	data, err = json.Marshal(legacy)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }

	reopened, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	if len(reopened.Pending()) != 1 { t.Fatal("legacy pending snapshot was lost during migration") }
	var upgraded struct { Checksum string `json:"checksum"` }
	data, err = os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := json.Unmarshal(data, &upgraded); err != nil { t.Fatal(err) }
	if upgraded.Checksum == "" { t.Fatal("legacy outbox was not upgraded with a checksum") }
}

func TestTrafficOutboxRejectsValidJSONChecksumCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	outbox, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	if _, err := outbox.Observe(testTrafficObservation()); err != nil { t.Fatal(err) }

	var state trafficOutboxDiskState
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := json.Unmarshal(data, &state); err != nil { t.Fatal(err) }
	for key, stream := range state.Streams {
		stream.UploadedBytes++
		if stream.Pending != nil {
			pending := *stream.Pending
			pending.UploadedBytes++
			stream.Pending = &pending
		}
		state.Streams[key] = stream
		break
	}
	data, err = json.Marshal(state)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	if _, err := OpenTrafficOutbox(path); !errors.Is(err, ErrTrafficOutboxInvalid) {
		t.Fatalf("valid-JSON checksum corruption error=%v", err)
	}
}

func TestTrafficOutboxForgetsFinalizedStreamOnlyAfterAck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	outbox, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	observation := testTrafficObservation()
	if _, err := outbox.Observe(observation); err != nil { t.Fatal(err) }
	observation.Finalized = true
	if _, err := outbox.Observe(observation); err != nil { t.Fatal(err) }
	pending := outbox.Pending()
	if len(pending) != 1 || !pending[0].Finalized { t.Fatalf("finalized pending=%+v", pending) }
	if removed, err := outbox.ForgetFinalized(observation); err != nil || removed {
		t.Fatalf("pending finalized stream was forgotten before central ack: removed=%v err=%v", removed, err)
	}
	if pendingAck := outbox.AcknowledgedFinalized(); len(pendingAck) != 0 {
		t.Fatalf("pending finalized stream appeared in acknowledged cleanup queue: %+v", pendingAck)
	}
	if acked, err := outbox.Ack(pending[0]); err != nil || !acked {
		t.Fatalf("central acknowledgement acked=%v err=%v", acked, err)
	}
	acknowledged := outbox.AcknowledgedFinalized()
	if len(acknowledged) != 1 || !acknowledged[0].Finalized {
		t.Fatalf("acknowledged finalized stream was not exposed for crash recovery: %+v", acknowledged)
	}
	if removed, err := outbox.ForgetFinalized(observation); err != nil || !removed {
		t.Fatalf("acknowledged finalized stream cleanup removed=%v err=%v", removed, err)
	}
	if remaining := outbox.AcknowledgedFinalized(); len(remaining) != 0 {
		t.Fatalf("forgotten finalized stream remained in cleanup queue: %+v", remaining)
	}
	if len(outbox.Pending()) != 0 { t.Fatalf("pending snapshots after cleanup=%+v", outbox.Pending()) }
	reopened, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	if len(reopened.state.Streams) != 0 { t.Fatalf("finalized stream remained after durable cleanup: %+v", reopened.state.Streams) }
}

func TestTrafficOutboxObservePersistenceFailureDoesNotPublishSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "traffic-outbox.json")
	outbox, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	if err := os.RemoveAll(dir); err != nil { t.Fatal(err) }
	if err := os.WriteFile(dir, []byte("block"), 0600); err != nil { t.Fatal(err) }

	if changed, err := outbox.Observe(testTrafficObservation()); err == nil || changed {
		t.Fatalf("Observe on unavailable storage changed=%v err=%v", changed, err)
	}
	if pending := outbox.Pending(); len(pending) != 0 {
		t.Fatalf("failed persistence published an in-memory snapshot: %+v", pending)
	}
	if err := os.Remove(dir); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(dir, 0700); err != nil { t.Fatal(err) }
	if changed, err := outbox.Observe(testTrafficObservation()); err != nil || !changed {
		t.Fatalf("Observe retry changed=%v err=%v", changed, err)
	}
}

func TestTrafficOutboxAckPersistenceFailureRetainsPendingSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "traffic-outbox.json")
	outbox, err := OpenTrafficOutbox(path)
	if err != nil { t.Fatal(err) }
	observation := testTrafficObservation()
	if _, err := outbox.Observe(observation); err != nil { t.Fatal(err) }
	snapshot := outbox.Pending()[0]

	if err := os.RemoveAll(dir); err != nil { t.Fatal(err) }
	if err := os.WriteFile(dir, []byte("block"), 0600); err != nil { t.Fatal(err) }
	if acked, err := outbox.Ack(snapshot); err == nil || acked {
		t.Fatalf("Ack on unavailable storage acked=%v err=%v", acked, err)
	}
	if pending := outbox.Pending(); len(pending) != 1 || !sameTrafficSnapshot(pending[0], snapshot) {
		t.Fatalf("failed acknowledgement discarded pending snapshot: %+v", pending)
	}

	if err := os.Remove(dir); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(dir, 0700); err != nil { t.Fatal(err) }
	if acked, err := outbox.Ack(snapshot); err != nil || !acked {
		t.Fatalf("Ack retry acked=%v err=%v", acked, err)
	}
}
