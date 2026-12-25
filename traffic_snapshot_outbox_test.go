package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrafficSnapshotOutboxPersistsAndSequencesAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	now := time.Unix(1_800_000_000, 0).UTC()
	outbox, err := openTrafficSnapshotOutbox(path)
	if err != nil { t.Fatal(err) }
	first, err := outbox.enqueue("credential-session-a", 3, 120, 45, now)
	if err != nil { t.Fatal(err) }
	if first.Sequence != 1 || first.ID == "" { t.Fatalf("unexpected first snapshot: %+v", first) }

	reopened, err := openTrafficSnapshotOutbox(path)
	if err != nil { t.Fatal(err) }
	second, err := reopened.enqueue("credential-session-a", 3, 9, 2, now.Add(time.Second))
	if err != nil { t.Fatal(err) }
	if second.Sequence != 2 { t.Fatalf("sequence after restart = %d, want 2", second.Sequence) }
	pending := reopened.pending(now, 10)
	if len(pending) != 2 || pending[0].ID != first.ID || pending[1].ID != second.ID {
		t.Fatalf("unexpected pending snapshots: %+v", pending)
	}
}

func TestTrafficSnapshotOutboxRetryBackoffAndAck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	now := time.Unix(1_800_000_000, 0).UTC()
	outbox, err := openTrafficSnapshotOutbox(path)
	if err != nil { t.Fatal(err) }
	snapshot, err := outbox.enqueue("session-b", 1, 1, 0, now)
	if err != nil { t.Fatal(err) }
	if err := outbox.markAttempt(snapshot.ID, now, errors.New("network down")); err != nil { t.Fatal(err) }
	if got := outbox.pending(now.Add(500*time.Millisecond), 10); len(got) != 0 {
		t.Fatalf("snapshot retried before backoff: %+v", got)
	}
	if got := outbox.pending(now.Add(time.Second), 10); len(got) != 1 || got[0].Attempts != 1 || got[0].LastError != "network down" {
		t.Fatalf("snapshot missing after retry delay: %+v", got)
	}
	reopened, err := openTrafficSnapshotOutbox(path)
	if err != nil { t.Fatal(err) }
	if err := reopened.ack(snapshot.ID); err != nil { t.Fatal(err) }
	if got := reopened.pending(now.Add(time.Hour), 10); len(got) != 0 {
		t.Fatalf("acknowledged snapshot remains pending: %+v", got)
	}
	next, err := reopened.enqueue("session-b", 1, 7, 0, now.Add(time.Hour))
	if err != nil { t.Fatal(err) }
	if next.Sequence != 2 { t.Fatalf("sequence reset after ACK: %d", next.Sequence) }
}

func TestTrafficSnapshotOutboxRejectsCorruptOrSymlinkedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "traffic-outbox.json")
	if err := os.WriteFile(path, []byte(`{"version":99,"next_sequences":{},"snapshots":[]}`), 0600); err != nil { t.Fatal(err) }
	if _, err := openTrafficSnapshotOutbox(path); !errors.Is(err, errTrafficOutboxCorrupt) {
		t.Fatalf("corrupt outbox error = %v", err)
	}
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, path); err != nil { t.Skipf("symlink unavailable: %v", err) }
	if _, err := openTrafficSnapshotOutbox(path); !errors.Is(err, errTrafficOutboxCorrupt) {
		t.Fatalf("symlink outbox error = %v", err)
	}
}

func TestTrafficSnapshotOutboxDoesNotAckOnDeliveryWithoutConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-outbox.json")
	now := time.Unix(1_800_000_000, 0).UTC()
	outbox, err := openTrafficSnapshotOutbox(path)
	if err != nil { t.Fatal(err) }
	snapshot, err := outbox.enqueue("session-c", 4, 3, 5, now)
	if err != nil { t.Fatal(err) }
	if err := outbox.markAttempt(snapshot.ID, now, nil); err != nil { t.Fatal(err) }
	if got := outbox.pending(now.Add(time.Second), 10); len(got) != 1 {
		t.Fatalf("unacknowledged delivery was removed: %+v", got)
	}
}
