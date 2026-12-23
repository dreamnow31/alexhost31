package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrDevicePaymentRequired = errors.New("additional device requires billing")
	ErrDeviceNotFound = errors.New("device not found")
)

type Device struct {
	ID string `json:"id"`
	DisplayName string `json:"display_name"`
	Platform string `json:"platform"`
	CreatedAt time.Time `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
}

type DeviceStore interface {
	ListDevices(token string) ([]Device, error)
	RegisterDevice(token, deviceKey, displayName, platform string) (Device, error)
	RevokeDevice(token, deviceID string) error
}

func validDeviceInput(deviceKey, displayName, platform string) error {
	if len(deviceKey) < 16 || len(deviceKey) > 128 { return errors.New("device_key must contain 16-128 characters") }
	if strings.TrimSpace(displayName) == "" || len(displayName) > 64 { return errors.New("display_name must contain 1-64 characters") }
	switch platform {
	case "android", "windows", "ios", "other":
	default: return errors.New("platform must be android, windows, ios or other")
	}
	return nil
}

func (s *PostgresStore) ListDevices(token string) ([]Device, error) {
	hash := sha256.Sum256([]byte(token))
	rows, err := s.db.Query(
		`SELECT d.id::text, d.display_name, d.platform, d.created_at, d.last_seen_at
		 FROM account_devices d
		 WHERE d.revoked_at IS NULL AND EXISTS (
		   SELECT 1 FROM account_sessions s JOIN accounts a ON a.id=s.account_id
		   WHERE s.account_id=d.account_id AND s.token_hash=$1
		     AND s.revoked_at IS NULL AND s.expires_at>now() AND a.is_active=TRUE
		 )
		 ORDER BY d.created_at ASC`, hash[:])
	if err != nil { return nil, fmt.Errorf("list account devices: %w", err) }
	defer rows.Close()
	result := make([]Device, 0)
	for rows.Next() {
		var d Device
		var lastSeen sql.NullTime
		if err := rows.Scan(&d.ID, &d.DisplayName, &d.Platform, &d.CreatedAt, &lastSeen); err != nil { return nil, fmt.Errorf("read account device: %w", err) }
		if lastSeen.Valid { d.LastSeenAt = &lastSeen.Time }
		result = append(result, d)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate account devices: %w", err) }
	return result, nil
}

func (s *PostgresStore) RegisterDevice(token, deviceKey, displayName, platform string) (Device, error) {
	if err := validDeviceInput(deviceKey, displayName, platform); err != nil { return Device{}, err }
	sessionHash := sha256.Sum256([]byte(token))
	deviceHash := sha256.Sum256([]byte(deviceKey))
	tx, err := s.db.Begin()
	if err != nil { return Device{}, fmt.Errorf("begin device registration: %w", err) }
	defer tx.Rollback()

	var accountID string
	err = tx.QueryRow(
		`SELECT a.id::text FROM account_sessions s JOIN accounts a ON a.id=s.account_id
		 WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now()
		   AND a.is_active=TRUE FOR UPDATE OF a`, sessionHash[:]).Scan(&accountID)
	if err != nil { return Device{}, errors.New("invalid or expired session") }

	var existing Device
	var lastSeen, revokedAt sql.NullTime
	err = tx.QueryRow(
		`SELECT id::text, display_name, platform, created_at, last_seen_at, revoked_at
		 FROM account_devices WHERE account_id=$1::uuid AND device_key_hash=$2`,
		accountID, deviceHash[:]).Scan(&existing.ID, &existing.DisplayName, &existing.Platform, &existing.CreatedAt, &lastSeen, &revokedAt)
	if err == nil && !revokedAt.Valid {
		if _, err := tx.Exec(`UPDATE account_devices SET display_name=$1, platform=$2, last_seen_at=now() WHERE id=$3::uuid`,
			strings.TrimSpace(displayName), platform, existing.ID); err != nil { return Device{}, fmt.Errorf("refresh existing device: %w", err) }
		existing.DisplayName, existing.Platform = strings.TrimSpace(displayName), platform
		now := time.Now().UTC(); existing.LastSeenAt = &now
		if err := tx.Commit(); err != nil { return Device{}, fmt.Errorf("commit device refresh: %w", err) }
		return existing, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) { return Device{}, fmt.Errorf("check existing device: %w", err) }

	var activeCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL`, accountID).Scan(&activeCount); err != nil {
		return Device{}, fmt.Errorf("count active devices: %w", err)
	}
	// Until the 20 RUB/month billing transaction is implemented, a sixth active
	// device is blocked rather than silently activated without payment.
	if activeCount >= 5 { return Device{}, ErrDevicePaymentRequired }

	if err == nil && revokedAt.Valid {
		err = tx.QueryRow(
			`UPDATE account_devices SET display_name=$1, platform=$2, last_seen_at=now(), revoked_at=NULL
			 WHERE id=$3::uuid
			 RETURNING id::text, display_name, platform, created_at, last_seen_at`,
			strings.TrimSpace(displayName), platform, existing.ID,
		).Scan(&existing.ID, &existing.DisplayName, &existing.Platform, &existing.CreatedAt, &lastSeen)
		if err != nil { return Device{}, fmt.Errorf("reactivate account device: %w", err) }
	} else {
		id, err := newUUID()
		if err != nil { return Device{}, err }
		err = tx.QueryRow(
			`INSERT INTO account_devices (id, account_id, device_key_hash, display_name, platform, last_seen_at)
			 VALUES ($1::uuid, $2::uuid, $3, $4, $5, now())
			 RETURNING id::text, display_name, platform, created_at, last_seen_at`,
			id, accountID, deviceHash[:], strings.TrimSpace(displayName), platform,
		).Scan(&existing.ID, &existing.DisplayName, &existing.Platform, &existing.CreatedAt, &lastSeen)
		if err != nil { return Device{}, fmt.Errorf("create account device: %w", err) }
	}
	if lastSeen.Valid { existing.LastSeenAt = &lastSeen.Time }
	if err := tx.Commit(); err != nil { return Device{}, fmt.Errorf("commit device registration: %w", err) }
	return existing, nil
}

func (s *PostgresStore) RevokeDevice(token, deviceID string) error {
	sessionHash := sha256.Sum256([]byte(token))
	result, err := s.db.Exec(
		`UPDATE account_devices d SET revoked_at=now()
		 FROM account_sessions s JOIN accounts a ON a.id=s.account_id
		 WHERE d.account_id=s.account_id AND d.id=$1::uuid AND s.token_hash=$2
		   AND s.revoked_at IS NULL AND s.expires_at>now() AND a.is_active=TRUE
		   AND d.revoked_at IS NULL`, deviceID, sessionHash[:])
	if err != nil { return fmt.Errorf("revoke account device: %w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return fmt.Errorf("check revoked device: %w", err) }
	if affected != 1 { return ErrDeviceNotFound }
	return nil
}
