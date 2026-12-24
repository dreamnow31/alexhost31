package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrClientConfigSessionInvalid = errors.New("invalid or expired account session")
	ErrClientConfigDeviceInvalid = errors.New("device is not active for this account")
	ErrClientConfigDevicePaymentRequired = errors.New("additional device billing period is unpaid or expired")
	ErrClientConfigSubscriptionRequired = errors.New("an active subscription or trial is required")
	ErrClientConfigRegionUnavailable = errors.New("selected region is unavailable")
	ErrClientConfigModeUnavailable = errors.New("protocol mode is not verified for selected region")
	ErrClientConfigIdempotencyConflict = errors.New("idempotency key was already used for a different request")
)

const clientConfigRequestTTL = 24 * time.Hour

var clientConfigRequestUUIDPattern = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

type ClientConfigRequest struct {
	DeviceID string `json:"device_id"`
	RegionID string `json:"region_id"`
	ProtocolMode string `json:"protocol_mode"`
	IdempotencyKey string `json:"idempotency_key"`
}

type ClientConfigRequestResult struct {
	ConfigurationID string `json:"configuration_id"`
	Status string `json:"status"`
	RegionID string `json:"region_id"`
	ProtocolMode string `json:"protocol_mode"`
	ConfigVersion int64 `json:"config_version"`
	OperationID string `json:"operation_id"`
	ExpiresAt time.Time `json:"expires_at"`
	AdapterVersion string `json:"adapter_version"`
}

// RequestClientConfiguration authorizes a device request and atomically writes
// the configuration row, audit event and regional dispatch operation. It never
// provisions remotely or returns credentials; the worker does that after commit.
func (s *PostgresStore) RequestClientConfiguration(ctx context.Context, token string, in ClientConfigRequest) (ClientConfigRequestResult, error) {
	if err := in.validate(); err != nil { return ClientConfigRequestResult{}, err }
	sessionHash := sha256.Sum256([]byte(token))
	tx, err := s.db.Begin()
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("begin client configuration request: %w", err) }
	defer tx.Rollback()

	var accountID string
	err = tx.QueryRow(`SELECT a.id::text FROM account_sessions x
		JOIN accounts a ON a.id=x.account_id
		WHERE x.token_hash=$1 AND x.revoked_at IS NULL AND x.expires_at>now() AND a.is_active=TRUE
		FOR UPDATE OF a`, sessionHash[:]).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) { return ClientConfigRequestResult{}, ErrClientConfigSessionInvalid }
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("authorize client configuration request: %w", err) }

	var deviceBillingStatus string
	var devicePeriodEnd sql.NullTime
	var databaseNow time.Time
	err = tx.QueryRow(`SELECT billing_status,billing_period_ends_at,now()
		FROM account_devices
		WHERE id=$1::uuid AND account_id=$2::uuid AND revoked_at IS NULL
		FOR UPDATE`, in.DeviceID, accountID).Scan(&deviceBillingStatus,&devicePeriodEnd,&databaseNow)
	if errors.Is(err, sql.ErrNoRows) { return ClientConfigRequestResult{}, ErrClientConfigDeviceInvalid }
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("verify configuration device: %w", err) }
	if !deviceBillingEntitled(deviceBillingStatus, devicePeriodEnd, databaseNow) {
		return ClientConfigRequestResult{}, ErrClientConfigDevicePaymentRequired
	}

	var deviceCount, deviceLimit int
	err = tx.QueryRow(`SELECT COUNT(*)::int, COALESCE((SELECT COALESCE(sub.device_limit_snapshot,p.max_devices,100)
		FROM subscriptions sub LEFT JOIN plans p ON p.id=sub.plan_id
		WHERE sub.account_id=$1::uuid AND sub.status IN ('trial','active')
		AND sub.starts_at<=now() AND (sub.ends_at IS NULL OR sub.ends_at>now())
		ORDER BY sub.starts_at DESC LIMIT 1),100)::int
		FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL`, accountID).Scan(&deviceCount,&deviceLimit)
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("verify subscription device limit: %w", err) }
	if deviceLimit < 1 || deviceCount > deviceLimit { return ClientConfigRequestResult{}, ErrDeviceLimitReached }

	var subscriptionActive bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM subscriptions
		WHERE account_id=$1::uuid AND status IN ('trial','active')
		AND starts_at<=now() AND (ends_at IS NULL OR ends_at>now()))`, accountID).Scan(&subscriptionActive)
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("verify configuration subscription: %w", err) }
	if !subscriptionActive { return ClientConfigRequestResult{}, ErrClientConfigSubscriptionRequired }

	var regionAvailable bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM regions
		WHERE id=$1 AND is_enabled=TRUE AND last_heartbeat_at>now()-interval '2 minutes'
		AND (capacity_clients=0 OR active_clients<capacity_clients))`, in.RegionID).Scan(&regionAvailable)
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("verify configuration region: %w", err) }
	if !regionAvailable { return ClientConfigRequestResult{}, ErrClientConfigRegionUnavailable }

	var adapterVersion string
	err = tx.QueryRow(`SELECT adapter_version FROM region_protocol_capabilities
		WHERE region_id=$1 AND protocol_mode=$2 AND is_enabled=TRUE
		AND verified_at IS NOT NULL AND adapter_version<>''`, in.RegionID, in.ProtocolMode).Scan(&adapterVersion)
	if errors.Is(err, sql.ErrNoRows) { return ClientConfigRequestResult{}, ErrClientConfigModeUnavailable }
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("verify regional protocol adapter: %w", err) }

	// Idempotent retries return the original pending/active resource, but a key
	// cannot be reused to silently change device, region or protocol.
	var existing ClientConfigRequestResult
	err = tx.QueryRow(`SELECT id::text,status,region_id,protocol_mode,config_version,
		provisioning_operation_id::text,expires_at,adapter_version
		FROM client_configurations WHERE account_id=$1::uuid AND device_id=$2::uuid
		AND idempotency_key=$3`, accountID, in.DeviceID, in.IdempotencyKey).Scan(
		&existing.ConfigurationID,&existing.Status,&existing.RegionID,&existing.ProtocolMode,
		&existing.ConfigVersion,&existing.OperationID,&existing.ExpiresAt,&existing.AdapterVersion)
	if err == nil {
		if existing.RegionID != in.RegionID || existing.ProtocolMode != in.ProtocolMode {
			return ClientConfigRequestResult{}, ErrClientConfigIdempotencyConflict
		}
		if err = tx.Commit(); err != nil { return ClientConfigRequestResult{}, fmt.Errorf("commit idempotent configuration response: %w", err) }
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) { return ClientConfigRequestResult{}, fmt.Errorf("load idempotent configuration request: %w", err) }

	configID, err := newUUID()
	if err != nil { return ClientConfigRequestResult{}, err }
	operationID, err := newUUID()
	if err != nil { return ClientConfigRequestResult{}, err }
	result := ClientConfigRequestResult{
		ConfigurationID: configID, Status: "pending", RegionID: in.RegionID,
		ProtocolMode: in.ProtocolMode, ConfigVersion: 1, OperationID: operationID,
		ExpiresAt: time.Now().UTC().Add(clientConfigRequestTTL), AdapterVersion: adapterVersion,
	}
	_, err = tx.Exec(`INSERT INTO client_configurations
		(id,account_id,device_id,region_id,protocol_mode,status,config_version,adapter_version,
		 provisioning_operation_id,idempotency_key,expires_at)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,'pending',1,$6,$7::uuid,$8,$9)`,
		configID,accountID,in.DeviceID,in.RegionID,in.ProtocolMode,adapterVersion,operationID,in.IdempotencyKey,result.ExpiresAt)
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("create pending client configuration: %w", err) }

	_, err = tx.Exec(`INSERT INTO client_configuration_events
		(configuration_id,account_id,device_id,event_type,actor_type,region_id,protocol_mode)
		VALUES($1::uuid,$2::uuid,$3::uuid,'requested','user',$4,$5)`,
		configID,accountID,in.DeviceID,in.RegionID,in.ProtocolMode)
	if err != nil { return ClientConfigRequestResult{}, fmt.Errorf("record client configuration request: %w", err) }

	payload, _ := json.Marshal(map[string]string{"reason":"user_requested"})
	op := ClientConfigOperation{
		OperationID:operationID, ConfigurationID:configID, AccountID:accountID,
		DeviceID:in.DeviceID, RegionID:in.RegionID, ProtocolMode:in.ProtocolMode, Type:ClientConfigPrepare,
		ConfigVersion:1, Payload:payload, MaxAttempts:12,
	}
	if err = s.EnqueueClientConfigOperation(ctx, tx, op); err != nil {
		return ClientConfigRequestResult{}, fmt.Errorf("enqueue client configuration provisioning: %w", err)
	}
	if err = tx.Commit(); err != nil { return ClientConfigRequestResult{}, fmt.Errorf("commit client configuration request: %w", err) }
	return result, nil
}

// deviceBillingEntitled keeps the included devices (no billing period) usable,
 // while requiring every billed device to be active and within its paid period.
func deviceBillingEntitled(status string, periodEnd sql.NullTime, now time.Time) bool {
	return status == "active" && (!periodEnd.Valid || periodEnd.Time.After(now))
}

func validProtocolMode(mode string) bool {
	switch mode {
	case "legacy", "srtp", "srtp-wrap", "srtp-wrap-a", "srtp-wrap-s", "csqtt":
		return true
	default:
		return false
	}
}

func (in ClientConfigRequest) validate() error {
	if !clientConfigRequestUUIDPattern.MatchString(in.DeviceID) || strings.TrimSpace(in.RegionID) == "" || len(in.RegionID) > 64 ||
		!validProtocolMode(in.ProtocolMode) || len(in.IdempotencyKey) < 16 || len(in.IdempotencyKey) > 128 {
		return errors.New("invalid client configuration request")
	}
	return nil
}
