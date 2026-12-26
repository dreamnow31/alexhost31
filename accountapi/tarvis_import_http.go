package accountapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxTarvisImportRequestBytes = 1 << 20

type tarvisImportStageHTTPClient struct {
	TargetPlanID         string     `json:"target_plan_id"`
	DurationDays         int        `json:"duration_days"`
	SourceLabel          string     `json:"source_label"`
	SourceRecordSHA256   string     `json:"source_record_sha256"`
	SourceStatus         string     `json:"source_status"`
	SourceExpiresAt      *time.Time `json:"source_expires_at,omitempty"`
	TrafficBytes         int64      `json:"traffic_bytes"`
	DownloadTrafficBytes int64      `json:"download_traffic_bytes"`
	UploadTrafficBytes   int64      `json:"upload_traffic_bytes"`
	DownloadSpeedKbps    int64      `json:"download_speed_kbps"`
	UploadSpeedKbps      int64      `json:"upload_speed_kbps"`
	QuotaMode            string     `json:"quota_mode"`
	QuotaBytes           *int64     `json:"quota_bytes,omitempty"`
	DownloadQuotaBytes   *int64     `json:"download_quota_bytes,omitempty"`
	UploadQuotaBytes     *int64     `json:"upload_quota_bytes,omitempty"`
	SpeedLimitMbps       *int       `json:"speed_limit_mbps,omitempty"`
}

type tarvisImportStageHTTPRequest struct {
	TargetRegionID      string                      `json:"target_region_id"`
	IdempotencyKey      string                      `json:"idempotency_key"`
	SourceFormatVersion int                         `json:"source_format_version"`
	Clients             []tarvisImportStageHTTPClient `json:"clients"`
}

func decodeTarvisImportStageBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxTarvisImportRequestBytes)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request must contain one JSON object")
	}
	return nil
}

func (a *API) adminStageTarvisImport(w http.ResponseWriter, r *http.Request) {
	token, ok := a.requireAdminRequest(w, r)
	if !ok {
		return
	}
	store, ok := a.store.(interface {
		StageTarvisImport(string, TarvisImportStageRequest) (TarvisImportOperation, error)
	})
	if !ok {
		writeError(w, http.StatusNotImplemented, "TARVIS import staging requires PostgreSQL storage")
		return
	}

	var input tarvisImportStageHTTPRequest
	if err := decodeTarvisImportStageBody(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid TARVIS import request")
		return
	}
	input.TargetRegionID = strings.TrimSpace(input.TargetRegionID)
	if input.TargetRegionID == "" || len(input.TargetRegionID) > 64 ||
		len(input.Clients) == 0 || len(input.Clients) > 500 {
		writeError(w, http.StatusBadRequest, "invalid TARVIS import request")
		return
	}

	request := TarvisImportStageRequest{
		TargetRegionID: input.TargetRegionID,
		IdempotencyKey: input.IdempotencyKey,
		SourceFormatVersion: input.SourceFormatVersion,
		Clients: make([]TarvisImportStageClient, 0, len(input.Clients)),
	}
	for _, client := range input.Clients {
		digest, err := hex.DecodeString(client.SourceRecordSHA256)
		if err != nil || len(digest) != sha256.Size {
			writeError(w, http.StatusBadRequest, "invalid TARVIS source-record digest")
			return
		}
		var sourceDigest [32]byte
		copy(sourceDigest[:], digest)
		quotaMode := client.QuotaMode
		if quotaMode == "" {
			quotaMode = "total"
		}
		request.Clients = append(request.Clients, TarvisImportStageClient{
			TargetPlanID: client.TargetPlanID,
			DurationDays: client.DurationDays,
			SourceLabel: client.SourceLabel,
			SourceRecordSHA256: sourceDigest,
			SourceStatus: client.SourceStatus,
			SourceExpiresAt: client.SourceExpiresAt,
			TrafficBytes: client.TrafficBytes,
			DownloadTrafficBytes: client.DownloadTrafficBytes,
			UploadTrafficBytes: client.UploadTrafficBytes,
			DownloadSpeedKbps: client.DownloadSpeedKbps,
			UploadSpeedKbps: client.UploadSpeedKbps,
			QuotaMode: quotaMode,
			QuotaBytes: client.QuotaBytes,
			DownloadQuotaBytes: client.DownloadQuotaBytes,
			UploadQuotaBytes: client.UploadQuotaBytes,
			SpeedLimitMbps: client.SpeedLimitMbps,
		})
	}

	// Compute the idempotency digest from normalized allowlisted fields on the
	// server; never trust a caller-supplied digest for a different payload.
	canonicalPayload := struct {
		TargetRegionID string
		SourceFormatVersion int
		Clients []TarvisImportStageClient
	}{
		TargetRegionID: request.TargetRegionID,
		SourceFormatVersion: request.SourceFormatVersion,
		Clients: request.Clients,
	}
	canonical, err := json.Marshal(canonicalPayload)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid TARVIS import request")
		return
	}
	request.RequestSHA256 = sha256.Sum256(canonical)

	operation, err := store.StageTarvisImport(token, request)
	if err != nil {
		switch {
		case errors.Is(err, ErrTarvisImportIdempotencyConflict):
			writeError(w, http.StatusConflict, "idempotency key already used for a different TARVIS import")
		case errors.Is(err, ErrTarvisImportRegionUnavailable):
			writeError(w, http.StatusUnprocessableEntity, "target VPN region is unavailable")
		case errors.Is(err, ErrTarvisImportPlanUnavailable):
			writeError(w, http.StatusUnprocessableEntity, "target tariff is unavailable")
		case errors.Is(err, ErrInvalidAccountSession):
			writeError(w, http.StatusUnauthorized, "administrator session expired or revoked")
		case strings.Contains(strings.ToLower(err.Error()), "invalid"),
			strings.Contains(strings.ToLower(err.Error()), "unsupported"):
			writeError(w, http.StatusBadRequest, "invalid TARVIS import metadata")
		default:
			writeError(w, http.StatusInternalServerError, "could not stage TARVIS import")
		}
		return
	}
	writeJSON(w, http.StatusCreated, operation)
}
