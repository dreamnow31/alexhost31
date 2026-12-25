package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const trafficWALTestSessionID = "AbCdEf0123456789_-AbCd"

func withTrafficWALTestFixture(t *testing.T, path string, generation uint64, history []TrafficGenerationSnapshot, deleted bool) *accessRuntime {
	t.Helper()
	oldDB, oldDBFile, oldRegistry := db, dbFile, accessRuntimes
	oldDirty := atomic.LoadInt32(&dbTrafficDirty)
	oldWAL, oldPersisted := trafficWALState, trafficWALPersistedSequence
	oldUnavailable := trafficWALUnavailable.Load()
	oldRemove := removeTrafficCheckpointWALFile
	oldAfterDurable := trafficWALAfterDurableHook

	dbFile = path
	db = &Database{
		MainPassword: "wal-test-main",
		Passwords: make(map[string]*PasswordEntry),
		Devices: make(map[string]*ClientDevice),
		DeletedTraffic: make(map[string]DeletedTrafficCredential),
	}
	if !deleted {
		db.Passwords["wal-test-client"] = &PasswordEntry{
			TrafficSessionID: trafficWALTestSessionID,
			TrafficGeneration: generation,
			TrafficHistory: append([]TrafficGenerationSnapshot(nil), history...),
		}
	} else {
		db.DeletedTraffic["deleted-fixture"] = DeletedTrafficCredential{
			TrafficSessionID: trafficWALTestSessionID,
			TrafficHistory: append([]TrafficGenerationSnapshot(nil), history...),
		}
	}
	accessRuntimes = newAccessRuntimeRegistry()
	item := &accessRuntime{
		identity: accessIdentity{
			id: "pass:" + wrapKeyID("wal-test-client"),
			password: "wal-test-client",
			trafficSessionID: trafficWALTestSessionID,
			trafficGeneration: generation,
		},
		workers: make(map[*accessWorkerLease]struct{}),
	}
	accessRuntimes.items[item.identity.runtimeKey()] = item
	atomic.StoreInt32(&dbTrafficDirty, 0)
	trafficWALState = nil
	trafficWALPersistedSequence = db.TrafficWALSequence
	trafficWALUnavailable.Store(false)
	removeTrafficCheckpointWALFile = removeTrafficCheckpointWAL
	trafficWALAfterDurableHook = nil

	t.Cleanup(func() {
		db, dbFile, accessRuntimes = oldDB, oldDBFile, oldRegistry
		atomic.StoreInt32(&dbTrafficDirty, oldDirty)
		trafficWALState, trafficWALPersistedSequence = oldWAL, oldPersisted
		trafficWALUnavailable.Store(oldUnavailable)
		removeTrafficCheckpointWALFile = oldRemove
		trafficWALAfterDurableHook = oldAfterDurable
	})
	return item
}

func TestCheckpointTrafficWALPersistsCountersAndSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	item := withTrafficWALTestFixture(t, path, 0, nil, false)
	item.pendingDown.Store(1234)
	item.pendingUp.Store(5678)

	if err := checkpointTrafficWAL(); err != nil { t.Fatal(err) }
	if db.Passwords["wal-test-client"].DownBytes != 1234 || db.Passwords["wal-test-client"].UpBytes != 5678 {
		t.Fatalf("in-memory counters = %d/%d, want 1234/5678", db.Passwords["wal-test-client"].DownBytes, db.Passwords["wal-test-client"].UpBytes)
	}
	if db.TrafficWALSequence != 1 || trafficWALPersistedSequence != 1 {
		t.Fatalf("WAL sequence database=%d persisted=%d, want 1/1", db.TrafficWALSequence, trafficWALPersistedSequence)
	}
	if item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 { t.Fatal("pending counters were not drained") }
	if _, err := os.Stat(trafficCheckpointWALPath()); !os.IsNotExist(err) {
		t.Fatalf("WAL should be removed after database checkpoint, stat error=%v", err)
	}
	loaded, err := loadDatabaseFile(path)
	if err != nil { t.Fatal(err) }
	entry := loaded.Passwords["wal-test-client"]
	if entry == nil || entry.DownBytes != 1234 || entry.UpBytes != 5678 || loaded.TrafficWALSequence != 1 {
		t.Fatalf("persisted database entry=%+v sequence=%d", entry, loaded.TrafficWALSequence)
	}
}

func TestRecoverTrafficCheckpointWALReplaysBeforeStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	withTrafficWALTestFixture(t, path, 0, nil, false)
	if err := saveTrafficCheckpoint(); err != nil { t.Fatalf("persist initial database checkpoint: %v", err) }
	wal := &trafficCheckpointWAL{
		Version: trafficCheckpointWALVersion,
		Sequence: 1,
		Records: []trafficCheckpointWALRecord{{
			SessionID: trafficWALTestSessionID, Generation: 0, Day: trafficDayKey(time.Now()),
			DownBytes: 41, UpBytes: 59,
		}},
	}
	if err := writeTrafficCheckpointWAL(trafficCheckpointWALPath(), wal); err != nil { t.Fatal(err) }
	if err := validateTrafficWALRecordsLocked(wal.Records); err != nil { t.Fatal(err) }
	applyTrafficWALRecordsLocked(wal.Records)
	db.TrafficWALSequence = wal.Sequence
	if db.Passwords["wal-test-client"].DownBytes != 41 || db.Passwords["wal-test-client"].UpBytes != 59 {
		t.Fatal("in-memory apply simulation did not apply the durable WAL")
	}
	// Simulate process death before the database checkpoint: discard all
	// volatile state and reload the older on-disk database.
	reloaded, err := loadDatabaseFile(path)
	if err != nil { t.Fatal(err) }
	db = reloaded
	trafficWALState = nil
	trafficWALPersistedSequence = db.TrafficWALSequence
	if db.Passwords["wal-test-client"].DownBytes != 0 || db.Passwords["wal-test-client"].UpBytes != 0 {
		t.Fatal("crash simulation unexpectedly persisted the in-memory apply")
	}
	if err := recoverTrafficCheckpointWAL(); err != nil { t.Fatal(err) }
	entry := db.Passwords["wal-test-client"]
	if entry.DownBytes != 41 || entry.UpBytes != 59 || db.TrafficWALSequence != 1 {
		t.Fatalf("replayed entry=%+v sequence=%d", entry, db.TrafficWALSequence)
	}
	if trafficWALState != nil || trafficWALPersistedSequence != 1 {
		t.Fatalf("recovery state=%+v persisted=%d, want cleared and 1", trafficWALState, trafficWALPersistedSequence)
	}
	if _, err := os.Stat(trafficCheckpointWALPath()); !os.IsNotExist(err) {
		t.Fatalf("replayed WAL should be removed, stat error=%v", err)
	}
	loaded, err := loadDatabaseFile(path)
	if err != nil { t.Fatal(err) }
	if loaded.Passwords["wal-test-client"].DownBytes != 41 || loaded.Passwords["wal-test-client"].UpBytes != 59 {
		t.Fatalf("replayed counters were not persisted: %+v", loaded.Passwords["wal-test-client"])
	}
	if err := recoverTrafficCheckpointWAL(); err != nil { t.Fatalf("second recovery: %v", err) }
	if db.Passwords["wal-test-client"].DownBytes != 41 || db.Passwords["wal-test-client"].UpBytes != 59 {
		t.Fatalf("second recovery duplicated traffic: %+v", db.Passwords["wal-test-client"])
	}
}

func TestCheckpointTrafficWALRetainsSnapshotWhenDatabaseSaveFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "database-is-a-directory")
	if err := os.Mkdir(path, 0700); err != nil { t.Fatal(err) }
	item := withTrafficWALTestFixture(t, path, 0, nil, false)
	item.pendingDown.Store(10)
	item.pendingUp.Store(20)

	if err := checkpointTrafficWAL(); err == nil { t.Fatal("database save unexpectedly succeeded") }
	wal, err := readTrafficCheckpointWAL(trafficCheckpointWALPath())
	if err != nil { t.Fatal(err) }
	if wal == nil || wal.Sequence != 1 || len(wal.Records) != 1 || wal.Records[0].DownBytes != 10 || wal.Records[0].UpBytes != 20 {
		t.Fatalf("durable pending WAL = %+v", wal)
	}
	if trafficWALPersistedSequence != 0 || db.TrafficWALSequence != 1 {
		t.Fatalf("database/WAL sequences persisted=%d memory=%d, want 0/1", trafficWALPersistedSequence, db.TrafficWALSequence)
	}
	if item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 { t.Fatal("durable WAL deltas should not be re-queued") }
	if !trafficWALUnavailable.Load() { t.Fatal("data plane was not backpressured after database checkpoint failure") }

	// Counters already in flight when the gate closed are retained and folded
	// into the same durable WAL sequence on the next successful checkpoint.
	item.pendingDown.Add(5)
	item.pendingUp.Add(7)
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	if err := checkpointTrafficWAL(); err != nil { t.Fatalf("retry after storage recovery: %v", err) }
	if trafficWALState != nil || trafficWALPersistedSequence != 1 {
		t.Fatalf("WAL state after retry=%+v persisted=%d", trafficWALState, trafficWALPersistedSequence)
	}
	if trafficWALUnavailable.Load() { t.Fatal("data plane remained backpressured after durable checkpoint recovery") }
	loaded, err := loadDatabaseFile(path)
	if err != nil { t.Fatal(err) }
	if loaded.Passwords["wal-test-client"].DownBytes != 15 || loaded.Passwords["wal-test-client"].UpBytes != 27 {
		t.Fatalf("retry persisted counters after continued traffic=%+v", loaded.Passwords["wal-test-client"])
	}
}

func TestCheckpointTrafficWALKeepsPendingDeltasWhenWALWriteFails(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("block"), 0600); err != nil { t.Fatal(err) }
	item := withTrafficWALTestFixture(t, filepath.Join(blocker, "child", "passwords.json"), 0, nil, false)
	item.pendingDown.Store(7)
	item.pendingUp.Store(9)

	if err := checkpointTrafficWAL(); err == nil { t.Fatal("WAL write unexpectedly succeeded below a regular file") }
	if item.pendingDown.Load() != 7 || item.pendingUp.Load() != 9 {
		t.Fatalf("failed WAL write lost pending counters: %d/%d", item.pendingDown.Load(), item.pendingUp.Load())
	}
	if db.Passwords["wal-test-client"].DownBytes != 0 || db.Passwords["wal-test-client"].UpBytes != 0 {
		t.Fatal("counters were applied before the WAL became durable")
	}
	if trafficWALState != nil || db.TrafficWALSequence != 0 {
		t.Fatalf("failed WAL write advanced state: state=%+v sequence=%d", trafficWALState, db.TrafficWALSequence)
	}
	if !trafficWALUnavailable.Load() { t.Fatal("failed WAL write must enable traffic backpressure") }
	if _, _, _, ok := acquireAccessWorkerSession(item.identity, nil); ok {
		t.Fatal("new worker was accepted while WAL storage was unavailable")
	}
	if err := os.Remove(blocker); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(filepath.Dir(dbFile), 0700); err != nil { t.Fatal(err) }
	if err := checkpointTrafficWAL(); err != nil { t.Fatalf("checkpoint retry after storage recovery: %v", err) }
	if trafficWALUnavailable.Load() { t.Fatal("successful WAL persistence did not clear traffic backpressure") }
}

func TestCheckpointTrafficWALAppliesLateGenerationToHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	item := withTrafficWALTestFixture(t, path, 0, []TrafficGenerationSnapshot{{
		Generation: 0, DownBytes: 10, UpBytes: 20, ObservedAt: 100,
	}}, false)
	db.Passwords["wal-test-client"].TrafficGeneration = 1
	item.pendingDown.Store(5)
	item.pendingUp.Store(7)

	if err := checkpointTrafficWAL(); err != nil { t.Fatal(err) }
	entry := db.Passwords["wal-test-client"]
	if entry.DownBytes != 0 || entry.UpBytes != 0 { t.Fatalf("new generation counters changed: %d/%d", entry.DownBytes, entry.UpBytes) }
	if len(entry.TrafficHistory) != 1 || entry.TrafficHistory[0].Generation != 0 ||
		entry.TrafficHistory[0].DownBytes != 15 || entry.TrafficHistory[0].UpBytes != 27 {
		t.Fatalf("late delta was not applied to old generation: %+v", entry.TrafficHistory)
	}
}

func TestCheckpointTrafficWALAppliesLateGenerationToDeletedTombstone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	item := withTrafficWALTestFixture(t, path, 0, []TrafficGenerationSnapshot{{
		Generation: 0, DownBytes: 10, UpBytes: 20, ObservedAt: 100,
	}}, true)
	item.pendingDown.Store(5)
	item.pendingUp.Store(7)

	if err := checkpointTrafficWAL(); err != nil { t.Fatal(err) }
	tombstone := db.DeletedTraffic["deleted-fixture"]
	if len(tombstone.TrafficHistory) != 1 || tombstone.TrafficHistory[0].DownBytes != 15 || tombstone.TrafficHistory[0].UpBytes != 27 {
		t.Fatalf("late delta was not applied to deleted tombstone: %+v", tombstone)
	}
}

func TestTrafficGenerationAckWaitsForRuntimeAndUnpersistedWAL(t *testing.T) {
	item := withTrafficWALTestFixture(t, filepath.Join(t.TempDir(), "passwords.json"), 0, nil, false)
	accessRuntimes.mu.Lock()
	item.activeWorkers = 1
	accessRuntimes.mu.Unlock()
	if !trafficGenerationHasUndrainedRuntime(trafficWALTestSessionID, 0) { t.Fatal("active runtime should defer acknowledgement") }

	accessRuntimes.mu.Lock()
	item.activeWorkers = 0
	accessRuntimes.mu.Unlock()
	trafficWALState = &trafficCheckpointWAL{Sequence: 1, Records: []trafficCheckpointWALRecord{{
		SessionID: trafficWALTestSessionID, Generation: 0, Day: trafficDayKey(time.Now()), DownBytes: 1,
	}}}
	trafficWALPersistedSequence = 0
	if !trafficGenerationHasUndrainedRuntime(trafficWALTestSessionID, 0) { t.Fatal("unpersisted WAL should defer acknowledgement") }
	trafficWALPersistedSequence = 1
	if trafficGenerationHasUndrainedRuntime(trafficWALTestSessionID, 0) { t.Fatal("persisted WAL with no active runtime should allow acknowledgement") }
}

func TestReadTrafficCheckpointWALRejectsCorruptChecksum(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic-wal.json")
	wal := &trafficCheckpointWAL{
		Version: trafficCheckpointWALVersion, Sequence: 1,
		Records: []trafficCheckpointWALRecord{{
			SessionID: trafficWALTestSessionID, Generation: 0, Day: trafficDayKey(time.Now()), DownBytes: 1,
		}},
	}
	if err := writeTrafficCheckpointWAL(path, wal); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	var stored trafficCheckpointWAL
	if err := json.Unmarshal(data, &stored); err != nil { t.Fatal(err) }
	stored.Records[0].DownBytes++
	data, err = json.Marshal(stored)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	if _, err := readTrafficCheckpointWAL(path); err == nil { t.Fatal("corrupt WAL checksum was accepted") }
}

func TestRecoverTrafficCheckpointWALFailsClosedForUnknownSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	withTrafficWALTestFixture(t, path, 0, nil, false)
	wal := &trafficCheckpointWAL{
		Version: trafficCheckpointWALVersion,
		Sequence: 1,
		Records: []trafficCheckpointWALRecord{{
			SessionID: "ZyXwVu9876543210_-AbCd", Generation: 0, Day: trafficDayKey(time.Now()),
			DownBytes: 3, UpBytes: 4,
		}},
	}
	if err := writeTrafficCheckpointWAL(trafficCheckpointWALPath(), wal); err != nil { t.Fatal(err) }
	if err := recoverTrafficCheckpointWAL(); err == nil { t.Fatal("unknown WAL session was accepted") }
	entry := db.Passwords["wal-test-client"]
	if entry.DownBytes != 0 || entry.UpBytes != 0 || db.TrafficWALSequence != 0 {
		t.Fatalf("unknown session changed database: entry=%+v sequence=%d", entry, db.TrafficWALSequence)
	}
	if _, err := os.Stat(trafficCheckpointWALPath()); err != nil {
		t.Fatalf("unreplayed WAL must be retained for safe recovery: %v", err)
	}
}

func TestRecoverTrafficCheckpointWALRemovesAlreadyPersistedSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	withTrafficWALTestFixture(t, path, 0, nil, false)
	db.Passwords["wal-test-client"].DownBytes = 41
	db.Passwords["wal-test-client"].UpBytes = 59
	db.TrafficWALSequence = 1
	wal := &trafficCheckpointWAL{
		Version: trafficCheckpointWALVersion,
		Sequence: 1,
		Records: []trafficCheckpointWALRecord{{
			SessionID: trafficWALTestSessionID, Generation: 0, Day: trafficDayKey(time.Now()),
			DownBytes: 41, UpBytes: 59,
		}},
	}
	if err := writeTrafficCheckpointWAL(trafficCheckpointWALPath(), wal); err != nil { t.Fatal(err) }
	if err := recoverTrafficCheckpointWAL(); err != nil { t.Fatal(err) }
	if db.Passwords["wal-test-client"].DownBytes != 41 || db.Passwords["wal-test-client"].UpBytes != 59 {
		t.Fatalf("already persisted WAL was replayed twice: %+v", db.Passwords["wal-test-client"])
	}
	if _, err := os.Stat(trafficCheckpointWALPath()); !os.IsNotExist(err) {
		t.Fatalf("already persisted WAL was not removed, stat error=%v", err)
	}
}

func TestAccessRuntimeRegistrySeparatesTrafficGenerations(t *testing.T) {
	registry := newAccessRuntimeRegistry()
	oldIdentity := accessIdentity{
		id: "pass:fixture", password: "same-password",
		trafficSessionID: trafficWALTestSessionID, trafficGeneration: 0,
	}
	newIdentity := oldIdentity
	newIdentity.trafficGeneration = 1

	registry.mu.Lock()
	oldRuntime := registry.getOrCreateLocked(oldIdentity)
	newRuntime := registry.getOrCreateLocked(newIdentity)
	registry.mu.Unlock()

	if oldRuntime == newRuntime { t.Fatal("traffic generations shared a runtime accumulator") }
	if len(registry.items) != 2 { t.Fatalf("runtime count=%d, want 2", len(registry.items)) }
}

func TestAdminTrafficGenerationAckRejectsStaleCumulativeCounters(t *testing.T) {
	withTrafficWALTestFixture(t, filepath.Join(t.TempDir(), "passwords.json"), 0, nil, false)
	configDir := t.TempDir()
	sessionID := "QwErTy0123456789_-AbCd"
	loaded := &Database{
		MainPassword: "wal-test-main",
		Passwords: map[string]*PasswordEntry{
			"wal-test-client": &PasswordEntry{
				TrafficSessionID: sessionID,
				TrafficGeneration: 1,
				TrafficHistory: []TrafficGenerationSnapshot{{
					Generation: 0, DownBytes: 100, UpBytes: 200, ObservedAt: time.Now().Unix(),
				}},
			},
		},
		DeletedTraffic: make(map[string]DeletedTrafficCredential),
	}
	staleArgs := []string{
		"--password=wal-test-client", "--session-id=" + sessionID, "--generation=0",
		"--uploaded-bytes=199", "--downloaded-bytes=100",
	}
	if _, err := adminAcknowledgeTrafficGeneration(configDir, loaded, staleArgs); err == nil {
		t.Fatal("stale central acknowledgement removed a newer traffic generation")
	}
	if len(loaded.Passwords["wal-test-client"].TrafficHistory) != 1 {
		t.Fatal("stale acknowledgement removed retained generation history")
	}

	exactArgs := []string{
		"--password=wal-test-client", "--session-id=" + sessionID, "--generation=0",
		"--uploaded-bytes=200", "--downloaded-bytes=100",
	}
	if _, err := adminAcknowledgeTrafficGeneration(configDir, loaded, exactArgs); err != nil {
		t.Fatalf("exact cumulative acknowledgement failed: %v", err)
	}
	if len(loaded.Passwords["wal-test-client"].TrafficHistory) != 0 {
		t.Fatal("exact acknowledgement did not remove finalized generation")
	}
}

func TestPruneIdleTrafficRuntimesPreservesOnlyRetainedGenerationStatus(t *testing.T) {
	withTrafficWALTestFixture(t, filepath.Join(t.TempDir(), "passwords.json"), 0, nil, false)
	sessionID := trafficWALTestSessionID
	password := "wal-test-client"
	db.Passwords[password].TrafficGeneration = 2
	db.Passwords[password].TrafficHistory = []TrafficGenerationSnapshot{{
		Generation: 1, DownBytes: 10, UpBytes: 20, ObservedAt: time.Now().Unix(),
	}}

	makeRuntime := func(generation uint64) *accessRuntime {
		return &accessRuntime{
			identity: accessIdentity{
				id: "pass:" + wrapKeyID(password), password: password,
				trafficSessionID: sessionID, trafficGeneration: generation,
			},
			disconnectedAt: time.Now(),
		}
	}
	current := makeRuntime(2)
	history := makeRuntime(1)
	acknowledged := makeRuntime(0)
	accessRuntimes.mu.Lock()
	accessRuntimes.items[current.identity.runtimeKey()] = current
	accessRuntimes.items[history.identity.runtimeKey()] = history
	accessRuntimes.items[acknowledged.identity.runtimeKey()] = acknowledged
	accessRuntimes.mu.Unlock()

	dbMutex.Lock()
	pruneIdleTrafficRuntimes()
	dbMutex.Unlock()

	accessRuntimes.mu.Lock()
	defer accessRuntimes.mu.Unlock()
	if accessRuntimes.items[current.identity.runtimeKey()] != current {
		t.Fatal("current generation presence timestamp was pruned")
	}
	if accessRuntimes.items[history.identity.runtimeKey()] != history {
		t.Fatal("retained history generation presence timestamp was pruned")
	}
	if _, ok := accessRuntimes.items[acknowledged.identity.runtimeKey()]; ok {
		t.Fatal("runtime metadata remained after its generation was acknowledged")
	}
}

func TestReadTrafficCheckpointWALRejectsPartialFilesAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	partial := filepath.Join(dir, "partial.json")
	if err := os.WriteFile(partial, []byte("{"), 0600); err != nil { t.Fatal(err) }
	if _, err := readTrafficCheckpointWAL(partial); err == nil {
		t.Fatal("partial WAL JSON was accepted")
	}

	target := filepath.Join(dir, "target.json")
	wal := &trafficCheckpointWAL{
		Version: trafficCheckpointWALVersion, Sequence: 1,
		Records: []trafficCheckpointWALRecord{{
			SessionID: trafficWALTestSessionID, Generation: 0,
			Day: trafficDayKey(time.Now()), DownBytes: 1, UpBytes: 2,
		}},
	}
	if err := writeTrafficCheckpointWAL(target, wal); err != nil { t.Fatal(err) }
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil { t.Skipf("symlink unavailable: %v", err) }
	if _, err := readTrafficCheckpointWAL(link); err == nil {
		t.Fatal("symlink WAL was accepted")
	}
	if _, err := readTrafficCheckpointWAL(dir); err == nil {
		t.Fatal("directory was accepted as a WAL file")
	}
}

func TestTrafficCheckpointWALCleanupFailureSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	item := withTrafficWALTestFixture(t, path, 0, nil, false)
	item.pendingDown.Store(3)
	item.pendingUp.Store(4)

	originalRemove := removeTrafficCheckpointWALFile
	removeTrafficCheckpointWALFile = func(string) error { return errors.New("injected WAL cleanup failure") }
	defer func() { removeTrafficCheckpointWALFile = originalRemove }()

	if err := checkpointTrafficWAL(); err != nil { t.Fatalf("checkpoint with cleanup failure: %v", err) }
	if !trafficWALUnavailable.Load() { t.Fatal("cleanup failure did not enable traffic backpressure") }
	if trafficWALState == nil || trafficWALPersistedSequence != 1 {
		t.Fatalf("durable checkpoint state=%+v persisted=%d", trafficWALState, trafficWALPersistedSequence)
	}
	persisted, err := loadDatabaseFile(path)
	if err != nil { t.Fatal(err) }
	if persisted.Passwords["wal-test-client"].DownBytes != 3 || persisted.Passwords["wal-test-client"].UpBytes != 4 {
		t.Fatalf("database checkpoint counters=%+v", persisted.Passwords["wal-test-client"])
	}

	// Simulate restart with the database checkpoint already durable but the
	// stale WAL file still present because cleanup failed.
	db = persisted
	trafficWALState = nil
	trafficWALPersistedSequence = 0
	if err := recoverTrafficCheckpointWAL(); err != nil { t.Fatalf("recovery with cleanup still unavailable: %v", err) }
	if !trafficWALUnavailable.Load() { t.Fatal("restart did not preserve backpressure while stale WAL remained") }
	if db.Passwords["wal-test-client"].DownBytes != 3 || db.Passwords["wal-test-client"].UpBytes != 4 {
		t.Fatalf("stale WAL was replayed twice: %+v", db.Passwords["wal-test-client"])
	}

	removeTrafficCheckpointWALFile = originalRemove
	if err := recoverTrafficCheckpointWAL(); err != nil { t.Fatalf("cleanup retry after restart: %v", err) }
	if trafficWALUnavailable.Load() || trafficWALState != nil {
		t.Fatalf("WAL cleanup retry state unavailable=%v state=%+v", trafficWALUnavailable.Load(), trafficWALState)
	}
	if _, err := os.Stat(trafficCheckpointWALPath()); !os.IsNotExist(err) {
		t.Fatalf("stale WAL was not removed after recovery: %v", err)
	}
	if db.Passwords["wal-test-client"].DownBytes != 3 || db.Passwords["wal-test-client"].UpBytes != 4 {
		t.Fatalf("cleanup retry changed persisted counters: %+v", db.Passwords["wal-test-client"])
	}
}


func TestRecoverTrafficCheckpointWALBackpressuresWhenPostReplayCleanupFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	withTrafficWALTestFixture(t, path, 0, nil, false)
	if err := saveTrafficCheckpoint(); err != nil {
		t.Fatalf("persist initial database checkpoint: %v", err)
	}
	wal := &trafficCheckpointWAL{
		Version: trafficCheckpointWALVersion,
		Sequence: 1,
		Records: []trafficCheckpointWALRecord{{
			SessionID: trafficWALTestSessionID,
			Generation: 0,
			Day: trafficDayKey(time.Now()),
			DownBytes: 3,
			UpBytes: 4,
		}},
	}
	if err := writeTrafficCheckpointWAL(trafficCheckpointWALPath(), wal); err != nil {
		t.Fatal(err)
	}

	originalRemove := removeTrafficCheckpointWALFile
	removeTrafficCheckpointWALFile = func(string) error { return errors.New("injected post-replay cleanup failure") }
	defer func() { removeTrafficCheckpointWALFile = originalRemove }()

	if err := recoverTrafficCheckpointWAL(); err != nil {
		t.Fatalf("recover durable WAL: %v", err)
	}
	if !trafficWALUnavailable.Load() {
		t.Fatal("post-replay WAL cleanup failure did not enable traffic backpressure")
	}
	if db.Passwords["wal-test-client"].DownBytes != 3 || db.Passwords["wal-test-client"].UpBytes != 4 {
		t.Fatalf("replayed counters=%+v", db.Passwords["wal-test-client"])
	}

	removeTrafficCheckpointWALFile = originalRemove
	if err := recoverTrafficCheckpointWAL(); err != nil {
		t.Fatalf("retry WAL cleanup: %v", err)
	}
	if trafficWALUnavailable.Load() || trafficWALState != nil {
		t.Fatalf("cleanup retry state unavailable=%v state=%+v", trafficWALUnavailable.Load(), trafficWALState)
	}
	if db.Passwords["wal-test-client"].DownBytes != 3 || db.Passwords["wal-test-client"].UpBytes != 4 {
		t.Fatalf("cleanup retry duplicated traffic: %+v", db.Passwords["wal-test-client"])
	}
}

func TestCheckpointTrafficWALPreservesConcurrentIncrementsAfterDurableWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	item := withTrafficWALTestFixture(t, path, 0, nil, false)
	item.pendingDown.Store(10)
	item.pendingUp.Store(20)

	originalHook := trafficWALAfterDurableHook
	trafficWALAfterDurableHook = func() {
		item.pendingDown.Add(5)
		item.pendingUp.Add(7)
	}
	defer func() { trafficWALAfterDurableHook = originalHook }()

	if err := checkpointTrafficWAL(); err != nil { t.Fatal(err) }
	if item.pendingDown.Load() != 5 || item.pendingUp.Load() != 7 {
		t.Fatalf("concurrent increments were lost: down=%d up=%d", item.pendingDown.Load(), item.pendingUp.Load())
	}
	if db.Passwords["wal-test-client"].DownBytes != 10 || db.Passwords["wal-test-client"].UpBytes != 20 {
		t.Fatalf("first durable batch counters=%+v", db.Passwords["wal-test-client"])
	}
	if db.TrafficWALSequence != 1 { t.Fatalf("first durable sequence=%d", db.TrafficWALSequence) }

	trafficWALAfterDurableHook = nil
	if err := checkpointTrafficWAL(); err != nil { t.Fatal(err) }
	if item.pendingDown.Load() != 0 || item.pendingUp.Load() != 0 {
		t.Fatalf("second checkpoint left pending deltas: down=%d up=%d", item.pendingDown.Load(), item.pendingUp.Load())
	}
	if db.Passwords["wal-test-client"].DownBytes != 15 || db.Passwords["wal-test-client"].UpBytes != 27 {
		t.Fatalf("second durable batch counters=%+v", db.Passwords["wal-test-client"])
	}
	if db.TrafficWALSequence != 2 { t.Fatalf("second durable sequence=%d", db.TrafficWALSequence) }
}


func TestCheckpointTrafficWALBackpressuresWhenDatabaseSaveFailsWithoutPendingTraffic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "database-is-a-directory")
	if err := os.Mkdir(path, 0700); err != nil { t.Fatal(err) }
	withTrafficWALTestFixture(t, path, 0, nil, false)
	atomic.StoreInt32(&dbTrafficDirty, 1)

	if err := checkpointTrafficWAL(); err == nil {
		t.Fatal("database checkpoint unexpectedly succeeded")
	}
	if !trafficWALUnavailable.Load() {
		t.Fatal("data plane was not backpressured after database checkpoint failure")
	}

	if err := os.Remove(path); err != nil { t.Fatal(err) }
	if err := checkpointTrafficWAL(); err != nil {
		t.Fatalf("retry database checkpoint after storage recovery: %v", err)
	}
	if trafficWALUnavailable.Load() {
		t.Fatal("data plane remained backpressured after database checkpoint recovery")
	}
}
