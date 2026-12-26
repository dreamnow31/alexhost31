package accountapi

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

var (
	ErrTarvisImportIdempotencyConflict = errors.New("TARVIS import idempotency key already used with different request")
	ErrTarvisImportOperationNotFound   = errors.New("TARVIS import operation not found")
	ErrTarvisImportRegionUnavailable   = errors.New("TARVIS import target region unavailable")
	ErrTarvisImportPlanUnavailable     = errors.New("TARVIS import target plan unavailable")
)

type TarvisImportStageClient struct {
	TargetPlanID         string
	DurationDays         int
	SourceLabel          string
	SourceRecordSHA256   [32]byte
	SourceStatus         string
	SourceExpiresAt      *time.Time
	TrafficBytes         int64
	DownloadTrafficBytes int64
	UploadTrafficBytes   int64
	DownloadSpeedKbps    int64
	UploadSpeedKbps      int64
	QuotaMode            string
	QuotaBytes           *int64
	DownloadQuotaBytes   *int64
	UploadQuotaBytes     *int64
	SpeedLimitMbps       *int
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
func validateTarvisImportStageRequest(request TarvisImportStageRequest) error {
	if strings.TrimSpace(request.TargetRegionID) == "" || len(request.TargetRegionID) > 64 {
		return errors.New("invalid TARVIS target region")
	}
	if !validTarvisIdempotencyKey(request.IdempotencyKey) {
		return errors.New("invalid TARVIS idempotency key")
	}
	var zeroRequestDigest [32]byte
	if subtle.ConstantTimeCompare(request.RequestSHA256[:], zeroRequestDigest[:]) == 1 {
		return errors.New("invalid TARVIS request digest")
	}
	if request.SourceFormatVersion < 2 || request.SourceFormatVersion > 4 {
		return errors.New("unsupported TARVIS source format version")
	}
	if len(request.Clients) == 0 || len(request.Clients) > 500 {
		return errors.New("TARVIS import must contain 1-500 clients")
	}
	var zeroSourceDigest [32]byte
	seenSourceDigests := make(map[[32]byte]struct{}, len(request.Clients))
	maxCounter := (int64(1) << 61) - 1
	const maxQuota int64 = 1_000_000_000_000_000
	maxExpiry := time.Unix(253_402_300_799, 0).UTC()
	for i, client := range request.Clients {
		if subtle.ConstantTimeCompare(client.SourceRecordSHA256[:], zeroSourceDigest[:]) == 1 {
			return fmt.Errorf("invalid TARVIS source-record digest at client %d", i)
		}
		if _, exists := seenSourceDigests[client.SourceRecordSHA256]; exists {
			return fmt.Errorf("duplicate TARVIS source-record digest at client %d", i)
		}
		seenSourceDigests[client.SourceRecordSHA256] = struct{}{}
		if client.TargetPlanID != strings.TrimSpace(client.TargetPlanID) || len(client.TargetPlanID) < 2 || len(client.TargetPlanID) > 64 {
			return fmt.Errorf("invalid TARVIS target plan at client %d", i)
		}
		for _, character := range client.TargetPlanID {
			if !(character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-' || character == '_') {
				return fmt.Errorf("invalid TARVIS target plan at client %d", i)
			}
		}
		if client.DurationDays < 1 || client.DurationDays > 3650 {
			return fmt.Errorf("invalid TARVIS subscription duration at client %d", i)
		}
		if len(client.SourceLabel) > 80 || strings.IndexFunc(client.SourceLabel, unicode.IsControl) >= 0 {
			return fmt.Errorf("invalid TARVIS source label at client %d", i)
		}
		if client.DownloadSpeedKbps < 0 || client.DownloadSpeedKbps > 10_000_000 ||
			client.UploadSpeedKbps < 0 || client.UploadSpeedKbps > 10_000_000 {
			return fmt.Errorf("invalid TARVIS directional speed at client %d", i)
		}
		if client.SourceStatus != "active" && client.SourceStatus != "expired" && client.SourceStatus != "disabled" {
			return fmt.Errorf("invalid TARVIS source status at client %d", i)
		}
		if client.SourceExpiresAt != nil &&
			(client.SourceExpiresAt.Before(time.Unix(0, 0)) || client.SourceExpiresAt.After(maxExpiry)) {
			return fmt.Errorf("invalid TARVIS expiry at client %d", i)
		}
		quotaMode := client.QuotaMode
		if quotaMode == "" {
			quotaMode = "total"
		}
		if quotaMode != "total" && quotaMode != "split" {
			return fmt.Errorf("invalid TARVIS quota mode at client %d", i)
		}
		invalidQuotaShape := (quotaMode == "total" &&
			(client.DownloadQuotaBytes != nil || client.UploadQuotaBytes != nil)) ||
			(quotaMode == "split" && client.QuotaBytes != nil)
		if client.TrafficBytes < 0 || client.TrafficBytes > maxCounter ||
			client.DownloadTrafficBytes < 0 || client.DownloadTrafficBytes > maxCounter ||
			client.UploadTrafficBytes < 0 || client.UploadTrafficBytes > maxCounter ||
			(client.QuotaBytes != nil && (*client.QuotaBytes < 0 || *client.QuotaBytes > maxQuota)) ||
			(client.DownloadQuotaBytes != nil && (*client.DownloadQuotaBytes < 0 || *client.DownloadQuotaBytes > maxQuota)) ||
			(client.UploadQuotaBytes != nil && (*client.UploadQuotaBytes < 0 || *client.UploadQuotaBytes > maxQuota)) ||
			invalidQuotaShape ||
			(client.SpeedLimitMbps != nil && (*client.SpeedLimitMbps < 0 || *client.SpeedLimitMbps > 100000)) {
			return fmt.Errorf("invalid TARVIS counters or limits at client %d", i)
		}
	}
	return nil
}

func (s *PostgresStore) StageTarvisImport(token string, request TarvisImportStageRequest) (TarvisImportOperation, error) {
	if err := validateTarvisImportStageRequest(request); err != nil {
		return TarvisImportOperation{}, err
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

	var regionEnabled, regionMaintenance bool
	err = tx.QueryRow("SELECT is_enabled, maintenance FROM regions WHERE id=$1 FOR SHARE", request.TargetRegionID).Scan(&regionEnabled, &regionMaintenance)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!regionEnabled || regionMaintenance)) {
		return TarvisImportOperation{}, ErrTarvisImportRegionUnavailable
	}
	if err != nil {
		return TarvisImportOperation{}, fmt.Errorf("validate TARVIS target region: %w", err)
	}

	checkedPlans := make(map[string]bool)
	for _, client := range request.Clients {
		if checkedPlans[client.TargetPlanID] {
			continue
		}
		var planActive bool
		err = tx.QueryRow("SELECT is_active FROM plans WHERE id=$1 FOR SHARE", client.TargetPlanID).Scan(&planActive)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !planActive) {
			return TarvisImportOperation{}, ErrTarvisImportPlanUnavailable
		}
		if err != nil {
			return TarvisImportOperation{}, fmt.Errorf("validate TARVIS target plan: %w", err)
		}
		checkedPlans[client.TargetPlanID] = true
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
				operation_id, client_index, target_plan_id, duration_days, source_label,
				source_record_sha256, source_status, source_expires_at,
				source_traffic_bytes, source_download_traffic_bytes, source_upload_traffic_bytes,
				source_download_speed_kbps, source_upload_speed_kbps,
				source_quota_mode, source_quota_bytes, source_download_quota_bytes,
				source_upload_quota_bytes, source_speed_limit_mbps, state
			) VALUES($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,'staged')
		`, operationID, index, client.TargetPlanID, client.DurationDays, client.SourceLabel,
			client.SourceRecordSHA256[:], client.SourceStatus, client.SourceExpiresAt, client.TrafficBytes,
			client.DownloadTrafficBytes, client.UploadTrafficBytes, client.DownloadSpeedKbps, client.UploadSpeedKbps,
			quotaMode, client.QuotaBytes, client.DownloadQuotaBytes, client.UploadQuotaBytes, client.SpeedLimitMbps)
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
