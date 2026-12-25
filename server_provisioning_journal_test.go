package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testProvisioningJournal(t *testing.T, persist func(*Database) error) (*Database, *provisioningJournal) {
	t.Helper()
	database := &Database{
		MainPassword: "test-owner-password",
		Passwords: make(map[string]*PasswordEntry),
		Devices: make(map[string]*ClientDevice),
	}
	journal, err := newProvisioningJournal(database, persist)
	if err != nil {
		t.Fatal(err)
	}
	return database, journal
}

func validProvisioningRequest() ProvisioningOperationRequest {
	return ProvisioningOperationRequest{
		OperationID: "operation-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		RequestDigest: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		ReservedIP: "10.66.66.42",
		DevicePublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}
}

func TestProvisioningJournalPrepareIsDurableAndIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwords.json")
	database, journal := testProvisioningJournal(t, func(value *Database) error {
		return persistDatabaseFile(path, value)
	})
	now := time.Unix(1_800_000_000, 0)

	first, err := journal.prepare(validProvisioningRequest(), now)
	if err != nil {
		t.Fatalf("prepare() error = %v", err)
	}
	if first.State != ProvisioningOperationPrepared {
		t.Fatalf("state = %q, want prepared", first.State)
	}
	second, err := journal.prepare(validProvisioningRequest(), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("idempotent prepare() error = %v", err)
	}
	if second != first {
		t.Fatalf("idempotent prepare changed operation: got %+v, want %+v", second, first)
	}

	loaded, err := loadDatabaseFile(path)
	if err != nil {
		t.Fatalf("load persisted database: %v", err)
	}
	if got := loaded.ProvisioningOperations[first.OperationID]; got != first {
		t.Fatalf("persisted operation = %+v, want %+v", got, first)
	}
	if database.ProvisioningOperations == nil {
		t.Fatal("operation was not added to live database")
	}
}

func TestProvisioningJournalIdempotencyDigestIsCaseInsensitive(t *testing.T) {
	_, journal := testProvisioningJournal(t, func(*Database) error { return nil })
	now := time.Unix(1_800_000_000, 0)
	request := validProvisioningRequest()
	first, err := journal.prepare(request, now)
	if err != nil {
		t.Fatalf("prepare() error = %v", err)
	}

	retry := request
	retry.RequestDigest = strings.ToUpper(retry.RequestDigest)
	second, err := journal.prepare(retry, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("same digest with uppercase hex was not idempotent: %v", err)
	}
	if second != first {
		t.Fatalf("case-insensitive retry changed operation: got %+v, want %+v", second, first)
	}
}

func TestProvisioningJournalRejectsOperationIDReuse(t *testing.T) {
	_, journal := testProvisioningJournal(t, func(*Database) error { return nil })
	now := time.Unix(1_800_000_000, 0)
	if _, err := journal.prepare(validProvisioningRequest(), now); err != nil {
		t.Fatal(err)
	}
	conflicting := validProvisioningRequest()
	conflicting.DeviceID = "another-device"
	if _, err := journal.prepare(conflicting, now); err == nil {
		t.Fatal("conflicting operation ID was accepted")
	}
}

func TestProvisioningJournalEnforcesRecoverableTransitions(t *testing.T) {
	_, journal := testProvisioningJournal(t, func(*Database) error { return nil })
	now := time.Unix(1_800_000_000, 0)
	request := validProvisioningRequest()
	if _, err := journal.prepare(request, now); err != nil {
		t.Fatal(err)
	}
	for _, state := range []ProvisioningOperationState{
		ProvisioningOperationCommitting,
		ProvisioningOperationCompensationRequired,
		ProvisioningOperationAborted,
	} {
		if _, err := journal.transition(request.OperationID, state, now.Add(time.Minute)); err != nil {
			t.Fatalf("transition to %q: %v", state, err)
		}
	}
	if _, err := journal.transition(request.OperationID, ProvisioningOperationCommitted, now.Add(2*time.Minute)); err == nil {
		t.Fatal("aborted operation was allowed to become committed")
	}
	operation, ok := journal.status(request.OperationID)
	if !ok || operation.State != ProvisioningOperationAborted {
		t.Fatalf("terminal operation status = %+v, found=%v", operation, ok)
	}
}

func TestProvisioningJournalPersistenceFailureRollsBackMutations(t *testing.T) {
	persistErr := errors.New("disk unavailable")
	fail := false
	database, journal := testProvisioningJournal(t, func(*Database) error {
		if fail {
			return persistErr
		}
		return nil
	})
	now := time.Unix(1_800_000_000, 0)
	request := validProvisioningRequest()

	fail = true
	if _, err := journal.prepare(request, now); !errors.Is(err, persistErr) {
		t.Fatalf("prepare error = %v, want %v", err, persistErr)
	}
	if len(database.ProvisioningOperations) != 0 {
		t.Fatalf("failed prepare left journal entries: %+v", database.ProvisioningOperations)
	}

	fail = false
	if _, err := journal.prepare(request, now); err != nil {
		t.Fatal(err)
	}
	prepared := database.ProvisioningOperations[request.OperationID]
	database.MainPassword = "unrelated-field-must-survive-rollback"
	database.Devices["unrelated-device"] = &ClientDevice{DeviceID: "unrelated-device", IP: "10.66.66.99"}
	fail = true
	if _, err := journal.transition(request.OperationID, ProvisioningOperationCommitting, now.Add(time.Minute)); !errors.Is(err, persistErr) {
		t.Fatalf("transition error = %v, want %v", err, persistErr)
	}
	if got := database.ProvisioningOperations[request.OperationID]; got != prepared {
		t.Fatalf("failed transition changed journal entry: got %+v, want %+v", got, prepared)
	}
	if database.MainPassword != "unrelated-field-must-survive-rollback" {
		t.Fatal("failed transition rollback overwrote an unrelated database field")
	}
	if database.Devices["unrelated-device"] == nil {
		t.Fatal("failed transition rollback removed an unrelated device record")
	}
}

func TestProvisioningJournalRejectsInvalidRequest(t *testing.T) {
	_, journal := testProvisioningJournal(t, func(*Database) error { return nil })
	request := validProvisioningRequest()
	request.RequestDigest = "not-a-digest"
	if _, err := journal.prepare(request, time.Unix(1_800_000_000, 0)); err == nil {
		t.Fatal("invalid digest was accepted")
	}
	if _, err := journal.prepare(validProvisioningRequest(), time.Time{}); err == nil {
		t.Fatal("zero timestamp was accepted")
	}
}

func TestProvisioningOperationsSurviveDatabaseJSONRoundTrip(t *testing.T) {
	database := &Database{
		MainPassword: "test-owner-password",
		Passwords: make(map[string]*PasswordEntry),
		Devices: make(map[string]*ClientDevice),
		ProvisioningOperations: map[string]ProvisioningOperation{
			"operation-001": {
				OperationID: "operation-001",
				AccountID: "account-001",
				DeviceID: "device-001",
				RequestDigest: validProvisioningRequest().RequestDigest,
				ReservedIP: "10.66.66.42",
				DevicePublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				State: ProvisioningOperationPrepared,
				CreatedAt: 1_800_000_000,
				UpdatedAt: 1_800_000_000,
			},
		},
	}
	data, err := json.Marshal(database)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Database
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if got := decoded.ProvisioningOperations["operation-001"]; got.State != ProvisioningOperationPrepared ||
		got.ReservedIP != "10.66.66.42" || got.DevicePublicKey != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" {
		t.Fatalf("round-trip operation = %+v", got)
	}
}


func TestProvisioningJournalRejectsInvalidReservationMetadata(t *testing.T) {
	_, journal := testProvisioningJournal(t, func(*Database) error { return nil })
	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		name string
		ip string
		publicKey string
	}{
		{name: "address outside pool", ip: "10.66.66.251", publicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
		{name: "non-IPv4 address", ip: "2001:db8::1", publicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
		{name: "missing public key", ip: "10.66.66.42"},
		{name: "invalid public key", ip: "10.66.66.42", publicKey: "not-base64"},
	}
	for i, test := range tests {
		request := validProvisioningRequest()
		request.OperationID = fmt.Sprintf("operation-invalid-%03d", i)
		request.ReservedIP = test.ip
		request.DevicePublicKey = test.publicKey
		if _, err := journal.prepare(request, now); err == nil {
			t.Fatalf("%s reservation metadata was accepted", test.name)
		}
	}
}
