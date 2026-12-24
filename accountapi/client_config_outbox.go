package accountapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrOutboxLeaseLost = errors.New("client configuration outbox lease lost")
	ErrOutboxNotFound  = errors.New("client configuration outbox operation not found")
)

type ClientConfigOperationType string

const (
	ClientConfigPrepare   ClientConfigOperationType = "prepare"
	ClientConfigValidate  ClientConfigOperationType = "validate"
	ClientConfigActivate  ClientConfigOperationType = "activate"
	ClientConfigDeactivate ClientConfigOperationType = "deactivate"
	ClientConfigRevoke    ClientConfigOperationType = "revoke"
	ClientConfigStatus    ClientConfigOperationType = "status"
)

func (t ClientConfigOperationType) valid() bool {
	switch t {
	case ClientConfigPrepare, ClientConfigValidate, ClientConfigActivate,
		ClientConfigDeactivate, ClientConfigRevoke, ClientConfigStatus:
		return true
	default:
		return false
	}
}

// ClientConfigOperation contains metadata only. Payload must never contain
// credentials, private keys, PSKs, import URIs, access tokens or config blobs.
type ClientConfigOperation struct {
	OperationID     string
	ConfigurationID string
	AccountID       string
	DeviceID        string
	RegionID        string
	ProtocolMode    string
	Type            ClientConfigOperationType
	ConfigVersion   int64
	Payload         json.RawMessage
	AttemptCount    int
	MaxAttempts     int
	LeaseOwner      string
	LeaseExpiresAt  *time.Time
}

var (
	outboxErrorCodePattern = regexp.MustCompile("^[a-z][a-z0-9_]{0,95}$")
	clientConfigUUIDPattern = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
)

var allowedOutboxMetadataKeys = map[string]struct{}{
	"requested_by": {},
	"reason": {},
	"correlation_id": {},
}

func (o ClientConfigOperation) validate() error {
	if !clientConfigUUIDPattern.MatchString(o.OperationID) ||
		!clientConfigUUIDPattern.MatchString(o.ConfigurationID) ||
		!clientConfigUUIDPattern.MatchString(o.AccountID) ||
		!clientConfigUUIDPattern.MatchString(o.DeviceID) {
		return errors.New("operation, configuration, account and device ids must be UUIDs")
	}
	if !o.Type.valid() {
		return errors.New("unsupported client configuration operation")
	}
	if strings.TrimSpace(o.RegionID) == "" || len(o.RegionID) > 128 {
		return errors.New("invalid region id")
	}
	if !validProtocolMode(o.ProtocolMode) {
		return errors.New("invalid protocol mode")
	}
	if o.ConfigVersion < 1 {
		return errors.New("configuration version must be positive")
	}
	if len(o.Payload) == 0 {
		o.Payload = json.RawMessage("{}")
	}
	if len(o.Payload) > 16<<10 || !json.Valid(o.Payload) {
		return errors.New("outbox payload must be valid JSON within 16 KiB")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(o.Payload, &object); err != nil || object == nil {
		return errors.New("outbox payload must be a JSON object")
	}
	// Strict allowlist prevents accidental credential/configuration leakage.
	for key, raw := range object {
		if _, ok := allowedOutboxMetadataKeys[key]; !ok {
			return errors.New("outbox payload contains unsupported metadata field")
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil || len(value) > 128 {
			return errors.New("outbox metadata values must be strings of at most 128 bytes")
		}
	}
	return nil
}

// EnqueueClientConfigOperation inserts into the outbox using the caller's
// transaction. Callers must commit configuration, event and outbox atomically.
func (s *PostgresStore) EnqueueClientConfigOperation(ctx context.Context, tx *sql.Tx, op ClientConfigOperation) error {
	if tx == nil {
		return errors.New("transaction is required")
	}
	if err := op.validate(); err != nil {
		return err
	}
	payload := op.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	if op.MaxAttempts == 0 {
		op.MaxAttempts = 12
	}
	if op.MaxAttempts < 1 || op.MaxAttempts > 100 {
		return errors.New("max attempts must be between 1 and 100")
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO client_configuration_outbox (
			operation_id, configuration_id, account_id, device_id, region_id, protocol_mode,
			operation_type, config_version, payload, max_attempts
		) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9::jsonb,$10)`,
		op.OperationID, op.ConfigurationID, op.AccountID, op.DeviceID, op.RegionID,
		op.ProtocolMode, string(op.Type), op.ConfigVersion, []byte(payload), op.MaxAttempts)
	if err != nil {
		return fmt.Errorf("enqueue client configuration operation: %w", err)
	}
	return nil
}

// ClaimClientConfigOperation leases one due operation. Expired leases are
// reclaimable, and the same operation ID is retained across every retry.
func (s *PostgresStore) ClaimClientConfigOperation(ctx context.Context, worker string, lease time.Duration) (ClientConfigOperation, error) {
	worker = strings.TrimSpace(worker)
	if worker == "" || len(worker) > 128 {
		return ClientConfigOperation{}, errors.New("worker id must contain 1-128 characters")
	}
	if lease < 10*time.Second || lease > 5*time.Minute {
		return ClientConfigOperation{}, errors.New("lease duration must be between 10 seconds and 5 minutes")
	}
	// Expire a crashed worker's final attempt instead of leaving it stuck.
	_, err := s.db.ExecContext(ctx, `
		WITH exhausted AS (
			UPDATE client_configuration_outbox
			SET status='dead',lease_owner=NULL,lease_expires_at=NULL,
			    last_error_code='attempts_exhausted',updated_at=now()
			WHERE status='processing' AND lease_expires_at<=now()
			  AND attempt_count>=max_attempts
			RETURNING operation_type,configuration_id,account_id,device_id,region_id,protocol_mode
		), failed AS (
			UPDATE client_configurations c
			SET status='failed',last_error_code='attempts_exhausted',updated_at=now()
			FROM exhausted o
			WHERE c.id=o.configuration_id AND c.account_id=o.account_id AND c.device_id=o.device_id
			  AND o.operation_type IN ('prepare','validate','activate') AND c.status IN ('pending','provisioning')
			RETURNING c.id,c.account_id,c.device_id,o.region_id,o.protocol_mode
		), event AS (
			INSERT INTO client_configuration_events
				(configuration_id,account_id,device_id,event_type,actor_type,region_id,protocol_mode,outcome_code)
			SELECT id,account_id,device_id,'failed','system',region_id,protocol_mode,'attempts_exhausted'
			FROM failed
			RETURNING id
		)
		SELECT count(*) FROM event`)
	if err != nil {
		return ClientConfigOperation{}, fmt.Errorf("expire exhausted client configuration operation: %w", err)
	}
	var op ClientConfigOperation
	var payload []byte
	var expires time.Time
	err = s.db.QueryRowContext(ctx, `
		WITH candidate AS (
			SELECT id FROM client_configuration_outbox
			WHERE attempt_count < max_attempts
			  AND ((status='pending' AND available_at<=now())
			       OR (status='processing' AND lease_expires_at<=now()))
			ORDER BY available_at,id
			FOR UPDATE SKIP LOCKED LIMIT 1
		), claimed AS (
			UPDATE client_configuration_outbox o
			SET status='processing', lease_owner=$1,
			    lease_expires_at=now()+($2 * interval '1 second'),
			    attempt_count=o.attempt_count+1, updated_at=now()
			FROM candidate c WHERE o.id=c.id
			RETURNING o.operation_id::text,o.configuration_id::text,o.account_id::text,
			          o.device_id::text,o.region_id,o.protocol_mode,o.operation_type,o.config_version,o.payload,
			          o.attempt_count,o.max_attempts,o.lease_expires_at
		), transitioned AS (
			UPDATE client_configurations c
			SET status='provisioning',updated_at=now()
			FROM claimed o
			WHERE c.id=o.configuration_id::uuid AND o.operation_type='prepare' AND c.status='pending'
			RETURNING c.id,c.account_id,c.device_id,c.region_id,c.protocol_mode
		), event AS (
			INSERT INTO client_configuration_events
				(configuration_id,account_id,device_id,event_type,actor_type,region_id,protocol_mode)
			SELECT id,account_id,device_id,'provisioning_started','system',region_id,protocol_mode
			FROM transitioned
			RETURNING id
		)
		SELECT o.operation_id,o.configuration_id,o.account_id,o.device_id,o.region_id,
		       o.protocol_mode,o.operation_type,o.config_version,o.payload,o.attempt_count,
		       o.max_attempts,o.lease_expires_at
		FROM claimed o CROSS JOIN (SELECT count(*) FROM event) e`,
		worker, lease.Seconds()).Scan(
		&op.OperationID, &op.ConfigurationID, &op.AccountID, &op.DeviceID,
		&op.RegionID, &op.ProtocolMode, &op.Type, &op.ConfigVersion, &payload,
		&op.AttemptCount, &op.MaxAttempts, &expires)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ClientConfigOperation{}, ErrOutboxNotFound
		}
		return ClientConfigOperation{}, fmt.Errorf("claim client configuration operation: %w", err)
	}
	op.Payload = append(json.RawMessage(nil), payload...)
	op.LeaseOwner = worker
	op.LeaseExpiresAt = &expires
	return op, nil
}

// CheckClientConfigOperationEntitlement revalidates paid-device access immediately
// before regional provisioning. Cleanup/status operations remain available so an
// unpaid device can still be deactivated or revoked. Account then device locks
// match ProcessDueBilling's lock order and serialize against period renewal.
func (s *PostgresStore) CheckClientConfigOperationEntitlement(ctx context.Context, op ClientConfigOperation, worker string) (bool, error) {
	requiresEntitlement := op.Type == ClientConfigPrepare || op.Type == ClientConfigValidate || op.Type == ClientConfigActivate
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin client configuration entitlement check: %w", err)
	}
	defer tx.Rollback()

	// Cleanup/status operations do not require a paid device, but they must
	// still prove that this worker owns a live lease before contacting a region.
	entitled := !requiresEntitlement
	if requiresEntitlement {
		var accountActive bool
		err = tx.QueryRowContext(ctx, `SELECT is_active FROM accounts WHERE id=$1::uuid FOR UPDATE`, op.AccountID).Scan(&accountActive)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("lock client configuration account: %w", err)
		}
		if err == nil && accountActive {
			var status string
			var periodEnd sql.NullTime
			var databaseNow time.Time
			err = tx.QueryRowContext(ctx, `
				SELECT billing_status,billing_period_ends_at,now()
				FROM account_devices
				WHERE id=$1::uuid AND account_id=$2::uuid AND revoked_at IS NULL
				FOR UPDATE`, op.DeviceID, op.AccountID).Scan(&status, &periodEnd, &databaseNow)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return false, fmt.Errorf("lock client configuration device: %w", err)
			}
			if err == nil {
				entitled = deviceBillingEntitled(status, periodEnd, databaseNow)
			}
		}
	}
	if entitled {
		// The billing row locks may have delayed this check long enough for the
		// original lease to expire. Revalidate ownership and extend the lease to at least the worker's default lease window
		// before allowing the remote call.
		var leasedOperationID string
		err = tx.QueryRowContext(ctx, `
			UPDATE client_configuration_outbox
			SET lease_expires_at=GREATEST(lease_expires_at,now()+interval '45 seconds'),updated_at=now()
			WHERE operation_id=$1::uuid AND status='processing' AND lease_owner=$2
			  AND lease_expires_at>now()
			RETURNING operation_id::text`, op.OperationID, worker).Scan(&leasedOperationID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrOutboxLeaseLost
		}
		if err != nil {
			return false, fmt.Errorf("renew client configuration operation lease: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return false, fmt.Errorf("commit client configuration entitlement check: %w", err)
		}
		return true, nil
	}

	var configurationID, accountID, deviceID, regionID, protocolMode string
	err = tx.QueryRowContext(ctx, `
		UPDATE client_configuration_outbox
		SET status='dead',lease_owner=NULL,lease_expires_at=NULL,
		    last_error_code='device_payment_required',updated_at=now()
		WHERE operation_id=$1::uuid AND status='processing' AND lease_owner=$2
		  AND lease_expires_at>now()
		RETURNING configuration_id::text,account_id::text,device_id::text,region_id,protocol_mode`,
		op.OperationID, worker).Scan(&configurationID, &accountID, &deviceID, &regionID, &protocolMode)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrOutboxLeaseLost
	}
	if err != nil {
		return false, fmt.Errorf("reject unpaid client configuration operation: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		UPDATE client_configurations
		SET status='failed',last_error_code='device_payment_required',updated_at=now()
		WHERE id=$1::uuid AND account_id=$2::uuid AND device_id=$3::uuid
		  AND status IN ('pending','provisioning')`, configurationID, accountID, deviceID); err != nil {
		return false, fmt.Errorf("mark unpaid client configuration failed: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO client_configuration_events
			(configuration_id,account_id,device_id,event_type,actor_type,region_id,protocol_mode,outcome_code)
		VALUES($1::uuid,$2::uuid,$3::uuid,'failed','system',$4,$5,'device_payment_required')`,
		configurationID, accountID, deviceID, regionID, protocolMode); err != nil {
		return false, fmt.Errorf("record unpaid client configuration event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit unpaid client configuration rejection: %w", err)
	}
	return false, nil
}

// RenewClientConfigOperationLease extends only a currently live lease owned
// by this worker. It never resurrects an expired lease or a reclaimed operation.
func (s *PostgresStore) RenewClientConfigOperationLease(ctx context.Context, operationID, worker string, lease time.Duration) error {
	if worker == "" || len(worker) > 128 {
		return errors.New("worker id must contain 1-128 characters")
	}
	if lease < 10*time.Second || lease > 5*time.Minute {
		return errors.New("lease duration must be between 10 seconds and 5 minutes")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE client_configuration_outbox
		SET lease_expires_at=now()+($1 * interval '1 second'),updated_at=now()
		WHERE operation_id=$2::uuid AND status='processing' AND lease_owner=$3
		  AND lease_expires_at>now()`, lease.Seconds(), operationID, worker)
	if err != nil {
		return fmt.Errorf("renew client configuration operation lease: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("inspect renewed operation lease: %w", err)
	}
	if n != 1 {
		return ErrOutboxLeaseLost
	}
	return nil
}

// CompleteClientConfigOperation only acknowledges an operation held by the
// caller's current lease; a stale worker cannot complete a reclaimed task.
func (s *PostgresStore) CompleteClientConfigOperation(ctx context.Context, operationID, worker string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE client_configuration_outbox
		SET status='completed',completed_at=now(),lease_owner=NULL,
		    lease_expires_at=NULL,last_error_code=NULL,updated_at=now()
		WHERE operation_id=$1::uuid AND status='processing' AND lease_owner=$2
		  AND lease_expires_at>now()`, operationID, worker)
	if err != nil {
		return fmt.Errorf("complete client configuration operation: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("inspect completed operation: %w", err)
	}
	if n != 1 {
		return ErrOutboxLeaseLost
	}
	return nil
}

// RetryClientConfigOperation releases a lease and schedules bounded retry.
// ErrorCode is a stable machine code, never raw remote error text or secrets.
func (s *PostgresStore) RetryClientConfigOperation(ctx context.Context, operationID, worker, errorCode string, delay time.Duration) error {
	errorCode = strings.TrimSpace(errorCode)
	if !outboxErrorCodePattern.MatchString(errorCode) {
		return errors.New("error code must be a lowercase machine code")
	}
	if delay < 0 || delay > time.Hour {
		return errors.New("retry delay must be between 0 and 1 hour")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin client configuration retry: %w", err)
	}
	defer tx.Rollback()

	var status, operationType, configurationID, accountID, deviceID, regionID, protocolMode string
	err = tx.QueryRowContext(ctx, `
		UPDATE client_configuration_outbox
		SET status=CASE WHEN attempt_count>=max_attempts THEN 'dead' ELSE 'pending' END,
		    available_at=now()+($1 * interval '1 second'),
		    lease_owner=NULL,lease_expires_at=NULL,last_error_code=$2,updated_at=now()
		WHERE operation_id=$3::uuid AND status='processing' AND lease_owner=$4
		  AND lease_expires_at>now()
		RETURNING status,operation_type,configuration_id::text,account_id::text,
		          device_id::text,region_id,protocol_mode`,
		delay.Seconds(), errorCode, operationID, worker).Scan(
		&status, &operationType, &configurationID, &accountID, &deviceID, &regionID, &protocolMode)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrOutboxLeaseLost
	}
	if err != nil {
		return fmt.Errorf("retry client configuration operation: %w", err)
	}

	// A provisioning operation that exhausts retries is terminally failed in the
	// same transaction as its outbox row. Cleanup/status failures remain separate.
	if status == "dead" && (operationType == string(ClientConfigPrepare) || operationType == string(ClientConfigValidate) || operationType == string(ClientConfigActivate)) {
		result, updateErr := tx.ExecContext(ctx, `
			UPDATE client_configurations
			SET status='failed',last_error_code=$1,updated_at=now()
			WHERE id=$2::uuid AND account_id=$3::uuid AND device_id=$4::uuid
			  AND status IN ('pending','provisioning')`,
			errorCode, configurationID, accountID, deviceID)
		if updateErr != nil {
			return fmt.Errorf("mark exhausted client configuration failed: %w", updateErr)
		}
		rows, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return fmt.Errorf("inspect failed client configuration transition: %w", rowsErr)
		}
		if rows == 1 {
			if _, err = tx.ExecContext(ctx, `
				INSERT INTO client_configuration_events
					(configuration_id,account_id,device_id,event_type,actor_type,region_id,protocol_mode,outcome_code)
				VALUES($1::uuid,$2::uuid,$3::uuid,'failed','system',$4,$5,$6)`,
				configurationID, accountID, deviceID, regionID, protocolMode, errorCode); err != nil {
				return fmt.Errorf("record failed client configuration event: %w", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit client configuration retry: %w", err)
	}
	return nil
}
