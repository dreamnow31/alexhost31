package accountapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

func TestPostgresClientConfigIntegrationRejectsPastDueDevice(t *testing.T) {
	store := openRegistrationIntegrationStore(t)

	accountID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	deviceID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	compact := strings.ReplaceAll(accountID, "-", "")
	username := "cfg" + compact[:20]
	token := "client-config-integration-" + compact
	sessionHash := sha256.Sum256([]byte(token))
	deviceKeyHash := sha256.Sum256([]byte("device-key-" + compact))

	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM accounts WHERE id=$1::uuid", accountID)
	})

	if _, err := store.db.Exec(`
		INSERT INTO accounts(id, username, username_normalized, password_hash)
		VALUES($1::uuid, $2, $2, 'integration-test-hash')`, accountID, username); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO account_sessions(token_hash, account_id, expires_at)
		VALUES($1, $2::uuid, now() + interval '1 hour')`, sessionHash[:], accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO account_devices(
			id, account_id, device_key_hash, display_name, platform,
			billing_period_ends_at, billing_status
		) VALUES($1::uuid, $2::uuid, $3, 'Integration device', 'android',
			now() - interval '1 minute', 'past_due')`,
		deviceID, accountID, deviceKeyHash[:]); err != nil {
		t.Fatal(err)
	}

	request := ClientConfigRequest{
		DeviceID: deviceID,
		RegionID: "integration-region",
		ProtocolMode: "srtp-wrap-a",
		IdempotencyKey: "past-due-device-test-0001",
	}
	_, err = store.RequestClientConfiguration(context.Background(), token, request)
	if !errors.Is(err, ErrClientConfigDeviceInvalid) {
		t.Fatalf("past-due device request error = %v, want %v", err, ErrClientConfigDeviceInvalid)
	}

	var configurations int
	if err := store.db.QueryRow(
		"SELECT count(*) FROM client_configurations WHERE account_id=$1::uuid AND device_id=$2::uuid",
		accountID, deviceID,
	).Scan(&configurations); err != nil {
		t.Fatal(err)
	}
	if configurations != 0 {
		t.Fatalf("past-due device created %d client configurations, want 0", configurations)
	}

	// An otherwise identical active device passes the device billing gate and
	// reaches the independent subscription check.
	if _, err := store.db.Exec(
		"UPDATE account_devices SET billing_status='active' WHERE id=$1::uuid", deviceID,
	); err != nil {
		t.Fatal(err)
	}
	request.IdempotencyKey = "active-device-test-000001"
	_, err = store.RequestClientConfiguration(context.Background(), token, request)
	if !errors.Is(err, ErrClientConfigSubscriptionRequired) {
		t.Fatalf("active device request error = %v, want subscription check %v",
			err, ErrClientConfigSubscriptionRequired)
	}
}
