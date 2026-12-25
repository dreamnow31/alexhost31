package main

import (
	"golang.org/x/crypto/curve25519"
	"encoding/base64"
	"strings"
	"testing"
)

func validPreparedRecoveryDatabase() *Database {
	privateKeyBytes := make([]byte, 32)
	for i := range privateKeyBytes {
		privateKeyBytes[i] = byte(i + 1)
	}
	publicKeyBytes, _ := curve25519.X25519(privateKeyBytes, curve25519.Basepoint)
	privateKey := base64.StdEncoding.EncodeToString(privateKeyBytes)
	publicKey := base64.StdEncoding.EncodeToString(publicKeyBytes)
	return &Database{
		Passwords: make(map[string]*PasswordEntry),
		Devices: map[string]*ClientDevice{
			"device-001": {DeviceID: "device-001", IP: "10.66.66.42", PrivKey: privateKey, PubKey: publicKey},
		},
		ProvisioningOperations: map[string]ProvisioningOperation{
			"operation-001": {
				OperationID: "operation-001", AccountID: "account-001", DeviceID: "device-001",
				RequestDigest: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				ReservedIP: "10.66.66.42", DevicePublicKey: publicKey,
				State: ProvisioningOperationPrepared, CreatedAt: 1_800_000_000, UpdatedAt: 1_800_000_000,
			},
		},
	}
}

func TestValidateProvisioningRecoveryStateAcceptsConsistentPreparedReservation(t *testing.T) {
	if err := validateProvisioningRecoveryState(validPreparedRecoveryDatabase()); err != nil {
		t.Fatalf("valid prepared reservation rejected: %v", err)
	}
}

func TestValidateProvisioningRecoveryStateAcceptsEmptyAndAbortedJournal(t *testing.T) {
	if err := validateProvisioningRecoveryState(&Database{}); err != nil { t.Fatalf("empty database rejected: %v", err) }
	database := validPreparedRecoveryDatabase()
	delete(database.Devices, "device-001")
	operation := database.ProvisioningOperations["operation-001"]
	operation.State = ProvisioningOperationAborted
	database.ProvisioningOperations["operation-001"] = operation
	if err := validateProvisioningRecoveryState(database); err != nil { t.Fatalf("aborted operation rejected: %v", err) }
}

func TestValidateProvisioningRecoveryStateFailsClosedForInconsistentReservation(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*Database)
		want string
	}{
		{"missing device", func(d *Database) { delete(d.Devices, "device-001") }, "does not match"},
		{"wrong IP", func(d *Database) { d.Devices["device-001"].IP = "10.66.66.43" }, "does not match"},
		{"wrong public key", func(d *Database) { d.Devices["device-001"].PubKey = base64.StdEncoding.EncodeToString([]byte("different-key-material-123456")) }, "does not match"},
		{"missing private key", func(d *Database) { d.Devices["device-001"].PrivKey = "" }, "does not match"},
		{"malformed private key", func(d *Database) { d.Devices["device-001"].PrivKey = "not-base64" }, "invalid private key"},
		{"mismatched key pair", func(d *Database) { d.Devices["device-001"].PrivKey = base64.StdEncoding.EncodeToString(make([]byte, 32)) }, "mismatched WireGuard key pair"},
		{"access binding", func(d *Database) { d.Passwords["existing-access"] = &PasswordEntry{DeviceID: "device-001"} }, "access binding"},
		{"owner binding", func(d *Database) { d.AdminProfile.DeviceIDs = []string{"device-001"} }, "owner device"},
		{"committing state", func(d *Database) { op := d.ProvisioningOperations["operation-001"]; op.State = ProvisioningOperationCommitting; d.ProvisioningOperations["operation-001"] = op }, "unsupported recovery state"},
		{"invalid timestamp", func(d *Database) { op := d.ProvisioningOperations["operation-001"]; op.UpdatedAt = op.CreatedAt - 1; d.ProvisioningOperations["operation-001"] = op }, "invalid timestamps"},
		{"map key mismatch", func(d *Database) { op := d.ProvisioningOperations["operation-001"]; delete(d.ProvisioningOperations, "operation-001"); d.ProvisioningOperations["other-operation"] = op }, "key does not match"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := validPreparedRecoveryDatabase()
			test.mutate(database)
			err := validateProvisioningRecoveryState(database)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validation error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestValidateProvisioningRecoveryStateRejectsPreparedReservationCollisionsWithExistingDevices(t *testing.T) {
	tests := []struct {
		name string
		device *ClientDevice
		want string
	}{
		{
			name: "reserved address already assigned",
			device: &ClientDevice{DeviceID: "existing-device", IP: "10.66.66.42", PubKey: base64.StdEncoding.EncodeToString(make([]byte, 32))},
			want: "address is already assigned",
		},
		{
			name: "public key already assigned",
			device: func() *ClientDevice {
				privateKey := make([]byte, 32)
				for i := range privateKey { privateKey[i] = byte(i + 1) }
				publicKey, _ := curve25519.X25519(privateKey, curve25519.Basepoint)
				return &ClientDevice{DeviceID: "existing-device", IP: "10.66.66.43", PubKey: base64.StdEncoding.EncodeToString(publicKey)}
			}(),
			want: "public key is already assigned",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := validPreparedRecoveryDatabase()
			database.Devices[test.device.DeviceID] = test.device
			if err := validateProvisioningRecoveryState(database); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validation error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestValidateProvisioningRecoveryStateRejectsDeviceIDAlreadyPresentInAnotherRecord(t *testing.T) {
	database := validPreparedRecoveryDatabase()
	database.Devices["legacy-record-key"] = &ClientDevice{
		DeviceID: "device-001",
		IP: "10.66.66.43",
		PubKey: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
	if err := validateProvisioningRecoveryState(database); err == nil || !strings.Contains(err.Error(), "device ID is already assigned") {
		t.Fatalf("duplicate device ID error = %v", err)
	}
}

func TestValidateProvisioningRecoveryStateRejectsDuplicatePreparedPublicKeys(t *testing.T) {
	database := validPreparedRecoveryDatabase()
	second := database.ProvisioningOperations["operation-001"]
	second.OperationID, second.AccountID, second.DeviceID = "operation-002", "account-002", "device-002"
	second.ReservedIP = "10.66.66.43"
	database.ProvisioningOperations[second.OperationID] = second
	database.Devices[second.DeviceID] = &ClientDevice{
		DeviceID: second.DeviceID, IP: second.ReservedIP,
		PrivKey: database.Devices["device-001"].PrivKey,
		PubKey: second.DevicePublicKey,
	}
	if err := validateProvisioningRecoveryState(database); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Fatalf("duplicate public key error = %v", err)
	}
}

func TestValidateProvisioningRecoveryStateRejectsDuplicatePreparedReservations(t *testing.T) {
	database := validPreparedRecoveryDatabase()
	second := database.ProvisioningOperations["operation-001"]
	second.OperationID, second.AccountID, second.DeviceID = "operation-002", "account-002", "device-002"
	secondPrivateKey := make([]byte, 32)
	for i := range secondPrivateKey {
		secondPrivateKey[i] = byte(200 - i)
	}
	secondPublicKey, err := curve25519.X25519(secondPrivateKey, curve25519.Basepoint)
	if err != nil {
		t.Fatalf("derive second test public key: %v", err)
	}
	second.DevicePublicKey = base64.StdEncoding.EncodeToString(secondPublicKey)
	database.ProvisioningOperations[second.OperationID] = second
	database.Devices[second.DeviceID] = &ClientDevice{
		DeviceID: second.DeviceID, IP: second.ReservedIP,
		PrivKey: base64.StdEncoding.EncodeToString(secondPrivateKey), PubKey: second.DevicePublicKey,
	}
	if err := validateProvisioningRecoveryState(database); err == nil || !strings.Contains(err.Error(), "same address") {
		t.Fatalf("duplicate reservation error = %v", err)
	}
}

func TestValidateProvisioningRecoveryStateRejectsNilDatabase(t *testing.T) {
	if err := validateProvisioningRecoveryState(nil); err == nil { t.Fatal("nil database was accepted") }
}
