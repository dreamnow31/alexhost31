package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func validPreparedRecoveryDatabase() *Database {
	privateKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	publicKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	return &Database{
		Passwords: make(map[string]*PasswordEntry),
		Devices: map[string]*ClientDevice{
			"device-001": {
				DeviceID: "device-001",
				IP: "10.66.66.42",
				PrivKey: privateKey,
				PubKey: publicKey,
			},
		},
		ProvisioningOperations: map[string]ProvisioningOperation{
			"operation-001": {
				OperationID: "operation-001",
				AccountID: "account-001",
				DeviceID: "device-001",
				RequestDigest: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				ReservedIP: "10.66.66.42",
				DevicePublicKey: publicKey,
				State: ProvisioningOperationPrepared,
				CreatedAt: 1_800_000_000,
				UpdatedAt: 1_800_000_000,
			},
		},
	}
}

func TestValidateProvisioningRecoveryStateAcceptsConsistentPreparedReservation(t *testing.T) {
	database := validPreparedRecoveryDatabase()
	if err := validateProvisioningRecoveryState(database); err != nil {
		t.Fatalf("valid prepared reservation rejected: %v", err)
	}
}

func TestValidateProvisioningRecoveryStateAcceptsEmptyAndAbortedJournal(t *testing.T) {
	if err := validateProvisioningRecoveryState(&Database{}); err != nil {
		t.Fatalf("empty database rejected: %v", err)
	}
	database := validPreparedRecoveryDatabase()
	delete(database.Devices, "device-001")
	operation := database.ProvisioningOperations["operation-001"]
	operation.State = ProvisioningOperationAborted
	database.ProvisioningOperations["operation-001"] = operation
	if err := validateProvisioningRecoveryState(database); err != nil {
		t.Fatalf("aborted operation without reservation rejected: %v", err)
	}
}

func TestValidateProvisioningRecoveryStateFailsClosedForInconsistentReservation(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*Database)
		want string
	}{
		{
			name: "missing device record",
			mutate: func(database *Database) { delete(database.Devices, "device-001") },
			want: "does not match",
		},
		{
			name: "wrong reserved IP",
			mutate: func(database *Database) { database.Devices["device-001"].IP = "10.66.66.43" },
			want: "does not match",
		},
		{
			name: "wrong public key",
			mutate: func(database *Database) { database.Devices["device-001"].PubKey = base64.StdEncoding.EncodeToString([]byte("different-key-material-123456")) },
			want: "does not match",
		},
		{
			name: "missing private key",
			mutate: func(database *Database) { database.Devices["device-001"].PrivKey = "" },
			want: "does not match",
		},
		{
			name: "malformed private key",
			mutate: func(database *Database) { database.Devices["device-001"].PrivKey = "not-base64" },
			want: "invalid private key",
		},
		{
			name: "access binding conflict",
			mutate: func(database *Database) { database.Passwords["existing-access"] = &PasswordEntry{DeviceID: "device-001"} },
			want: "access binding",
		},
		{
			name: "owner device conflict",
			mutate: func(database *Database) { database.AdminProfile.DeviceIDs = []string{"device-001"} },
			want: "owner device",
		},
		{
			name: "unsupported committing state",
			mutate: func(database *Database) {
				operation := database.ProvisioningOperations["operation-001"]
				operation.State = ProvisioningOperationCommitting
				database.ProvisioningOperations["operation-001"] = operation
			},
			want: "unsupported recovery state",
		},
		{
			name: "invalid timestamps",
			mutate: func(database *Database) {
				operation := database.ProvisioningOperations["operation-001"]
				operation.UpdatedAt = operation.CreatedAt - 1
				database.ProvisioningOperations["operation-001"] = operation
			},
			want: "invalid timestamps",
		},
		{
			name: "journal map key mismatch",
			mutate: func(database *Database) {
				operation := database.ProvisioningOperations["operation-001"]
				delete(database.ProvisioningOperations, "operation-001")
				database.ProvisioningOperations["other-operation"] = operation
			},
			want: "key does not match",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := validPreparedRecoveryDatabase()
			test.mutate(database)
			err := validateProvisioningRecoveryState(database)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("recovery validation error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestValidateProvisioningRecoveryStateRejectsDuplicatePreparedReservations(t *testing.T) {
	database := validPreparedRecoveryDatabase()
	second := database.ProvisioningOperations["operation-001"]
	second.OperationID = "operation-002"
	second.AccountID = "account-002"
	second.DeviceID = "device-002"
	database.ProvisioningOperations[second.OperationID] = second
	database.Devices[second.DeviceID] = &ClientDevice{
		DeviceID: second.DeviceID,
		IP: second.ReservedIP,
		PrivKey: base64.StdEncoding.EncodeToString(make([]byte, 32)),
		PubKey: second.DevicePublicKey,
	}
	if err := validateProvisioningRecoveryState(database); err == nil || !strings.Contains(err.Error(), "same address") {
		t.Fatalf("duplicate reservation error = %v", err)
	}
}

func TestValidateProvisioningRecoveryStateRejectsNilDatabase(t *testing.T) {
	if err := validateProvisioningRecoveryState(nil); err == nil {
		t.Fatal("nil database was accepted")
	}
}
