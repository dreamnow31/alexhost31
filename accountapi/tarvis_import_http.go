package accountapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxTarvisStageRequestBytes = 1 << 20

type tarvisImportStageHTTPClient struct {
	SourceRecordSHA256   string     `json:"source_record_sha256"`
	SourceLabel          string     `json:"source_label"`
	SourceStatus         string     `json:"source_status"`
	SourceExpiresAt      *time.Time `json:"source_expires_at"`
	TrafficBytes         int64      `json:"traffic_bytes"`
	DownloadTrafficBytes int64      `json:"download_traffic_bytes"`
	UploadTrafficBytes   int64      `json:"upload_traffic_bytes"`
	QuotaMode            string     `json:"quota_mode"`
	QuotaBytes           *int64     `json:"quota_bytes"`
	DownloadQuotaBytes   *int64     `json:"download_quota_bytes"`
	UploadQuotaBytes     *int64     `json:"upload_quota_bytes"`
	SpeedLimitMbps       *int       `json:"speed_limit_mbps"`
	DownloadSpeedKbps    int64      `json:"download_speed_kbps"`
	UploadSpeedKbps      int64      `json:"upload_speed_kbps"`
}

type tarvisImportStageHTTPRequest struct {
	TargetRegionID      string                       `json:"target_region_id"`
	IdempotencyKey      string                       `json:"idempotency_key"`
	SourceFormatVersion int                          `json:"source_format_version"`
	Clients             []tarvisImportStageHTTPClient `json:"clients"`
}

// adminStageTarvisImport stores only bounded, allowlisted metadata. It does not
// create accounts, charge balances, contact region agents, or provision VPN peers.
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

	r.Body = http.MaxBytesReader(w, r.Body, maxTarvisStageRequestBytes)
	defer r.Body.Close()
	raw, err := io.ReadAll(r.Body)
	if err != nil || len(raw) == 0 {
		writeError(w, http.StatusBadRequest, "invalid TARVIS import request")
		return
	}
	var in tarvisImportStageHTTPRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid TARVIS import request")
		return
	}
	var trailing any
	if err = decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request must contain one JSON object")
		return
	}
	if len(in.Clients) == 0 || len(in.Clients) > 500 {
		writeError(w, http.StatusBadRequest, "TARVIS import must contain 1-500 clients")
		return
	}

	clients := make([]TarvisImportStageClient, 0, len(in.Clients))
	for _, client := range in.Clients {
		digest, decodeErr := hex.DecodeString(client.SourceRecordSHA256)
		if decodeErr != nil || len(digest) != 32 {
			writeError(w, http.StatusBadRequest, "invalid source record digest")
			return
		}
		var sourceDigest [32]byte
		copy(sourceDigest[:], digest)
		var zeroDigest [32]byte
		if sourceDigest == zeroDigest {
			writeError(w, http.StatusBadRequest, "invalid source record digest")
			return
		}
		clients = append(clients, TarvisImportStageClient{
			SourceRecordSHA256: sourceDigest,
			SourceLabel: client.SourceLabel,
			SourceStatus: client.SourceStatus,
			SourceExpiresAt: client.SourceExpiresAt,
			TrafficBytes: client.TrafficBytes,
			DownloadTrafficBytes: client.DownloadTrafficBytes,
			UploadTrafficBytes: client.UploadTrafficBytes,
			QuotaMode: client.QuotaMode,
			QuotaBytes: client.QuotaBytes,
			DownloadQuotaBytes: client.DownloadQuotaBytes,
			UploadQuotaBytes: client.UploadQuotaBytes,
			SpeedLimitMbps: client.SpeedLimitMbps,
			DownloadSpeedKbps: client.DownloadSpeedKbps,
			UploadSpeedKbps: client.UploadSpeedKbps,
		})
	}

	canonicalRequest, err := json.Marshal(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid TARVIS import request")
		return
	}
	requestDigest := sha256.Sum256(canonicalRequest)
	operation, err := store.StageTarvisImport(token, TarvisImportStageRequest{
		TargetRegionID: in.TargetRegionID,
		IdempotencyKey: in.IdempotencyKey,
		RequestSHA256: requestDigest,
		SourceFormatVersion: in.SourceFormatVersion,
		Clients: clients,
	})
	switch {
	case errors.Is(err, ErrTarvisImportIdempotencyConflict):
		writeError(w, http.StatusConflict, "idempotency key already used with a different request")
		return
	case errors.Is(err, ErrTarvisImportRegionUnavailable):
		writeError(w, http.StatusConflict, "target region is unavailable")
		return
	case errors.Is(err, ErrInvalidAccountSession) || (err != nil && err.Error() == "administrator session required"):
		writeError(w, http.StatusUnauthorized, "administrator session expired or revoked")
		return
	case err != nil:
		message := err.Error()
		if strings.HasPrefix(message, "invalid TARVIS") ||
			strings.HasPrefix(message, "unsupported TARVIS") ||
			strings.Contains(message, "TARVIS import must contain") {
			writeError(w, http.StatusBadRequest, message)
		} else {
			writeError(w, http.StatusInternalServerError, "could not stage TARVIS import")
		}
		return
	}
	writeJSON(w, http.StatusOK, operation)
}


// adminGetTarvisImportStatus is a read-only endpoint for recovery visibility.
// It exposes operation state and safe failure codes, never source fingerprints or secrets.
func (a *API) adminGetTarvisImportStatus(w http.ResponseWriter, r *http.Request) {
	token, ok := a.requireAdminRequest(w, r)
	if !ok {
		return
	}
	operationID := r.PathValue("operationID")
	if !isCanonicalUUID(operationID) {
		writeError(w, http.StatusBadRequest, "invalid TARVIS operation ID")
		return
	}
	store, ok := a.store.(interface {
		GetTarvisImportOperation(string, string) (TarvisImportOperationStatus, error)
	})
	if !ok {
		writeError(w, http.StatusNotImplemented, "TARVIS import status requires PostgreSQL storage")
		return
	}
	result, err := store.GetTarvisImportOperation(token, operationID)
	switch {
	case errors.Is(err, ErrTarvisImportOperationNotFound):
		writeError(w, http.StatusNotFound, "TARVIS import operation not found")
		return
	case err != nil && err.Error() == "administrator session required":
		writeError(w, http.StatusUnauthorized, "administrator session expired or revoked")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not load TARVIS import status")
		return
	}
	writeJSON(w, http.StatusOK, result)
}


func (a *API) adminListTarvisImportRegions(w http.ResponseWriter, r *http.Request) {
	token, ok := a.requireAdminRequest(w, r)
	if !ok {
		return
	}
	store, ok := a.store.(interface {
		ListAdminImportRegions(string) ([]AdminImportRegion, error)
	})
	if !ok {
		writeError(w, http.StatusNotImplemented, "TARVIS target regions require PostgreSQL storage")
		return
	}
	regions, err := store.ListAdminImportRegions(token)
	if err != nil {
		if err.Error() == "administrator session required" {
			writeError(w, http.StatusUnauthorized, "administrator session expired or revoked")
		} else {
			writeError(w, http.StatusInternalServerError, "could not list TARVIS target regions")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"regions": regions})
}
