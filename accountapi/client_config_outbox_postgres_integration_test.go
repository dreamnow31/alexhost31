package accountapi

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestPostgresClientConfigEntitlementChecksBillingAndLeaseForAllOperations(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, token := createDeviceIntegrationAccount(t, store, 0)
	device, err := store.RegisterDevice(token, "billing-entitlement-device-0001", "Billing entitlement device", "android")
	if err != nil {
		t.Fatalf("register device: %v", err)
	}

	regionSuffix, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	regionID := "billing-entitlement-" + regionSuffix[:8]
	if _, err := store.db.Exec(`
		INSERT INTO regions(id,display_name,country_code,api_base_url)
		VALUES($1,'Billing entitlement test region','DE','http://127.0.0.1')`, regionID); err != nil {
		t.Fatalf("create test region: %v", err)
	}
	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM client_configuration_outbox WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM client_configuration_events WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM client_configurations WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM regions WHERE id=$1", regionID)
	})

	insertOperation := func(operationType ClientConfigOperationType, leaseOwner string) ClientConfigOperation {
		t.Helper()
		configID, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		operationID, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`
			INSERT INTO client_configurations
				(id,account_id,device_id,region_id,protocol_mode,status,config_version,adapter_version,
				 provisioning_operation_id,idempotency_key,expires_at)
			VALUES($1::uuid,$2::uuid,$3::uuid,$4,'srtp-wrap-a','provisioning',1,'test',$5::uuid,$6,now()+interval '1 hour')`,
			configID, accountID, device.ID, regionID, operationID, "idempotency-"+operationID); err != nil {
			t.Fatalf("insert client configuration: %v", err)
		}
		if _, err := store.db.Exec(`
			INSERT INTO client_configuration_outbox
				(operation_id,configuration_id,account_id,device_id,region_id,operation_type,
				 config_version,payload,protocol_mode,status,lease_owner,lease_expires_at)
			VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,1,'{}'::jsonb,'srtp-wrap-a',
			       'processing',$7,now()+interval '1 minute')`,
			operationID, configID, accountID, device.ID, regionID, string(operationType), leaseOwner); err != nil {
			t.Fatalf("insert processing outbox operation: %v", err)
		}
		return ClientConfigOperation{
			OperationID: operationID, ConfigurationID: configID, AccountID: accountID,
			DeviceID: device.ID, RegionID: regionID, ProtocolMode: "srtp-wrap-a",
			Type: operationType, ConfigVersion: 1,
		}
	}

	// Included devices have no billing period and remain entitled.
	freeOperation := insertOperation(ClientConfigPrepare, "worker-free")
	allowed, err := store.CheckClientConfigOperationEntitlement(context.Background(), freeOperation, "worker-free")
	if err != nil || !allowed {
		t.Fatalf("included device entitlement: allowed=%v err=%v, want allowed", allowed, err)
	}
	var renewed bool
	if err := store.db.QueryRow(`
		SELECT lease_expires_at >= now()+interval '40 seconds'
		FROM client_configuration_outbox WHERE operation_id=$1::uuid`, freeOperation.OperationID).Scan(&renewed); err != nil {
		t.Fatal(err)
	}
	if !renewed {
		t.Fatal("entitled provisioning did not retain a live worker lease")
	}

	// Cleanup is permitted without a paid period, but only with a live lease.
	cleanupOperation := insertOperation(ClientConfigRevoke, "worker-cleanup")
	allowed, err = store.CheckClientConfigOperationEntitlement(context.Background(), cleanupOperation, "worker-cleanup")
	if err != nil || !allowed {
		t.Fatalf("cleanup entitlement: allowed=%v err=%v, want allowed", allowed, err)
	}
	if _, err := store.db.Exec(`
		UPDATE client_configuration_outbox SET lease_expires_at=now()-interval '1 second'
		WHERE operation_id=$1::uuid`, cleanupOperation.OperationID); err != nil {
		t.Fatal(err)
	}
	allowed, err = store.CheckClientConfigOperationEntitlement(context.Background(), cleanupOperation, "worker-cleanup")
	if allowed || !errors.Is(err, ErrOutboxLeaseLost) {
		t.Fatalf("expired cleanup lease: allowed=%v err=%v, want ErrOutboxLeaseLost", allowed, err)
	}


	// An additional device with an active, unexpired billing period remains entitled.
	if _, err := store.db.Exec(`
		UPDATE account_devices SET billing_status='active',
			billing_period_ends_at=now()+interval '1 month'
		WHERE id=$1::uuid AND account_id=$2::uuid`, device.ID, accountID); err != nil {
		t.Fatal(err)
	}
	paidOperation := insertOperation(ClientConfigValidate, "worker-paid")
	allowed, err = store.CheckClientConfigOperationEntitlement(context.Background(), paidOperation, "worker-paid")
	if err != nil || !allowed {
		t.Fatalf("active paid device entitlement: allowed=%v err=%v, want allowed", allowed, err)
	}

	// A past-due paid device must be rejected before remote provisioning.
	if _, err := store.db.Exec(`
		UPDATE account_devices SET billing_status='past_due',
			billing_period_ends_at=now()-interval '1 hour'
		WHERE id=$1::uuid AND account_id=$2::uuid`, device.ID, accountID); err != nil {
		t.Fatal(err)
	}
	unpaidOperation := insertOperation(ClientConfigActivate, "worker-unpaid")
	allowed, err = store.CheckClientConfigOperationEntitlement(context.Background(), unpaidOperation, "worker-unpaid")
	if err != nil || allowed {
		t.Fatalf("past-due provisioning: allowed=%v err=%v, want denied without retryable error", allowed, err)
	}

	var outboxStatus, outboxError, configStatus, configError, eventCode string
	if err := store.db.QueryRow(`
		SELECT o.status,o.last_error_code,c.status,c.last_error_code,e.outcome_code
		FROM client_configuration_outbox o
		JOIN client_configurations c ON c.id=o.configuration_id
		JOIN client_configuration_events e ON e.configuration_id=c.id
		WHERE o.operation_id=$1::uuid AND e.event_type='failed'
		ORDER BY e.id DESC LIMIT 1`, unpaidOperation.OperationID).Scan(
		&outboxStatus, &outboxError, &configStatus, &configError, &eventCode); err != nil {
		t.Fatalf("read unpaid provisioning rejection: %v", err)
	}
	if outboxStatus != "dead" || outboxError != "device_payment_required" ||
		configStatus != "failed" || configError != "device_payment_required" ||
		eventCode != "device_payment_required" {
		t.Fatalf("unpaid rejection state: outbox=%s/%s config=%s/%s event=%s",
			outboxStatus, outboxError, configStatus, configError, eventCode)
	}
	var leaseCleared bool
	if err := store.db.QueryRow(`
		SELECT lease_owner IS NULL AND lease_expires_at IS NULL
		FROM client_configuration_outbox WHERE operation_id=$1::uuid`, unpaidOperation.OperationID).Scan(&leaseCleared); err != nil {
		t.Fatal(err)
	}
	if !leaseCleared {
		t.Fatal(fmt.Sprintf("unpaid operation retained its worker lease: %s", unpaidOperation.OperationID))
	}

	// Revoked devices must also be rejected, even if their billing period is active.
	if _, err := store.db.Exec(`
		UPDATE account_devices SET billing_status='active',
			revoked_at=now(),billing_period_ends_at=now()+interval '1 month'
		WHERE id=$1::uuid AND account_id=$2::uuid`, device.ID, accountID); err != nil {
		t.Fatal(err)
	}
	revokedOperation := insertOperation(ClientConfigPrepare, "worker-revoked")
	allowed, err = store.CheckClientConfigOperationEntitlement(context.Background(), revokedOperation, "worker-revoked")
	if err != nil || allowed {
		t.Fatalf("revoked device provisioning: allowed=%v err=%v, want denied", allowed, err)
	}
	var revokedOutboxStatus, revokedError string
	if err := store.db.QueryRow(`
		SELECT status,last_error_code FROM client_configuration_outbox
		WHERE operation_id=$1::uuid`, revokedOperation.OperationID).Scan(&revokedOutboxStatus, &revokedError); err != nil {
		t.Fatal(err)
	}
	if revokedOutboxStatus != "dead" || revokedError != "device_payment_required" {
		t.Fatalf("revoked device rejection: outbox=%s/%s", revokedOutboxStatus, revokedError)
	}

	// Exhausted validate/activate operations must fail the configuration, both
	// when the current worker records its final retry and when a crashed worker's
	// final lease expires before another claim.
	terminalValidate := insertOperation(ClientConfigValidate, "worker-terminal-validate")
	if _, err := store.db.Exec(`
		UPDATE client_configuration_outbox SET attempt_count=max_attempts
		WHERE operation_id=$1::uuid`, terminalValidate.OperationID); err != nil {
		t.Fatal(err)
	}
	if err := store.RetryClientConfigOperation(context.Background(), terminalValidate.OperationID,
		"worker-terminal-validate", "validation_rejected", 5*time.Second); err != nil {
		t.Fatalf("persist terminal validation failure: %v", err)
	}
	assertTerminalFailure := func(operation ClientConfigOperation, wantCode string) {
		t.Helper()
		var status, errorCode, configStatus, configError, eventCode string
		if err := store.db.QueryRow(`
			SELECT o.status,o.last_error_code,c.status,c.last_error_code,e.outcome_code
			FROM client_configuration_outbox o
			JOIN client_configurations c ON c.id=o.configuration_id
			JOIN client_configuration_events e ON e.configuration_id=c.id
			WHERE o.operation_id=$1::uuid AND e.event_type='failed'
			ORDER BY e.id DESC LIMIT 1`, operation.OperationID).Scan(
			&status, &errorCode, &configStatus, &configError, &eventCode); err != nil {
			t.Fatalf("read terminal operation state %s: %v", operation.OperationID, err)
		}
		if status != "dead" || errorCode != wantCode || configStatus != "failed" ||
			configError != wantCode || eventCode != wantCode {
			t.Fatalf("terminal operation %s: outbox=%s/%s config=%s/%s event=%s",
				operation.OperationID, status, errorCode, configStatus, configError, eventCode)
		}
	}
	assertTerminalFailure(terminalValidate, "validation_rejected")

	terminalActivate := insertOperation(ClientConfigActivate, "worker-expired-activate")
	if _, err := store.db.Exec(`
		UPDATE client_configuration_outbox
		SET attempt_count=max_attempts,lease_expires_at=now()-interval '1 second'
		WHERE operation_id=$1::uuid`, terminalActivate.OperationID); err != nil {
		t.Fatal(err)
	}
	// Claim performs the expired-final-lease sweep before it selects a due
	// operation. The queue may legitimately contain another claimable row, so
	// assert the terminal row itself rather than requiring an empty queue.
	if _, err := store.ClaimClientConfigOperation(context.Background(), "worker-recovery", 45*time.Second); err != nil && !errors.Is(err, ErrOutboxNotFound) {
		t.Fatalf("sweep expired exhausted activation: %v", err)
	}
	assertTerminalFailure(terminalActivate, "attempts_exhausted")

}
