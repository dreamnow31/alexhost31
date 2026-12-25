package main

import (
	"sync/atomic"
	"testing"
)

func TestAddTrafficLockedMaintainsResetProofBillingCounters(t *testing.T) {
	dbMutex.Lock()
	previousDB := db
	previousDirty := atomic.LoadInt32(&dbTrafficDirty)
	db = &Database{Passwords: map[string]*PasswordEntry{
		"billing-counter-test": {},
	}}
	atomic.StoreInt32(&dbTrafficDirty, 0)
	defer func() {
		db = previousDB
		atomic.StoreInt32(&dbTrafficDirty, previousDirty)
		dbMutex.Unlock()
	}()

	if !addTrafficLocked("billing-counter-test", false, 1200, 3400) {
		t.Fatal("valid client traffic was rejected")
	}
	entry := db.Passwords["billing-counter-test"]
	if entry.DownBytes != 1200 || entry.UpBytes != 3400 {
		t.Fatalf("display traffic counters=%d/%d, want 1200/3400", entry.DownBytes, entry.UpBytes)
	}
	if entry.BillingDownBytes != 1200 || entry.BillingUpBytes != 3400 {
		t.Fatalf("billing counters=%d/%d, want 1200/3400", entry.BillingDownBytes, entry.BillingUpBytes)
	}
	if addTrafficLocked("billing-counter-test", false, -1, 0) {
		t.Fatal("negative traffic sample was accepted")
	}
	if entry.BillingDownBytes != 1200 || entry.BillingUpBytes != 3400 {
		t.Fatal("invalid traffic sample changed billing counters")
	}

	entry.BillingDownBytes = maxClientCounterBytes - 1
	if !addTrafficLocked("billing-counter-test", false, 2, 0) {
		t.Fatal("valid traffic near counter ceiling was rejected")
	}
	if entry.BillingDownBytes != maxClientCounterBytes {
		t.Fatalf("billing counter did not saturate safely: %d", entry.BillingDownBytes)
	}
}
