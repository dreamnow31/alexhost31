package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRecoverTrafficSnapshotOutboxAppliesExactlyOnce(t *testing.T) {
	oldDB, oldDBFile, oldOutbox := db, dbFile, trafficOutbox
	defer func() { db, dbFile, trafficOutbox = oldDB, oldDBFile, oldOutbox }()

	dir := t.TempDir()
	dbFile = filepath.Join(dir, "passwords.json")
	db = &Database{
		MainPassword: "main-secret",
		Passwords: map[string]*PasswordEntry{
			"client-a": {TrafficSessionID: "credential-session-a", TrafficGeneration: 2},
		},
		Devices: make(map[string]*ClientDevice),
	}
	var err error
	trafficOutbox, err = openTrafficSnapshotOutbox(dbFile + ".traffic-outbox.json")
	if err != nil { t.Fatal(err) }
	if _, err := trafficOutbox.enqueue("credential-session-a", 2, 1200, 3400, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := recoverTrafficSnapshotOutbox(); err != nil { t.Fatal(err) }
	entry := db.Passwords["client-a"]
	if entry.DownBytes != 1200 || entry.UpBytes != 3400 || entry.TrafficAppliedSequence != 1 {
		t.Fatalf("snapshot was not applied: %+v", entry)
	}
	if err := recoverTrafficSnapshotOutbox(); err != nil { t.Fatal(err) }
	if entry.DownBytes != 1200 || entry.UpBytes != 3400 || entry.TrafficAppliedSequence != 1 {
		t.Fatalf("snapshot was applied more than once: %+v", entry)
	}
}

func TestRecoverTrafficSnapshotOutboxDoesNotResurrectPreviousGeneration(t *testing.T) {
	oldDB, oldDBFile, oldOutbox := db, dbFile, trafficOutbox
	defer func() { db, dbFile, trafficOutbox = oldDB, oldDBFile, oldOutbox }()

	dir := t.TempDir()
	dbFile = filepath.Join(dir, "passwords.json")
	db = &Database{
		MainPassword: "main-secret",
		Passwords: map[string]*PasswordEntry{
			"client-a": {TrafficSessionID: "credential-session-a", TrafficGeneration: 3},
		},
		Devices: make(map[string]*ClientDevice),
	}
	var err error
	trafficOutbox, err = openTrafficSnapshotOutbox(dbFile + ".traffic-outbox.json")
	if err != nil { t.Fatal(err) }
	if _, err := trafficOutbox.enqueue("credential-session-a", 2, 1200, 3400, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := recoverTrafficSnapshotOutbox(); err != nil { t.Fatal(err) }
	entry := db.Passwords["client-a"]
	if entry.DownBytes != 0 || entry.UpBytes != 0 || entry.TrafficAppliedSequence != 1 {
		t.Fatalf("old generation was restored after reset: %+v", entry)
	}
}

func TestRecoverTrafficSnapshotOutboxKeepsUnmatchedSessionQueued(t *testing.T) {
	oldDB, oldDBFile, oldOutbox := db, dbFile, trafficOutbox
	defer func() { db, dbFile, trafficOutbox = oldDB, oldDBFile, oldOutbox }()

	dir := t.TempDir()
	dbFile = filepath.Join(dir, "passwords.json")
	db = &Database{
		MainPassword: "main-secret",
		Passwords: map[string]*PasswordEntry{
			"client-b": {TrafficSessionID: "different-session", TrafficGeneration: 1},
		},
		Devices: make(map[string]*ClientDevice),
	}
	var err error
	trafficOutbox, err = openTrafficSnapshotOutbox(dbFile + ".traffic-outbox.json")
	if err != nil { t.Fatal(err) }
	snapshot, err := trafficOutbox.enqueue("deleted-session", 1, 50, 20, time.Now())
	if err != nil { t.Fatal(err) }
	if err := recoverTrafficSnapshotOutbox(); err != nil { t.Fatal(err) }
	if got := trafficOutbox.allSnapshots(); len(got) != 1 || got[0].ID != snapshot.ID {
		t.Fatalf("unmatched session snapshot was discarded: %+v", got)
	}
}
