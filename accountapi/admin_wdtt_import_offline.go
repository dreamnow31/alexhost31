package accountapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"math"
	"sort"
	"strconv"
	"strings"

	"wg-turn-client/wdttimport"
)

var wdttOfflineNamespacePattern = regexp.MustCompile("^offline-[0-9a-f]{32}$")

type WDTTOfflineImportRecord struct {
	User      wdttimport.PreviewUser `json:"user"`
	Signature string                 `json:"signature"`
}

type WDTTOfflineImportCommitRequest struct {
	SourceNamespace string                    `json:"source_namespace"`
	PlanID           string                    `json:"plan_id"`
	IdempotencyKey   string                    `json:"idempotency_key"`
	Records          []WDTTOfflineImportRecord `json:"records"`
}

type WDTTOfflineIdentityKeyResponse struct {
	SourceNamespace string `json:"source_namespace"`
	IdentityKey     string `json:"identity_key"`
}

func registerWDTTOfflineImportRoutes(a *API, mux *http.ServeMux) {
	mux.Handle("POST /api/v1/admin/import/wdtt/offline/identity-key",
		a.requireAdminPermission("clients.import.preview", http.HandlerFunc(a.adminWDTTOfflineIdentityKey)))
	mux.Handle("POST /api/v1/admin/import/wdtt/offline/commit",
		a.requireAdminPermission("clients.import.commit", http.HandlerFunc(a.adminCommitWDTTOfflineImport)))
}

// The key is derived server-side and returned only to an authenticated import administrator.
// It is used in memory by the Android client to HMAC source identifiers; it is never stored
// in the database, returned by public endpoints, or written to logs.
func (a *API) adminWDTTOfflineIdentityKey(w http.ResponseWriter, r *http.Request) {
	if len(a.wdttImportFingerprintKey) < 32 {
		writeError(w, http.StatusServiceUnavailable, "WDTT import fingerprint key is not configured")
		return
	}
	var in struct {
		SourceNamespace string `json:"source_namespace"`
	}
	if decodeBody(w, r, &in) != nil || !wdttOfflineNamespacePattern.MatchString(in.SourceNamespace) {
		writeError(w, http.StatusBadRequest, "a valid offline source namespace is required")
		return
	}
	if _, ok := adminIdentityFromRequest(r); !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	key := deriveWDTTOfflineIdentityKey(a.wdttImportFingerprintKey, in.SourceNamespace)
	defer clear(key)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, WDTTOfflineIdentityKeyResponse{
		SourceNamespace: in.SourceNamespace,
		IdentityKey:     hex.EncodeToString(key),
	})
}

func deriveWDTTOfflineIdentityKey(master []byte, namespace string) []byte {
	mac := hmac.New(sha256.New, master)
	_, _ = mac.Write([]byte("alexhost31-wdtt-offline-identity-v1\x00"))
	_, _ = mac.Write([]byte(namespace))
	return mac.Sum(nil)
}

func signWDTTOfflineImportRecord(key []byte, namespace string, user wdttimport.PreviewUser) string {
	mac := hmac.New(sha256.New, key)
	payload := wdttOfflineRecordSignaturePayload(namespace, user)
	defer clear(payload)
	_, _ = mac.Write(payload)
	sum := mac.Sum(nil)
	defer clear(sum)
	return hex.EncodeToString(sum)
}

func wdttOfflineRecordSignaturePayload(namespace string, user wdttimport.PreviewUser) []byte {
	fields := []string{
		namespace,
		user.SourceKey,
		user.Username,
		user.DisplayName,
		strconv.FormatBool(user.Active),
		strconv.FormatBool(user.ActiveKnown),
		strconv.FormatBool(user.ExpiryNeedsReview),
		strconv.Itoa(user.BoundDevices),
		strconv.Itoa(user.BillableDevices),
		strconv.FormatInt(user.ExtraDeviceMonthlyKopecks, 10),
		strconv.Itoa(user.SourceDeviceLimit),
		strconv.Itoa(user.TargetDeviceLimit),
		strconv.FormatInt(user.QuotaBytes, 10),
		strconv.FormatInt(user.TrafficUsedBytes, 10),
		strconv.FormatBool(user.TrafficUsedKnown),
		user.TrafficUsedLabel,
		strconv.FormatUint(math.Float64bits(user.MaxDownMbps), 16),
		strconv.FormatUint(math.Float64bits(user.MaxUpMbps), 16),
		strconv.FormatBool(user.RequiresPasswordReset),
		strconv.FormatBool(user.Duplicate),
		strconv.FormatBool(user.Importable),
	}
	if user.ExpiresAt == nil {
		fields = append(fields, "")
	} else {
		fields = append(fields, strconv.FormatInt(user.ExpiresAt.UTC().Unix(), 10))
	}
	deviceIDs := append([]string(nil), user.DeviceIDs...)
	sort.Strings(deviceIDs)
	fields = append(fields, strconv.Itoa(len(deviceIDs)))
	fields = append(fields, deviceIDs...)
	var payload []byte
	for _, field := range fields {
		encoded := []byte(field)
		payload = strconv.AppendInt(payload, int64(len(encoded)), 10)
		payload = append(payload, ':')
		payload = append(payload, encoded...)
	}
	return payload
}

func verifyWDTTOfflineImportRecord(key []byte, namespace string, record WDTTOfflineImportRecord) bool {
	if !wdttFingerprintPattern.MatchString(record.User.SourceKey) ||
		!wdttFingerprintPattern.MatchString(record.Signature) ||
		!strings.HasPrefix(record.User.Username, "wdtt_") ||
		record.User.Username != "wdtt_"+record.User.SourceKey[:20] {
		return false
	}
	expected, err := hex.DecodeString(signWDTTOfflineImportRecord(key, namespace, record.User))
	if err != nil {
		return false
	}
	defer clear(expected)
	provided, err := hex.DecodeString(record.Signature)
	if err != nil {
		return false
	}
	defer clear(provided)
	return hmac.Equal(expected, provided)
}

func validateWDTTOfflineImportCommit(in WDTTOfflineImportCommitRequest) error {
	if !wdttOfflineNamespacePattern.MatchString(in.SourceNamespace) ||
		!planIDPattern.MatchString(in.PlanID) ||
		!wdttIdempotencyPattern.MatchString(in.IdempotencyKey) ||
		len(in.Records) == 0 || len(in.Records) > 20 {
		return ErrWDTTImportSelectionInvalid
	}
	seen := make(map[string]bool, len(in.Records))
	for _, record := range in.Records {
		user := record.User
		if seen[user.SourceKey] ||
			!wdttFingerprintPattern.MatchString(user.SourceKey) ||
			!wdttFingerprintPattern.MatchString(record.Signature) ||
			user.Username != "wdtt_"+user.SourceKey[:20] ||
			!usernamePattern.MatchString(user.Username) ||
			!user.Importable || user.Duplicate || !user.Active || !user.ActiveKnown || user.ExpiryNeedsReview ||
			!user.RequiresPasswordReset || len(user.DisplayName) > 100 || len(user.TrafficUsedLabel) > 64 ||
			user.SourceDeviceLimit < 1 || user.SourceDeviceLimit > wdttimport.WDTTMaxDevices ||
			user.TargetDeviceLimit < 1 || user.TargetDeviceLimit > wdttimport.WDTTMaxDevices ||
			user.TargetDeviceLimit > user.SourceDeviceLimit ||
			user.BoundDevices < 0 || user.BoundDevices > user.TargetDeviceLimit ||
			user.BoundDevices < len(user.DeviceIDs) ||
			user.BillableDevices != max(user.BoundDevices-wdttimport.IncludedDevices, 0) ||
			user.ExtraDeviceMonthlyKopecks != int64(user.BillableDevices)*wdttimport.ExtraDeviceMonthlyKopecks ||
			user.QuotaBytes < 0 || user.QuotaBytes > 1_000_000_000_000_000 ||
			user.TrafficUsedBytes < 0 || user.TrafficUsedBytes > (1<<61)-1 ||
			len(user.DeviceIDs) > wdttimport.WDTTMaxDevices ||
			math.IsNaN(user.MaxDownMbps) || math.IsInf(user.MaxDownMbps, 0) ||
			math.IsNaN(user.MaxUpMbps) || math.IsInf(user.MaxUpMbps, 0) ||
			user.MaxDownMbps < 0 || user.MaxUpMbps < 0 ||
			user.MaxDownMbps > 10_000 || user.MaxUpMbps > 10_000 {

			return ErrWDTTImportSelectionInvalid
		}
		if user.ExpiresAt != nil && (user.ExpiresAt.Unix() < 0 || user.ExpiresAt.Unix() > 253_402_300_799) {
			return ErrWDTTImportSelectionInvalid
		}
		deviceIDs := make(map[string]bool, len(user.DeviceIDs))
		for _, deviceID := range user.DeviceIDs {
			if strings.TrimSpace(deviceID) == "" || len(deviceID) > 128 || deviceIDs[deviceID] {
				return ErrWDTTImportSelectionInvalid
			}
			deviceIDs[deviceID] = true
		}
		seen[user.SourceKey] = true
	}
	return nil
}

func (a *API) adminCommitWDTTOfflineImport(w http.ResponseWriter, r *http.Request) {
	if len(a.wdttImportFingerprintKey) < 32 {
		writeError(w, http.StatusServiceUnavailable, "WDTT import fingerprint key is not configured")
		return
	}
	committer, ok := a.store.(WDTTImportCommitter)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "transactional WDTT import requires PostgreSQL storage")
		return
	}
	var in WDTTOfflineImportCommitRequest
	if decodeBody(w, r, &in) != nil || validateWDTTOfflineImportCommit(in) != nil {
		writeError(w, http.StatusBadRequest, "invalid offline WDTT import selection or commit settings")
		return
	}
	key := deriveWDTTOfflineIdentityKey(a.wdttImportFingerprintKey, in.SourceNamespace)
	defer clear(key)
	chosen := make([]wdttimport.PreviewUser, 0, len(in.Records))
	for _, record := range in.Records {
		if !verifyWDTTOfflineImportRecord(key, in.SourceNamespace, record) {
			writeError(w, http.StatusBadRequest, "offline WDTT source identity verification failed")
			return
		}
		chosen = append(chosen, record.User)
	}
	actor, ok := adminIdentityFromRequest(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "administrator authentication required")
		return
	}
	result, err := committer.ImportWDTTAccounts(
		r.Context(), in.SourceNamespace, in.PlanID, in.IdempotencyKey,
		actor, adminRequestID(r), chosen,
	)
	switch {
	case err == nil:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusCreated, result)
	case errors.Is(err, ErrWDTTImportAlreadyCommitted), errors.Is(err, ErrWDTTImportSourceAlreadyImported):
		writeError(w, http.StatusConflict, "this offline WDTT source or import batch has already been imported")
	case errors.Is(err, ErrWDTTImportPlanInvalid):
		writeError(w, http.StatusConflict, "selected plan is unavailable or cannot support the imported device limits and tariff")
	case errors.Is(err, ErrWDTTImportSelectionInvalid):
		writeError(w, http.StatusBadRequest, "selected offline WDTT accounts are invalid or require review")
	default:
		writeError(w, http.StatusInternalServerError, "offline WDTT import transaction failed; no accounts were committed")
	}
}

