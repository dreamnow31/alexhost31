package main

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestAddTrafficLockedPreservesFinalUsageAfterExpiryOrDeactivation(t *testing.T) {
	previousDB := db
	previousDirty := atomic.LoadInt32(&dbTrafficDirty)
	t.Cleanup(func() {
		db = previousDB
		atomic.StoreInt32(&dbTrafficDirty, previousDirty)
	})

	db = &Database{Passwords: map[string]*PasswordEntry{
		"expired-client": {
			ExpiresAt: time.Now().Add(-time.Hour).Unix(),
		},
		"deactivated-client": {
			ExpiresAt:     time.Now().Add(time.Hour).Unix(),
			IsDeactivated: true,
		},
	}}
	atomic.StoreInt32(&dbTrafficDirty, 0)

	for _, password := range []string{"expired-client", "deactivated-client"} {
		if !addTrafficLocked(password, false, 1200, 3400) {
			t.Fatalf("final traffic for %q was rejected", password)
		}
		entry := db.Passwords[password]
		if entry.DownBytes != 1200 || entry.UpBytes != 3400 {
			t.Fatalf("final traffic for %q was not retained: down=%d up=%d", password, entry.DownBytes, entry.UpBytes)
		}
		if len(entry.Traffic) != 1 || entry.Traffic[0].Date != trafficDayKey(time.Now()) ||
			entry.Traffic[0].DownBytes != 1200 || entry.Traffic[0].UpBytes != 3400 {
			t.Fatalf("daily traffic bucket for %q was not retained: %#v", password, entry.Traffic)
		}
	}

	if addTrafficLocked("missing-client", false, 1, 1) {
		t.Fatal("traffic for a missing credential must not be attributed")
	}
	if atomic.LoadInt32(&dbTrafficDirty) != 1 {
		t.Fatal("retained traffic must mark the durable traffic checkpoint dirty")
	}
}

func TestEnsureTrafficSessionIDsBackfillsOnceAndPreservesExistingIDs(t *testing.T) {
	const existing = "existing-session-identity"
	db := &Database{Passwords: map[string]*PasswordEntry{
		"legacy-a": {},
		"legacy-b": {},
		"existing": {TrafficSessionID: existing},
		"nil-entry": nil,
	}}

	created, err := ensureTrafficSessionIDs(db)
	if err != nil {
		t.Fatalf("ensureTrafficSessionIDs() error = %v", err)
	}
	if created != 2 {
		t.Fatalf("created = %d, want 2", created)
	}
	a := db.Passwords["legacy-a"].TrafficSessionID
	b := db.Passwords["legacy-b"].TrafficSessionID
	if a == "" || b == "" || a == b {
		t.Fatalf("legacy credentials need distinct non-empty IDs: %q, %q", a, b)
	}
	if db.Passwords["existing"].TrafficSessionID != existing {
		t.Fatal("existing session identity was changed")
	}

	created, err = ensureTrafficSessionIDs(db)
	if err != nil {
		t.Fatalf("second ensureTrafficSessionIDs() error = %v", err)
	}
	if created != 0 {
		t.Fatalf("second backfill created %d IDs, want 0", created)
	}
	if db.Passwords["legacy-a"].TrafficSessionID != a || db.Passwords["legacy-b"].TrafficSessionID != b {
		t.Fatal("session identities changed across repeated initialization")
	}
	if _, err := ensureTrafficSessionIDs(nil); err == nil {
		t.Fatal("nil database must be rejected")
	}
}


func TestFlushAccessTrafficRetainsDeltaWhenCredentialIsMissing(t *testing.T) {
	previousDB, previousFile := db, dbFile
	previousRuntimes := accessRuntimes
	previousDirty := atomic.LoadInt32(&dbTrafficDirty)
	t.Cleanup(func() {
		db, dbFile = previousDB, previousFile
		accessRuntimes = previousRuntimes
		atomic.StoreInt32(&dbTrafficDirty, previousDirty)
	})

	dbFile = filepath.Join(t.TempDir(), "passwords.json")
	db = &Database{Passwords: make(map[string]*PasswordEntry)}
	accessRuntimes = newAccessRuntimeRegistry()
	atomic.StoreInt32(&dbTrafficDirty, 0)
	runtime := &accessRuntime{
		identity: accessIdentity{id: "pass:missing", password: "missing-client"},
	}
	runtime.pendingDown.Store(1200)
	runtime.pendingUp.Store(3400)
	accessRuntimes.items[runtime.identity.id] = runtime

	flushAccessTraffic()

	if got := runtime.pendingDown.Load(); got != 1200 {
		t.Fatalf("pending download bytes = %d, want 1200", got)
	}
	if got := runtime.pendingUp.Load(); got != 3400 {
		t.Fatalf("pending upload bytes = %d, want 3400", got)
	}
	if atomic.LoadInt32(&dbTrafficDirty) != 0 {
		t.Fatal("rejected traffic must not mark the database dirty")
	}
}
