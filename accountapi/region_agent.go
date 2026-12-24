package accountapi

import (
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
	ErrRegionAgentUnauthorized = errors.New("region agent is not authorized")
	ErrNoRegionSpeedPolicy = errors.New("no pending region speed policy")
	ErrRegionSpeedPolicyNotFound = errors.New("region speed policy event not found")
	ErrRegionSpeedPolicyLeaseLost = errors.New("region speed policy lease is no longer valid")
	regionAgentErrorCodePattern = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
)

type RegionSpeedPolicyEvent struct {
	EventID string `json:"event_id"`
	OperationID string `json:"operation_id"`
	AccountID string `json:"account_id"`
	DeviceIDs []string `json:"device_ids"`
	SpeedMbps float64 `json:"speed_mbps"`
	Revision int64 `json:"revision"`
	Attempts int `json:"attempts"`
	LeaseToken string `json:"lease_token"`
}

type RegionAgentStore interface {
	AuthenticateRegionAgent(token string) (string, error)
	ClaimRegionSpeedPolicy(regionID string) (RegionSpeedPolicyEvent, error)
	AcknowledgeRegionSpeedPolicy(regionID, eventID, leaseToken string, success bool, errorCode string) error
}

func validRegionAgentID(regionID string) bool {
	if regionID == "" || len(regionID) > 64 || strings.TrimSpace(regionID) != regionID {
		return false
	}
	for _, r := range regionID {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// CreateRegionAgentCredential rotates the region's sole active credential.
// The raw token is returned exactly once; only its SHA-256 hash is persisted.
func (s *PostgresStore) CreateRegionAgentCredential(regionID string) (string, error) {
	if !validRegionAgentID(regionID) {
		return "", errors.New("invalid region ID")
	}
	token, err := randomToken(32)
	if err != nil {
		return "", fmt.Errorf("generate region agent token: %w", err)
	}
	hash := sha256.Sum256([]byte(token))
	credentialID, err := newUUID()
	if err != nil {
		return "", err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", fmt.Errorf("begin region credential rotation: %w", err)
	}
	defer tx.Rollback()

	var enabled bool
	if err := tx.QueryRow("SELECT is_enabled FROM regions WHERE id = $1 FOR UPDATE", regionID).Scan(&enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("region not found")
		}
		return "", fmt.Errorf("load region: %w", err)
	}
	if !enabled {
		return "", errors.New("cannot issue a credential for a disabled region")
	}
	if _, err := tx.Exec("UPDATE region_agent_credentials SET revoked_at = now() WHERE region_id = $1 AND revoked_at IS NULL", regionID); err != nil {
		return "", fmt.Errorf("revoke previous region agent credentials: %w", err)
	}
	if _, err := tx.Exec("INSERT INTO region_agent_credentials(id, region_id, token_hash) VALUES($1::uuid, $2, $3)", credentialID, regionID, hash[:]); err != nil {
		return "", fmt.Errorf("store region agent credential: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit region credential rotation: %w", err)
	}
	return token, nil
}

func (s *PostgresStore) AuthenticateRegionAgent(token string) (string, error) {
	if len(token) < 32 || len(token) > 128 {
		return "", ErrRegionAgentUnauthorized
	}
	hash := sha256.Sum256([]byte(token))
	var regionID string
	err := s.db.QueryRow(`
		UPDATE region_agent_credentials c
		   SET last_used_at = now()
		  FROM regions r
		 WHERE c.region_id = r.id
		   AND c.token_hash = $1
		   AND c.revoked_at IS NULL
		   AND r.is_enabled = TRUE
		RETURNING c.region_id
	`, hash[:]).Scan(&regionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRegionAgentUnauthorized
	}
	if err != nil {
		return "", fmt.Errorf("authenticate region agent: %w", err)
	}
	return regionID, nil
}

func (s *PostgresStore) ClaimRegionSpeedPolicy(regionID string) (RegionSpeedPolicyEvent, error) {
	if !validRegionAgentID(regionID) {
		return RegionSpeedPolicyEvent{}, errors.New("invalid region ID")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return RegionSpeedPolicyEvent{}, fmt.Errorf("begin region policy claim: %w", err)
	}
	defer tx.Rollback()

	var event RegionSpeedPolicyEvent
	var deviceIDsJSON []byte
	err = tx.QueryRow(`
		WITH candidate AS (
			SELECT o.id
			  FROM region_speed_policy_outbox o
			  JOIN regions r ON r.id = o.region_id AND r.is_enabled = TRUE
			 WHERE o.region_id = $1
			   AND (
			       (o.status = 'pending' AND o.next_attempt_at <= now())
			       OR (o.status = 'claimed' AND o.lease_expires_at <= now())
			   )
			   AND NOT EXISTS (
			       SELECT 1
			         FROM region_speed_policy_outbox older
			        WHERE older.region_id = o.region_id
			          AND older.account_id = o.account_id
			          AND older.revision < o.revision
			          AND older.status NOT IN ('applied', 'failed')
			   )
			 ORDER BY o.next_attempt_at, o.created_at, o.id
			 LIMIT 1
			 FOR UPDATE OF o SKIP LOCKED
		)
		UPDATE region_speed_policy_outbox o
		   SET status = 'claimed',
		       attempts = o.attempts + 1,
		       lease_token = gen_random_uuid(),
		       lease_expires_at = now() + interval '60 seconds',
		       updated_at = now()
		  FROM candidate c
		 WHERE o.id = c.id
		RETURNING o.id::text, o.operation_id::text, o.account_id::text,
		          o.device_ids, o.speed_mbps::double precision,
		          o.revision, o.attempts, o.lease_token::text
	`, regionID).Scan(
		&event.EventID,
		&event.OperationID,
		&event.AccountID,
		&deviceIDsJSON,
		&event.SpeedMbps,
		&event.Revision,
		&event.Attempts,
		&event.LeaseToken,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RegionSpeedPolicyEvent{}, ErrNoRegionSpeedPolicy
	}
	if err != nil {
		return RegionSpeedPolicyEvent{}, fmt.Errorf("claim region speed policy: %w", err)
	}
	if err := json.Unmarshal(deviceIDsJSON, &event.DeviceIDs); err != nil {
		return RegionSpeedPolicyEvent{}, fmt.Errorf("decode region speed policy device IDs: %w", err)
	}
	if !isCanonicalUUID(event.EventID) || !isCanonicalUUID(event.OperationID) ||
		!isCanonicalUUID(event.AccountID) || !isCanonicalUUID(event.LeaseToken) ||
		len(event.DeviceIDs) == 0 {
		return RegionSpeedPolicyEvent{}, errors.New("region speed policy event contains invalid identifiers")
	}
	for _, deviceID := range event.DeviceIDs {
		if !isCanonicalUUID(deviceID) {
			return RegionSpeedPolicyEvent{}, errors.New("region speed policy event contains an invalid device ID")
		}
	}
	if err := tx.Commit(); err != nil {
		return RegionSpeedPolicyEvent{}, fmt.Errorf("commit region speed policy claim: %w", err)
	}
	return event, nil
}

func (s *PostgresStore) AcknowledgeRegionSpeedPolicy(regionID, eventID, leaseToken string, success bool, errorCode string) error {
	if !validRegionAgentID(regionID) || !isCanonicalUUID(eventID) || !isCanonicalUUID(leaseToken) {
		return errors.New("invalid region speed policy acknowledgement identifiers")
	}
	if !success {
		if !regionAgentErrorCodePattern.MatchString(errorCode) {
			return errors.New("invalid region agent error code")
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin region speed policy acknowledgement: %w", err)
	}
	defer tx.Rollback()

	var status string
	var attempts int
	var currentLease sql.NullString
	err = tx.QueryRow(`
		SELECT status, attempts, lease_token::text
		  FROM region_speed_policy_outbox
		 WHERE id = $1::uuid AND region_id = $2
		 FOR UPDATE
	`, eventID, regionID).Scan(&status, &attempts, &currentLease)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRegionSpeedPolicyNotFound
	}
	if err != nil {
		return fmt.Errorf("load region speed policy acknowledgement: %w", err)
	}
	if status == "applied" && success {
		return tx.Commit()
	}
	if status != "claimed" || !currentLease.Valid || currentLease.String != leaseToken {
		return ErrRegionSpeedPolicyLeaseLost
	}

	if success {
		_, err = tx.Exec(`
			UPDATE region_speed_policy_outbox
			   SET status = 'applied', lease_token = NULL, lease_expires_at = NULL,
			       last_error_code = NULL, applied_at = now(), updated_at = now()
			 WHERE id = $1::uuid AND region_id = $2 AND lease_token = $3::uuid
		`, eventID, regionID, leaseToken)
	} else {
		nextStatus := "pending"
		if attempts >= 20 {
			nextStatus = "failed"
		}
		_, err = tx.Exec(`
			UPDATE region_speed_policy_outbox
			   SET status = $4, lease_token = NULL, lease_expires_at = NULL,
			       next_attempt_at = CASE WHEN $4 = 'pending'
			           THEN now() + make_interval(secs => LEAST(300, (1 << LEAST(attempts, 8))))
			           ELSE next_attempt_at END,
			       last_error_code = $5, updated_at = now()
			 WHERE id = $1::uuid AND region_id = $2 AND lease_token = $3::uuid
		`, eventID, regionID, leaseToken, nextStatus, errorCode)
	}
	if err != nil {
		return fmt.Errorf("update region speed policy acknowledgement: %w", err)
	}
	return tx.Commit()
}
