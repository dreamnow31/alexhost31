package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAdminSetAccountSpeedLimitUpdatesAllAccountDevicesAndLiveBuckets(t *testing.T) {
	entry, runtime, dir := limitsTestDB(t)
	entry.AccountID = "account-123"
	second := &PasswordEntry{AccountID: "account-123"}
	other := &PasswordEntry{AccountID: "account-456"}
	db.Passwords["client-2"] = second
	db.Passwords["other-account"] = other

	response, err := adminSetAccountSpeedLimit(dir, db, []string{"--account-id", "account-123", "--speed-mbps", "0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK {
		t.Fatalf("response = %+v", response)
	}
	for name, current := range map[string]*PasswordEntry{"client": entry, "client-2": second} {
		if current.Limits.DownloadKbps != 100 || current.Limits.UploadKbps != 100 {
			t.Fatalf("%s limits = %+v, want 100 Kbps in both directions", name, current.Limits)
		}
		if current.Limits.Revision != 1 {
			t.Fatalf("%s revision = %d, want 1", name, current.Limits.Revision)
		}
	}
	if other.Limits.DownloadKbps != 0 || other.Limits.UploadKbps != 0 {
		t.Fatalf("unrelated account limits changed: %+v", other.Limits)
	}
	if runtime.download.rate != 12_500 || runtime.upload.rate != 12_500 {
		t.Fatalf("live token bucket rates = %v/%v, want 12500 bytes/sec", runtime.download.rate, runtime.upload.rate)
	}

	if _, err := adminSetAccountSpeedLimit(dir, db, []string{"--account-id", "account-123", "--speed-mbps", "0"}); err != nil {
		t.Fatal(err)
	}
	if runtime.download.enabled.Load() || runtime.upload.enabled.Load() {
		t.Fatal("zero Mbps did not disable both live limits")
	}
}

func TestAdminSetAccountSpeedLimitRejectsUnknownOrInvalidAccounts(t *testing.T) {
	_, _, dir := limitsTestDB(t)
	for _, args := range [][]string{
		{"--account-id", "missing", "--speed-mbps", "0.1"},
		{"--account-id", " ", "--speed-mbps", "0.1"},
		{"--account-id", "account-123", "--speed-mbps", "-0.1"},
		{"--account-id", "account-123", "--speed-mbps", "0.001"},
		{"--account-id", "account-123", "--speed-mbps", "0.05"},
		{"--account-id", "account-123", "--speed-mbps", "0.099"},
		{"--account-id", "account-123", "--speed-mbps", "0.0001"},
		{"--account-id", "account-123", "--speed-mbps", "NaN"},
	} {
		if _, err := adminSetAccountSpeedLimit(dir, db, args); err == nil {
			t.Fatalf("invalid account speed update accepted: %v", args)
		}
	}
}

func TestAdminCreatePasswordStoresCentralAccountAndDeviceBinding(t *testing.T) {
	dir := t.TempDir()
	loaded := testDatabase("owner", 0)
	response, err := adminCreatePassword(dir, loaded, []string{
		"--client-password", "ABCDEFGHJKLMNPQR",
		"--account-id", "account-123",
		"--device-id", "device-123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Password == nil || response.Password.AccountID != "account-123" || response.Password.DeviceID != "device-123" {
		t.Fatalf("admin password info = %+v", response.Password)
	}
	entry := loaded.Passwords["ABCDEFGHJKLMNPQR"]
	if entry == nil || entry.AccountID != "account-123" || entry.DeviceID != "device-123" {
		t.Fatalf("stored account/device binding = %+v", entry)
	}
	if _, err := os.Stat(filepath.Join(dir, "passwords.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAdminCreatePasswordRejectsDeviceBindingWithoutAccount(t *testing.T) {
	dir := t.TempDir()
	loaded := testDatabase("owner", 0)
	if _, err := adminCreatePassword(dir, loaded, []string{"--device-id", "device-123"}); err == nil {
		t.Fatal("device binding without account ID was accepted")
	}
}
