package main

import (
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
