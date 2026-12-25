package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTrafficOutboxRoundTripsAndDoesNotPersistCredentials(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "traffic-outbox.json")
	snapshot, err := newTrafficSnapshot("session-opaque-123", false, 1, 1200, 3400)
	if err != nil {
		t.Fatal(err)
	}
	outbox := trafficOutbox{Version: trafficOutboxVersion, Snapshots: []trafficSnapshot{snapshot}}
	if err := persistTrafficOutbox(path, outbox); err != nil {
		t.Fatalf("persistTrafficOutbox() error = %v", err)
	}
	loaded, err := loadTrafficOutbox(path)
	if err != nil {
		t.Fatalf("loadTrafficOutbox() error = %v", err)
	}
	if len(loaded.Snapshots) != 1 || loaded.Snapshots[0].ID != snapshot.ID {
		t.Fatalf("unexpected restored snapshots: %#v", loaded.Snapshots)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "client-secret") {
		t.Fatal("outbox must not contain a client password")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("outbox permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestTrafficOutboxRejectsCorruptedFileWithoutOverwritingIt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "traffic-outbox.json")
	snapshot, err := newTrafficSnapshot("session-corrupt", false, 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := persistTrafficOutbox(path, trafficOutbox{Snapshots: []trafficSnapshot{snapshot}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"snapshots":[],"checksum":"bad"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTrafficOutbox(path); err == nil {
		t.Fatal("corrupted outbox must be rejected")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"version":1,"snapshots":[],"checksum":"bad"}` {
		t.Fatal("corrupted outbox was unexpectedly modified")
	}
}

func TestFlushAccessTrafficKeepsCountersWhenOutboxCannotBeRead(t *testing.T) {
	previousDB, previousFile := db, dbFile
	previousRuntimes := accessRuntimes
	previousDirty := atomic.LoadInt32(&dbTrafficDirty)
	t.Cleanup(func() {
		db, dbFile, accessRuntimes = previousDB, previousFile, previousRuntimes
		atomic.StoreInt32(&dbTrafficDirty, previousDirty)
	})

	dir := t.TempDir()
	dbFile = filepath.Join(dir, "passwords.json")
	if err := os.Mkdir(dbFile+".traffic-outbox", 0700); err != nil {
		t.Fatal(err)
	}
	db = &Database{
		MainPassword: "owner-secret",
		Passwords: map[string]*PasswordEntry{
			"client-secret": {TrafficSessionID: "session-pending"},
		},
		Devices: make(map[string]*ClientDevice),
	}
	accessRuntimes = newAccessRuntimeRegistry()
	item := &accessRuntime{identity: accessIdentity{id: "pass:pending", password: "client-secret"}}
	item.pendingDown.Store(1200)
	item.pendingUp.Store(3400)
	accessRuntimes.items[item.identity.id] = item
	atomic.StoreInt32(&dbTrafficDirty, 0)

	flushAccessTraffic()

	if item.pendingDown.Load() != 1200 || item.pendingUp.Load() != 3400 {
		t.Fatalf("counters changed after outbox read failure: down=%d up=%d", item.pendingDown.Load(), item.pendingUp.Load())
	}
}

func TestTrafficOutboxReplaysAfterDatabaseCheckpointFailureExactlyOnce(t *testing.T) {
	previousDB, previousFile := db, dbFile
	previousDirty := atomic.LoadInt32(&dbTrafficDirty)
	t.Cleanup(func() {
		db, dbFile = previousDB, previousFile
		atomic.StoreInt32(&dbTrafficDirty, previousDirty)
	})

	dir := t.TempDir()
	dbFile = filepath.Join(dir, "passwords.json")
	db = &Database{
		MainPassword: "owner-secret",
		Passwords: map[string]*PasswordEntry{
			"client-secret": {TrafficSessionID: "session-replay"},
			"broken-entry":  nil, // Force the first database checkpoint to fail validation.
		},
		Devices: make(map[string]*ClientDevice),
	}
	item := &accessRuntime{identity: accessIdentity{id: "pass:replay", password: "client-secret"}}
	item.pendingDown.Store(700)
	item.pendingUp.Store(900)

	dbMutex.Lock()
	err := flushAccessTrafficDurably([]*accessRuntime{item})
	dbMutex.Unlock()
	if err == nil {
		t.Fatal("expected invalid database entry to reject the first checkpoint")
	}
	if item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 {
		t.Fatal("durably queued counters should be removed from volatile pending counters")
	}
	outboxPath := trafficOutboxPath()
	outbox, err := loadTrafficOutbox(outboxPath)
	if err != nil || len(outbox.Snapshots) != 1 {
		t.Fatalf("durable snapshot missing after checkpoint failure: snapshots=%d err=%v", len(outbox.Snapshots), err)
	}

	// Simulate process restart: reload the last committed database state while
	// retaining the fsynced outbox file.
	db = &Database{
		MainPassword: "owner-secret",
		Passwords: map[string]*PasswordEntry{
			"client-secret": {TrafficSessionID: "session-replay"},
		},
		Devices: make(map[string]*ClientDevice),
	}
	if err := persistDatabaseFile(dbFile, db); err != nil {
		t.Fatalf("write restart fixture: %v", err)
	}
	dbMutex.Lock()
	err = applyTrafficOutboxLocked()
	dbMutex.Unlock()
	if err != nil {
		t.Fatalf("replay durable outbox: %v", err)
	}
	entry := db.Passwords["client-secret"]
	if entry.DownBytes != 700 || entry.UpBytes != 900 || entry.TrafficSnapshotSequence != 1 {
		t.Fatalf("snapshot was not applied exactly once: %#v", entry)
	}
	if _, err := os.Stat(outboxPath); !os.IsNotExist(err) {
		t.Fatalf("outbox was not acknowledged after durable database save: stat err=%v", err)
	}
}


func TestTrafficOutboxSkipsSnapshotAlreadyCommittedToDatabase(t *testing.T) {
	previousDB, previousFile := db, dbFile
	previousDirty := atomic.LoadInt32(&dbTrafficDirty)
	t.Cleanup(func() {
		db, dbFile = previousDB, previousFile
		atomic.StoreInt32(&dbTrafficDirty, previousDirty)
	})

	dir := t.TempDir()
	dbFile = filepath.Join(dir, "passwords.json")
	db = &Database{
		MainPassword: "owner-secret",
		Passwords: map[string]*PasswordEntry{
			"client-secret": {
				TrafficSessionID:        "session-committed",
				TrafficSnapshotSequence: 1,
				DownBytes:               700,
				UpBytes:                 900,
			},
		},
		Devices: make(map[string]*ClientDevice),
	}
	if err := persistDatabaseFile(dbFile, db); err != nil {
		t.Fatal(err)
	}
	snapshot, err := newTrafficSnapshot("session-committed", false, 1, 700, 900)
	if err != nil {
		t.Fatal(err)
	}
	if err := persistTrafficOutbox(trafficOutboxPath(), trafficOutbox{Snapshots: []trafficSnapshot{snapshot}}); err != nil {
		t.Fatal(err)
	}

	dbMutex.Lock()
	err = applyTrafficOutboxLocked()
	dbMutex.Unlock()
	if err != nil {
		t.Fatalf("acknowledge already committed snapshot: %v", err)
	}
	entry := db.Passwords["client-secret"]
	if entry.DownBytes != 700 || entry.UpBytes != 900 || entry.TrafficSnapshotSequence != 1 {
		t.Fatalf("already committed snapshot was applied twice: %#v", entry)
	}
	if _, err := os.Stat(trafficOutboxPath()); !os.IsNotExist(err) {
		t.Fatalf("committed snapshot was not removed from outbox: %v", err)
	}
}
