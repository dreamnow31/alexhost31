package accountapi

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrTarvisImportIdempotencyConflict = errors.New("TARVIS import idempotency key already used with different request")
	ErrTarvisImportOperationNotFound   = errors.New("TARVIS import operation not found")
	ErrTarvisImportRegionUnavailable   = errors.New("TARVIS import target region unavailable")
)

type TarvisImportStageClient struct {
	SourceRecordSHA256   [32]byte
	SourceLabel          string
	SourceStatus         string
	SourceExpiresAt      *time.Time
	TrafficBytes         int64
	DownloadTrafficBytes int64
	UploadTrafficBytes   int64
	QuotaMode            string
	QuotaBytes           *int64
	DownloadQuotaBytes   *int64
	UploadQuotaBytes     *int64
	SpeedLimitMbps       *int
	DownloadSpeedKbps    int64
	UploadSpeedKbps      int64
}

type TarvisImportStageRequest struct {
	TargetRegionID     string
	IdempotencyKey     string
	RequestSHA256      [32]byte
	SourceFormatVersion int
	Clients            []TarvisImportStageClient
}

type TarvisImportOperation struct {
	OperationID string                    `json:"operation_id"`
	TargetRegionID string                 `json:"target_region_id"`
	State       TarvisImportOperationState `json:"state"`
	ClientCount int                       `json:"client_count"`
	CreatedAt   time.Time                 `json:"created_at"`
	UpdatedAt   time.Time                 `json:"updated_at"`
	CompletedAt *time.Time                `json:"completed_at,omitempty"`
}

// StageTarvisImport atomically records only validated, allowlisted metadata.
// It never stores backup bytes, passwords, private keys or generated credentials.
// Replays with the same administrator-scoped idempotency key and digest return
// the original operation; a different digest is a conflict.
func (s *PostgresStore) StageTarvisImport(token string, request TarvisImportStageRequest) (TarvisImportOperation, error) {
	if strings.TrimSpace(request.TargetRegionID) == "" || len(request.TargetRegionID) > 64 {
		return TarvisImportOperation{}, errors.New("invalid TARVIS target region")
	}
	if !validTarvisIdempotencyKey(request.IdempotencyKey) {
		return TarvisImportOperation{}, errors.New("invalid TARVIS idempotency key")
	}
	var zeroRequestDigest [32]byte
	if subtle.ConstantTimeCompare(request.RequestSHA256[:], zeroRequestDigest[:]) == 1 {
		return TarvisImportOperation{}, errors.New("invalid TARVIS request digest")
	}
	if request.SourceFormatVersion < 2 || request.SourceFormatVersion > 4 {
		return TarvisImportOperation{}, errors.New("unsupported TARVIS source format version")
	}
	if len(request.Clients) == 0 || len(request.Clients) > 500 {
		return TarvisImportOperation{}, errors.New("TARVIS import must contain 1-500 clients")
	}
	for i, client := range request.Clients {
		if client.SourceStatus != "active" && client.SourceStatus != "expired" && client.SourceStatus != "disabled" {
			return TarvisImportOperation{}, fmt.Errorf("invalid TARVIS source status at client %d", i)
		}
		quotaMode := client.QuotaMode
		if quotaMode == "" {
			quotaMode = "total"
		}
		if quotaMode != "total" && quotaMode != "split" {
			return TarvisImportOperation{}, fmt.Errorf("invalid TARVIS quota mode at client %d", i)
		}
		invalidQuotaShape := (quotaMode == "total" &&
			(client.DownloadQuotaBytes != nil || client.UploadQuotaBytes != nil)) ||
			(quotaMode == "split" && client.QuotaBytes != nil)
		if utf8.RuneCountInString(client.SourceLabel) > 80 ||
			strings.IndexFunc(client.SourceLabel, unicode.IsControl) >= 0 ||
			client.TrafficBytes < 0 || client.DownloadTrafficBytes < 0 || client.UploadTrafficBytes < 0 ||
			client.DownloadSpeedKbps < 0 || client.DownloadSpeedKbps > 10_000_000 ||
			client.UploadSpeedKbps < 0 || client.UploadSpeedKbps > 10_000_000 ||
			(client.QuotaBytes != nil && *client.QuotaBytes < 0) ||
			(client.DownloadQuotaBytes != nil && *client.DownloadQuotaBytes < 0) ||
			(client.UploadQuotaBytes != nil && *client.UploadQuotaBytes < 0) || invalidQuotaShape ||
			(client.SpeedLimitMbps != nil && (*client.SpeedLimitMbps < 0 || *client.SpeedLimitMbps > 100000)) {
			return TarvisImportOperation{}, fmt.Errorf("invalid TARVIS counters or limits at client %d", i)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return TarvisImportOperation{}, fmt.Errorf("begin TARVIS staging transaction: %w", err)
	}
	defer tx.Rollback()

	actorID, err := adminActorID(tx, token)
	if err != nil {
		return TarvisImportOperation{}, err
	}

	var existing TarvisImportOperation
	var existingDigest []byte
	err = tx.QueryRow(`
		SELECT operation_id::text, target_region_id, state, client_count, created_at, updated_at, completed_at, request_sha256
		FROM tarvis_import_operations
		WHERE admin_actor_id=$1::uuid AND idempotency_key=$2
		FOR UPDATE
	`, actorID, request.IdempotencyKey).Scan(
		&existing.OperationID, &existing.TargetRegionID, &existing.State, &existing.ClientCount,
		&existing.CreatedAt, &existing.UpdatedAt, &existing.CompletedAt, &existingDigest,
	)
	if err == nil {
		if len(existingDigest) != len(request.RequestSHA256) ||
			subtle.ConstantTimeCompare(existingDigest, request.RequestSHA256[:]) != 1 {
			return TarvisImportOperation{}, ErrTarvisImportIdempotencyConflict
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return TarvisImportOperation{}, fmt.Errorf("check TARVIS idempotency key: %w", err)
	}

	var regionEnabled bool
	err = tx.QueryRow("SELECT is_enabled AND NOT maintenance AND status <> 'offline' FROM regions WHERE id=$1 FOR SHARE", request.TargetRegionID).Scan(&regionEnabled)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !regionEnabled) {
		return TarvisImportOperation{}, ErrTarvisImportRegionUnavailable
	}
	if err != nil {
		return TarvisImportOperation{}, fmt.Errorf("validate TARVIS target region: %w", err)
	}

	operationID, err := newUUID()
	if err != nil {
		return TarvisImportOperation{}, err
	}
	var insertedOperationID string
	err = tx.QueryRow(`
		INSERT INTO tarvis_import_operations(
			operation_id, admin_actor_id, target_region_id, idempotency_key, request_sha256,
			source_format_version, state, client_count
		) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,'staged',$7)
		ON CONFLICT (admin_actor_id, idempotency_key) DO NOTHING
		RETURNING operation_id::text
	`, operationID, actorID, request.TargetRegionID, request.IdempotencyKey,
		request.RequestSHA256[:], request.SourceFormatVersion, len(request.Clients)).Scan(&insertedOperationID)
	if errors.Is(err, sql.ErrNoRows) {
		// Another request won the unique-key race. ON CONFLICT waits for its
		// transaction; this statement then reads the committed winner.
		err = tx.QueryRow(`
			SELECT operation_id::text, target_region_id, state, client_count,
			       created_at, updated_at, completed_at, request_sha256
			FROM tarvis_import_operations
			WHERE admin_actor_id=$1::uuid AND idempotency_key=$2
			FOR UPDATE
		`, actorID, request.IdempotencyKey).Scan(
			&existing.OperationID, &existing.TargetRegionID, &existing.State, &existing.ClientCount,
			&existing.CreatedAt, &existing.UpdatedAt, &existing.CompletedAt, &existingDigest,
		)
		if err != nil {
			return TarvisImportOperation{}, fmt.Errorf("load concurrent TARVIS idempotency winner: %w", err)
		}
		if len(existingDigest) != len(request.RequestSHA256) ||
			subtle.ConstantTimeCompare(existingDigest, request.RequestSHA256[:]) != 1 {
			return TarvisImportOperation{}, ErrTarvisImportIdempotencyConflict
		}
		return existing, nil
	}
	if err != nil {
		return TarvisImportOperation{}, fmt.Errorf("insert TARVIS import operation: %w", err)
	}
	operationID = insertedOperationID

	for index, client := range request.Clients {
		quotaMode := client.QuotaMode
		if quotaMode == "" {
			quotaMode = "total"
		}
		_, err = tx.Exec(`
			INSERT INTO tarvis_import_clients(
				operation_id, client_index, source_record_sha256, source_label, source_status, source_expires_at,
				source_traffic_bytes, source_download_traffic_bytes, source_upload_traffic_bytes,
				source_quota_mode, source_quota_bytes, source_download_quota_bytes,
				source_upload_quota_bytes, source_speed_limit_mbps, source_download_speed_kbps,
				source_upload_speed_kbps, state
			) VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,'staged')
		`, operationID, index, client.SourceRecordSHA256[:], client.SourceLabel, client.SourceStatus, client.SourceExpiresAt,
			client.TrafficBytes, client.DownloadTrafficBytes, client.UploadTrafficBytes,
			quotaMode, client.QuotaBytes, client.DownloadQuotaBytes, client.UploadQuotaBytes,
			client.SpeedLimitMbps, client.DownloadSpeedKbps, client.UploadSpeedKbps)
		if err != nil {
			return TarvisImportOperation{}, fmt.Errorf("stage TARVIS client %d: %w", index, err)
		}
	}

	if err = writeAdminAudit(tx, actorID, "", "tarvis_import.staged", map[string]any{
		"operation_id": operationID, "target_region_id": request.TargetRegionID,
		"client_count": len(request.Clients), "source_format_version": request.SourceFormatVersion,
	}); err != nil {
		return TarvisImportOperation{}, err
	}
	if err = tx.Commit(); err != nil {
		return TarvisImportOperation{}, fmt.Errorf("commit TARVIS import staging: %w", err)
	}

	now := time.Now().UTC()
	return TarvisImportOperation{
		OperationID: operationID, TargetRegionID: request.TargetRegionID,
		State: TarvisImportStaged, ClientCount: len(request.Clients), CreatedAt: now, UpdatedAt: now,
	}, nil
}

// TransitionTarvisImportOperation performs a role-checked, row-locked state
// transition and audit write in one transaction. It performs no provisioning.
func (s *PostgresStore) TransitionTarvisImportOperation(token, operationID string, next TarvisImportOperationState, failureCode string) (TarvisImportOperation, error) {
	if !isCanonicalUUID(operationID) || !validTarvisImportState(next) {
		return TarvisImportOperation{}, errors.New("invalid TARVIS operation ID or state")
	}
	if !validTarvisFailureCode(failureCode) {
		return TarvisImportOperation{}, errors.New("invalid TARVIS failure code")
	}
	if failureCode != "" && next != TarvisImportCompensationRequired &&
		next != TarvisImportRolledBack && next != TarvisImportFailed {
		return TarvisImportOperation{}, errors.New("TARVIS failure code is not valid for this state")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return TarvisImportOperation{}, fmt.Errorf("begin TARVIS transition: %w", err)
	}
	defer tx.Rollback()
	actorID, err := adminActorID(tx, token)
	if err != nil {
		return TarvisImportOperation{}, err
	}
	var operation TarvisImportOperation
	var current TarvisImportOperationState
	err = tx.QueryRow(`
		SELECT operation_id::text,target_region_id,state,client_count,created_at,updated_at,completed_at
		FROM tarvis_import_operations WHERE operation_id=$1::uuid FOR UPDATE
	`, operationID).Scan(&operation.OperationID, &operation.TargetRegionID, &current,
		&operation.ClientCount, &operation.CreatedAt, &operation.UpdatedAt, &operation.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return TarvisImportOperation{}, ErrTarvisImportOperationNotFound
	}
	if err != nil {
		return TarvisImportOperation{}, fmt.Errorf("load TARVIS operation: %w", err)
	}
	if !validTarvisImportTransition(current, next) {
		return TarvisImportOperation{}, fmt.Errorf("TARVIS state transition %q to %q is not allowed", current, next)
	}
	if current != next {
		_, err = tx.Exec(`
			UPDATE tarvis_import_operations
			SET state=$2, failure_code=NULLIF($3,''), updated_at=now(),
			    completed_at=CASE WHEN $2 IN ('completed','rolled_back','failed') THEN now() ELSE NULL END
			WHERE operation_id=$1::uuid
		`, operationID, string(next), failureCode)
		if err != nil {
			return TarvisImportOperation{}, fmt.Errorf("update TARVIS operation state: %w", err)
		}
		if err = writeAdminAudit(tx, actorID, "", "tarvis_import.state_changed", map[string]any{
			"operation_id": operationID, "from": current, "to": next, "failure_code": failureCode,
		}); err != nil {
			return TarvisImportOperation{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return TarvisImportOperation{}, fmt.Errorf("commit TARVIS state transition: %w", err)
	}
	operation.State = next
	if current != next {
		operation.UpdatedAt = time.Now().UTC()
		if next == TarvisImportCompleted || next == TarvisImportRolledBack || next == TarvisImportFailed {
			completed := operation.UpdatedAt
			operation.CompletedAt = &completed
		}
	}
	return operation, nil
}

 
// Idempotency keys are opaque identifiers, not free-form text.
func validTarvisIdempotencyKey(value string) bool {
	if len(value) < 8 || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == ':' || ch == '-') {
			return false
		}
	}
	return true
}

// Failure codes are safe, machine-readable identifiers only.
func validTarvisFailureCode(value string) bool {
	if value == "" {
		return true
	}
	if len(value) > 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}


type TarvisImportClientStatus struct {
	ClientIndex int     `json:"client_index"`
	SourceLabel string  `json:"source_label"`
	SourceStatus string `json:"source_status"`
	State string        `json:"state"`
	FailureCode *string `json:"failure_code,omitempty"`
}

type TarvisImportOperationStatus struct {
	TarvisImportOperation
	FailureCode *string `json:"failure_code,omitempty"`
	Clients []TarvisImportClientStatus `json:"clients"`
}

// GetTarvisImportOperation returns only non-secret operation and per-client
// status fields. Source fingerprints and imported credential material are never exposed.
func (s *PostgresStore) GetTarvisImportOperation(token, operationID string) (TarvisImportOperationStatus, error) {
	if !isCanonicalUUID(operationID) {
		return TarvisImportOperationStatus{}, errors.New("invalid TARVIS operation ID")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return TarvisImportOperationStatus{}, fmt.Errorf("begin TARVIS status read: %w", err)
	}
	defer tx.Rollback()

	if _, err = adminActorID(tx, token); err != nil {
		return TarvisImportOperationStatus{}, err
	}

	var result TarvisImportOperationStatus
	var operation TarvisImportOperation
	var operationFailure sql.NullString
	err = tx.QueryRow(`
		SELECT operation_id::text, target_region_id, state, client_count,
		       created_at, updated_at, completed_at, failure_code
		FROM tarvis_import_operations
		WHERE operation_id=$1::uuid
		FOR SHARE
	`, operationID).Scan(
		&operation.OperationID, &operation.TargetRegionID, &operation.State,
		&operation.ClientCount, &operation.CreatedAt, &operation.UpdatedAt,
		&operation.CompletedAt, &operationFailure,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return TarvisImportOperationStatus{}, ErrTarvisImportOperationNotFound
	}
	if err != nil {
		return TarvisImportOperationStatus{}, fmt.Errorf("load TARVIS import status: %w", err)
	}
	if operationFailure.Valid {
		value := operationFailure.String
		result.FailureCode = &value
	}
	result.TarvisImportOperation = operation
	result.Clients = make([]TarvisImportClientStatus, 0, operation.ClientCount)

	rows, err := tx.Query(`
		SELECT client_index, source_label, source_status, state, failure_code
		FROM tarvis_import_clients
		WHERE operation_id=$1::uuid
		ORDER BY client_index
	`, operationID)
	if err != nil {
		return TarvisImportOperationStatus{}, fmt.Errorf("load TARVIS client statuses: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var client TarvisImportClientStatus
		var failure sql.NullString
		if err = rows.Scan(&client.ClientIndex, &client.SourceLabel, &client.SourceStatus, &client.State, &failure); err != nil {
			return TarvisImportOperationStatus{}, fmt.Errorf("scan TARVIS client status: %w", err)
		}
		if failure.Valid {
			value := failure.String
			client.FailureCode = &value
		}
		result.Clients = append(result.Clients, client)
	}
	if err = rows.Err(); err != nil {
		return TarvisImportOperationStatus{}, fmt.Errorf("iterate TARVIS client statuses: %w", err)
	}
	if err = rows.Close(); err != nil {
		return TarvisImportOperationStatus{}, fmt.Errorf("close TARVIS client status rows: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return TarvisImportOperationStatus{}, fmt.Errorf("commit TARVIS status read: %w", err)
	}
	return result, nil
}


type AdminImportRegion struct {
	ID string `json:"id"`
	Name string `json:"name"`
	CountryCode string `json:"country_code"`
	City string `json:"city"`
	Status string `json:"status"`
	LoadPercent *int `json:"load_percent"`
	Maintenance bool `json:"maintenance"`
}

// ListAdminImportRegions returns enabled target regions for the administrator's
// staging workflow. It performs no account or VPN-server mutation.
func (s *PostgresStore) ListAdminImportRegions(token string) ([]AdminImportRegion, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin TARVIS region list: %w", err)
	}
	defer tx.Rollback()
	if _, err = adminActorID(tx, token); err != nil {
		return nil, err
	}
	rows, err := tx.Query(`
		SELECT id, display_name, country_code, city,
		       CASE WHEN maintenance THEN 'maintenance' ELSE status END,
		       load_percent, maintenance
		FROM regions
		WHERE is_enabled = TRUE AND maintenance = FALSE AND status <> 'offline'
		ORDER BY display_name, id
	`)
	if err != nil {
		return nil, fmt.Errorf("query TARVIS target regions: %w", err)
	}
	defer rows.Close()
	result := make([]AdminImportRegion, 0)
	for rows.Next() {
		var item AdminImportRegion
		var load sql.NullInt64
		if err = rows.Scan(&item.ID, &item.Name, &item.CountryCode, &item.City,
			&item.Status, &load, &item.Maintenance); err != nil {
			return nil, fmt.Errorf("scan TARVIS target region: %w", err)
		}
		if load.Valid {
			value := int(load.Int64)
			item.LoadPercent = &value
		}
		result = append(result, item)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate TARVIS target regions: %w", err)
	}
	if err = rows.Close(); err != nil {
		return nil, fmt.Errorf("close TARVIS target region rows: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit TARVIS region list: %w", err)
	}
	return result, nil
}
