package accountapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPostgresClientConfigIntegrationOutboxDefersIneligibleAccessGrantOperations(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, err := newUUID()
	if err != nil { t.Fatal(err) }
	deviceID, err := newUUID()
	if err != nil { t.Fatal(err) }
	subscriptionID, err := newUUID()
	if err != nil { t.Fatal(err) }
	configurationID, err := newUUID()
	if err != nil { t.Fatal(err) }
	operationID, err := newUUID()
	if err != nil { t.Fatal(err) }
	activateOperationID, err := newUUID()
	if err != nil { t.Fatal(err) }
	validateOperationID, err := newUUID()
	if err != nil { t.Fatal(err) }

	compact := strings.ReplaceAll(accountID, "-", "")
	username := "outbox" + compact[:18]
	planID := "outbox-" + compact[:18]
	regionID := "outbox-" + compact[:18]
	deviceKeyHash := sha256.Sum256([]byte("outbox-device-" + compact))

	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM client_configuration_outbox WHERE operation_id=$1::uuid", operationID)
		_, _ = store.db.Exec("DELETE FROM client_configuration_outbox WHERE operation_id=$1::uuid", activateOperationID)
		_, _ = store.db.Exec("DELETE FROM client_configuration_outbox WHERE operation_id=$1::uuid", validateOperationID)
		_, _ = store.db.Exec("DELETE FROM client_configuration_events WHERE configuration_id=$1::uuid", configurationID)
		_, _ = store.db.Exec("DELETE FROM client_configurations WHERE id=$1::uuid", configurationID)
		_, _ = store.db.Exec("DELETE FROM subscriptions WHERE id=$1::uuid", subscriptionID)
		_, _ = store.db.Exec("DELETE FROM account_devices WHERE id=$1::uuid", deviceID)
		_, _ = store.db.Exec("DELETE FROM accounts WHERE id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM plans WHERE id=$1", planID)
		_, _ = store.db.Exec("DELETE FROM regions WHERE id=$1", regionID)
	})

	if _, err := store.db.Exec(`
		INSERT INTO accounts(id, username, username_normalized, password_hash)
		VALUES($1::uuid, $2, $2, 'integration-test-hash')`, accountID, username); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO plans(id, name, monthly_price_kopecks)
		VALUES($1, 'Outbox integration plan', 1000)`, planID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO subscriptions(id, account_id, plan_id, status, starts_at, ends_at)
		VALUES($1::uuid, $2::uuid, $3, 'active', now() - interval '1 hour', now() + interval '1 day')`,
		subscriptionID, accountID, planID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO regions(id, display_name, country_code, api_base_url)
		VALUES($1, 'Outbox integration region', 'DE', 'https://region.invalid')`, regionID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO account_devices(id, account_id, device_key_hash, display_name, platform, billing_status)
		VALUES($1::uuid, $2::uuid, $3, 'Outbox integration device', 'android', 'past_due')`,
		deviceID, accountID, deviceKeyHash[:]); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO client_configurations(
			id, account_id, device_id, region_id, protocol_mode, status,
			adapter_version, provisioning_operation_id, idempotency_key, expires_at
		) VALUES($1::uuid, $2::uuid, $3::uuid, $4, 'srtp-wrap-a', 'pending',
			'test-adapter', $5::uuid, 'outbox-integration-key-0001', now() + interval '1 day')`,
		configurationID, accountID, deviceID, regionID, operationID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO client_configuration_outbox(
			operation_id, configuration_id, account_id, device_id, region_id,
			protocol_mode, operation_type, config_version, payload
		) VALUES($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, 'srtp-wrap-a', 'prepare', 1, '{}'::jsonb)`,
		operationID, configurationID, accountID, deviceID, regionID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO client_configuration_outbox(
			operation_id, configuration_id, account_id, device_id, region_id,
			protocol_mode, operation_type, config_version, payload
		) VALUES($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, 'srtp-wrap-a', 'activate', 1, '{}'::jsonb)`,
		activateOperationID, configurationID, accountID, deviceID, regionID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`
		INSERT INTO client_configuration_outbox(
			operation_id, configuration_id, account_id, device_id, region_id,
			protocol_mode, operation_type, config_version, payload
		) VALUES($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, 'srtp-wrap-a', 'validate', 1, '{}'::jsonb)`,
		validateOperationID, configurationID, accountID, deviceID, regionID); err != nil { t.Fatal(err) }

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := store.ClaimClientConfigOperation(ctx, "billing-gate-test", 30*time.Second); !errors.Is(err, ErrOutboxNotFound) {
		t.Fatalf("past-due device operation claim error = %v, want %v", err, ErrOutboxNotFound)
	}
	var status string
	if err := store.db.QueryRow("SELECT status FROM client_configuration_outbox WHERE operation_id=$1::uuid", operationID).Scan(&status); err != nil { t.Fatal(err) }
	if status != "pending" { t.Fatalf("ineligible operation status = %q, want pending for later retry", status) }

	if _, err := store.db.Exec("UPDATE account_devices SET billing_status='active' WHERE id=$1::uuid", deviceID); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec("UPDATE subscriptions SET status='past_due' WHERE id=$1::uuid", subscriptionID); err != nil { t.Fatal(err) }
	if _, err := store.ClaimClientConfigOperation(ctx, "billing-gate-test", 30*time.Second); !errors.Is(err, ErrOutboxNotFound) {
		t.Fatalf("past-due subscription operation claim error = %v, want %v", err, ErrOutboxNotFound)
	}
	if _, err := store.db.Exec("UPDATE subscriptions SET status='active' WHERE id=$1::uuid", subscriptionID); err != nil { t.Fatal(err) }
	op, err := store.ClaimClientConfigOperation(ctx, "billing-gate-test", 30*time.Second)
	if err != nil { t.Fatalf("eligible operation was not claimable after billing recovery: %v", err) }
	if op.OperationID != operationID || op.Type != ClientConfigPrepare {
		t.Fatalf("claimed operation = %+v, want operation %s prepare", op, operationID)
	}
	activation, err := store.ClaimClientConfigOperation(ctx, "billing-gate-test", 30*time.Second)
	if err != nil {
		t.Fatalf("eligible activation operation was not claimable after billing recovery: %v", err)
	}
	if activation.OperationID != activateOperationID || activation.Type != ClientConfigActivate {
		t.Fatalf("claimed activation = %+v, want operation %s activate", activation, activateOperationID)
	}
	validation, err := store.ClaimClientConfigOperation(ctx, "billing-gate-test", 30*time.Second)
	if err != nil {
		t.Fatalf("eligible validation operation was not claimable after billing recovery: %v", err)
	}
	if validation.OperationID != validateOperationID || validation.Type != ClientConfigValidate {
		t.Fatalf("claimed validation = %+v, want operation %s validate", validation, validateOperationID)
	}
}
