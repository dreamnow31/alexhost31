package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func withTrafficCheckpointFixture(t *testing.T, dbPath string) (*accessRuntime, func()) {
	t.Helper()
	oldDB, oldDBFile, oldRegistry := db, dbFile, accessRuntimes
	oldDirty := atomic.LoadInt32(&dbTrafficDirty)
	dbFile = dbPath
	db = &Database{
		MainPassword: "main-fixture",
		Passwords: map[string]*PasswordEntry{
			"client-fixture": {TrafficSessionID: "AbCdEf0123456789_-AbCd"},
		},
		Devices: make(map[string]*ClientDevice),
	}
	accessRuntimes = newAccessRuntimeRegistry()
	item := &accessRuntime{identity: accessIdentity{id: "fixture", password: "client-fixture"}}
	item.pendingDown.Store(1234)
	item.pendingUp.Store(5678)
	accessRuntimes.items[item.identity.id] = item
	atomic.StoreInt32(&dbTrafficDirty, 0)
	return item, func() {
		db, dbFile, accessRuntimes = oldDB, oldDBFile, oldRegistry
		atomic.StoreInt32(&dbTrafficDirty, oldDirty)
	}
}

func TestCheckpointAccessTrafficPersistsPendingDeltas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	item, cleanup := withTrafficCheckpointFixture(t, path)
	defer cleanup()

	if err := checkpointAccessTraffic(); err != nil {
		t.Fatal(err)
	}
	if item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 {
		t.Fatalf("pending counters were not drained: down=%d up=%d", item.pendingDown.Load(), item.pendingUp.Load())
	}
	if atomic.LoadInt32(&dbTrafficDirty) != 0 {
		t.Fatal("successful checkpoint left the database dirty")
	}
	loaded, err := loadDatabaseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	entry := loaded.Passwords["client-fixture"]
	if entry == nil || entry.DownBytes != 1234 || entry.UpBytes != 5678 {
		t.Fatalf("persisted traffic counters = %+v", entry)
	}
	if len(entry.Traffic) != 1 || entry.Traffic[0].DownBytes != 1234 || entry.Traffic[0].UpBytes != 5678 {
		t.Fatalf("persisted traffic bucket = %+v", entry.Traffic)
	}
}

func TestCheckpointAccessTrafficKeepsDirtyFlagAfterStorageFailure(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	item, cleanup := withTrafficCheckpointFixture(t, filepath.Join(blocker, "child", "passwords.json"))
	defer cleanup()

	err := checkpointAccessTraffic()
	if err == nil {
		t.Fatal("checkpoint unexpectedly succeeded below a regular file")
	}
	if !atomic.CompareAndSwapInt32(&dbTrafficDirty, 1, 1) {
		t.Fatal("failed checkpoint cleared the dirty flag")
	}
	if item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 {
		t.Fatalf("durable in-memory delta was unexpectedly re-queued: down=%d up=%d", item.pendingDown.Load(), item.pendingUp.Load())
	}
	if db.Passwords["client-fixture"].DownBytes != 1234 || db.Passwords["client-fixture"].UpBytes != 5678 {
		t.Fatal("failed checkpoint discarded the in-memory counters")
	}
}

func TestTrafficCheckpointIntervalBoundsInMemoryWindow(t *testing.T) {
	if trafficCheckpointInterval <= 0 || trafficCheckpointInterval > time.Second {
		t.Fatalf("traffic checkpoint interval = %s, want (0, 1s]", trafficCheckpointInterval)
	}
	if errors.Is(nil, nil) {
		// Keep the standard errors import used for a stable, explicit test
		// dependency check without introducing a custom error fixture.
	}
}
