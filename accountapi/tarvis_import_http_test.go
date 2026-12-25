package accountapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type tarvisStageHTTPTestStore struct {
	AccountStore
	adminAllowed bool
	adminErr error
	stageResult TarvisImportOperation
	stageErr error
	gotToken string
	gotRequest TarvisImportStageRequest
	stageCalls int
	statusResult TarvisImportOperationStatus
	statusErr error
	gotStatusToken string
	gotOperationID string
	statusCalls int
	regionsResult []AdminImportRegion
	regionsErr error
	regionsCalls int
}

func (s *tarvisStageHTTPTestStore) IsAdminSession(string) (bool, error) {
	return s.adminAllowed, s.adminErr
}

func (s *tarvisStageHTTPTestStore) StageTarvisImport(token string, request TarvisImportStageRequest) (TarvisImportOperation, error) {
	s.stageCalls++
	s.gotToken = token
	s.gotRequest = request
	return s.stageResult, s.stageErr
}

func (s *tarvisStageHTTPTestStore) GetTarvisImportOperation(token, operationID string) (TarvisImportOperationStatus, error) {
	s.statusCalls++
	s.gotStatusToken = token
	s.gotOperationID = operationID
	return s.statusResult, s.statusErr
}

func (s *tarvisStageHTTPTestStore) ListAdminImportRegions(string) ([]AdminImportRegion, error) {
	s.regionsCalls++
	return s.regionsResult, s.regionsErr
}

func tarvisStageTestHandler(store *tarvisStageHTTPTestStore) http.Handler {
	return NewHTTPHandler(store)
}

func tarvisInt64Pointer(value int64) *int64 { return &value }
func tarvisIntPointer(value int) *int { return &value }

func TestAdminStageTarvisImportRequiresAdminSession(t *testing.T) {
	store := &tarvisStageHTTPTestStore{}
	handler := tarvisStageTestHandler(store)

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader("{}")))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d, want 401", unauthorized.Code)
	}
	if store.stageCalls != 0 {
		t.Fatal("staging was called without authentication")
	}

	store.adminAllowed = false
	forbiddenReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader("{}"))
	forbiddenReq.Header.Set("Authorization", "Bearer client-token")
	forbidden := httptest.NewRecorder()
	handler.ServeHTTP(forbidden, forbiddenReq)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("client role status=%d, want 403", forbidden.Code)
	}
	if store.stageCalls != 0 {
		t.Fatal("staging was called for a non-admin session")
	}
}

func TestAdminStageTarvisImportHashesCanonicalRequestAndStoresAllowlistedMetadata(t *testing.T) {
	expires := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	sourceDigest := strings.Repeat("ab", 32)
	body := `{
		"target_region_id":"de-1",
		"idempotency_key":"tarvis-import-0001",
		"source_format_version":4,
		"clients":[{
			"source_record_sha256":"` + sourceDigest + `",
			"source_label":"Imported test client",
			"source_status":"active",
			"source_expires_at":"2027-01-02T03:04:05Z",
			"traffic_bytes":1234,
			"download_traffic_bytes":700,
			"upload_traffic_bytes":534,
			"quota_mode":"split",
			"download_quota_bytes":2000,
			"upload_quota_bytes":3000,
			"speed_limit_mbps":25,
			"download_speed_kbps":512,
			"upload_speed_kbps":256
		}]
	}`
	store := &tarvisStageHTTPTestStore{
		adminAllowed: true,
		stageResult: TarvisImportOperation{
			OperationID: "11111111-1111-4111-8111-111111111111",
			TargetRegionID: "de-1",
			State: TarvisImportStaged,
			ClientCount: 1,
		},
	}
	handler := tarvisStageTestHandler(store)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer admin-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if store.stageCalls != 1 || store.gotToken != "admin-token" {
		t.Fatalf("stage calls=%d token=%q", store.stageCalls, store.gotToken)
	}
	canonical, err := json.Marshal(tarvisImportStageHTTPRequest{
		TargetRegionID: "de-1",
		IdempotencyKey: "tarvis-import-0001",
		SourceFormatVersion: 4,
		Clients: []tarvisImportStageHTTPClient{{
			SourceRecordSHA256: sourceDigest,
			SourceLabel: "Imported test client",
			SourceStatus: "active",
			SourceExpiresAt: &expires,
			TrafficBytes: 1234,
			DownloadTrafficBytes: 700,
			UploadTrafficBytes: 534,
			QuotaMode: "split",
			DownloadQuotaBytes: tarvisInt64Pointer(2000),
			UploadQuotaBytes: tarvisInt64Pointer(3000),
			SpeedLimitMbps: tarvisIntPointer(25),
			DownloadSpeedKbps: 512,
			UploadSpeedKbps: 256,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantDigest := sha256.Sum256(canonical)
	if store.gotRequest.RequestSHA256 != wantDigest {
		t.Fatal("request digest was not computed from the canonical request")
	}
	if store.gotRequest.TargetRegionID != "de-1" || store.gotRequest.SourceFormatVersion != 4 ||
		store.gotRequest.IdempotencyKey != "tarvis-import-0001" || len(store.gotRequest.Clients) != 1 {
		t.Fatalf("unexpected staged request: %+v", store.gotRequest)
	}
	client := store.gotRequest.Clients[0]
	if hex.EncodeToString(client.SourceRecordSHA256[:]) != sourceDigest ||
		client.SourceLabel != "Imported test client" ||
		client.SourceStatus != "active" || client.SourceExpiresAt == nil || !client.SourceExpiresAt.Equal(expires) ||
		client.TrafficBytes != 1234 || client.DownloadTrafficBytes != 700 || client.UploadTrafficBytes != 534 ||
		client.QuotaMode != "split" || client.DownloadQuotaBytes == nil || *client.DownloadQuotaBytes != 2000 ||
		client.UploadQuotaBytes == nil || *client.UploadQuotaBytes != 3000 ||
		client.SpeedLimitMbps == nil || *client.SpeedLimitMbps != 25 ||
		client.DownloadSpeedKbps != 512 || client.UploadSpeedKbps != 256 {
		t.Fatalf("unexpected staged client metadata: %+v", client)
	}
	if strings.Contains(rec.Body.String(), sourceDigest) {
		t.Fatal("response unexpectedly echoed source fingerprint")
	}

	// Equivalent JSON with different whitespace must retain the same idempotency digest.
	compactStore := &tarvisStageHTTPTestStore{adminAllowed: true}
	var spacedBody bytes.Buffer
	if err := json.Indent(&spacedBody, []byte(body), "", "  "); err != nil {
		t.Fatal(err)
	}
	compactReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports",
		strings.NewReader(spacedBody.String()))
	compactReq.Header.Set("Authorization", "Bearer admin-token")
	compactRec := httptest.NewRecorder()
	tarvisStageTestHandler(compactStore).ServeHTTP(compactRec, compactReq)
	if compactRec.Code != http.StatusOK {
		t.Fatalf("compact request status=%d body=%s", compactRec.Code, compactRec.Body.String())
	}
	if compactStore.gotRequest.RequestSHA256 != wantDigest {
		t.Fatal("semantically identical JSON with different whitespace produced a different digest")
	}
}

func TestAdminStageTarvisImportRejectsMalformedAndSecretBearingPayloads(t *testing.T) {
	store := &tarvisStageHTTPTestStore{adminAllowed: true}
	handler := tarvisStageTestHandler(store)
	bodies := []string{
		`{"target_region_id":"de-1","idempotency_key":"tarvis-import-0001","source_format_version":4,"clients":[],"password":"legacy-secret"}`,
		`{"target_region_id":"de-1","idempotency_key":"tarvis-import-0001","source_format_version":4,"clients":[],"unexpected":true}`,
		`{"target_region_id":"de-1","idempotency_key":"tarvis-import-0001","source_format_version":4,"clients":[{"source_record_sha256":"00"}]}`,
		`{"target_region_id":"de-1","idempotency_key":"tarvis-import-0001","source_format_version":4,"clients":[{"source_record_sha256":"` + strings.Repeat("00", 32) + `"}]}`,
		`{"target_region_id":"de-1","idempotency_key":"tarvis-import-0001","source_format_version":4,"clients":[]}`,
		`{} {}`,
	}
	for _, body := range bodies {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body=%s status=%d, want 400; response=%s", body, rec.Code, rec.Body.String())
		}
	}
	if store.stageCalls != 0 {
		t.Fatalf("staging called %d times for invalid payloads", store.stageCalls)
	}
}

func TestAdminStageTarvisImportMapsStorageErrors(t *testing.T) {
	tests := []struct {
		name string
		err error
		want int
	}{
		{name: "idempotency conflict", err: ErrTarvisImportIdempotencyConflict, want: http.StatusConflict},
		{name: "region unavailable", err: ErrTarvisImportRegionUnavailable, want: http.StatusConflict},
		{name: "invalid session", err: errors.New("administrator session required"), want: http.StatusUnauthorized},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &tarvisStageHTTPTestStore{adminAllowed: true, stageErr: test.err}
			handler := tarvisStageTestHandler(store)
			body := `{"target_region_id":"de-1","idempotency_key":"tarvis-import-0001","source_format_version":4,"clients":[{"source_record_sha256":"` + strings.Repeat("ab", 32) + `","source_status":"active"}]}`
			req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer admin-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != test.want {
				t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), test.want)
			}
		})
	}
}

func TestAdminStageTarvisImportRejectsOversizedRequest(t *testing.T) {
	store := &tarvisStageHTTPTestStore{adminAllowed: true}
	handler := tarvisStageTestHandler(store)
	body := `{"payload":"` + strings.Repeat("x", maxTarvisStageRequestBytes) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer admin-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", rec.Code)
	}
	if store.stageCalls != 0 {
		t.Fatal("oversized request reached storage")
	}
}


func TestAdminGetTarvisImportStatusRequiresAdminAndCanonicalID(t *testing.T) {
	store := &tarvisStageHTTPTestStore{adminAllowed: false}
	handler := tarvisStageTestHandler(store)

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet,
		"/api/v1/admin/tarvis-imports/11111111-1111-4111-8111-111111111111", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d, want 401", unauthorized.Code)
	}

	forbiddenReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/admin/tarvis-imports/11111111-1111-4111-8111-111111111111", nil)
	forbiddenReq.Header.Set("Authorization", "Bearer client-token")
	forbidden := httptest.NewRecorder()
	handler.ServeHTTP(forbidden, forbiddenReq)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("client role status=%d, want 403", forbidden.Code)
	}

	store.adminAllowed = true
	invalidReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tarvis-imports/not-a-uuid", nil)
	invalidReq.Header.Set("Authorization", "Bearer admin-token")
	invalid := httptest.NewRecorder()
	handler.ServeHTTP(invalid, invalidReq)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid ID status=%d, want 400", invalid.Code)
	}
	if store.statusCalls != 0 {
		t.Fatal("status store was called for an unauthorized or malformed request")
	}
}

func TestAdminGetTarvisImportStatusReturnsOnlySafeStatusFields(t *testing.T) {
	const operationID = "11111111-1111-4111-8111-111111111111"
	failureCode := "region_unavailable"
	store := &tarvisStageHTTPTestStore{
		adminAllowed: true,
		statusResult: TarvisImportOperationStatus{
			TarvisImportOperation: TarvisImportOperation{
				OperationID: operationID,
				TargetRegionID: "de-1",
				State: TarvisImportCompensationRequired,
				ClientCount: 1,
			},
			FailureCode: &failureCode,
			Clients: []TarvisImportClientStatus{{
				ClientIndex: 0,
				SourceLabel: "Imported test client",
				SourceStatus: "active",
				State: "compensation_required",
				FailureCode: &failureCode,
			}},
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tarvis-imports/"+operationID, nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	rec := httptest.NewRecorder()
	tarvisStageTestHandler(store).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if store.statusCalls != 1 || store.gotStatusToken != "admin-token" || store.gotOperationID != operationID {
		t.Fatalf("unexpected store call: calls=%d token=%q id=%q", store.statusCalls, store.gotStatusToken, store.gotOperationID)
	}
	if !strings.Contains(rec.Body.String(), "region_unavailable") ||
		!strings.Contains(rec.Body.String(), "compensation_required") ||
		!strings.Contains(rec.Body.String(), "Imported test client") {
		t.Fatalf("response omitted safe operation status: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "source_record_sha256") ||
		strings.Contains(rec.Body.String(), "password") ||
		strings.Contains(rec.Body.String(), "private_key") {
		t.Fatalf("response contains a secret or source fingerprint field: %s", rec.Body.String())
	}
}

func TestAdminGetTarvisImportStatusMapsNotFoundAndStorageErrors(t *testing.T) {
	tests := []struct {
		name string
		err error
		want int
	}{
		{name: "not found", err: ErrTarvisImportOperationNotFound, want: http.StatusNotFound},
		{name: "expired session", err: errors.New("administrator session required"), want: http.StatusUnauthorized},
		{name: "storage failure", err: errors.New("database unavailable"), want: http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &tarvisStageHTTPTestStore{adminAllowed: true, statusErr: test.err}
			req := httptest.NewRequest(http.MethodGet,
				"/api/v1/admin/tarvis-imports/11111111-1111-4111-8111-111111111111", nil)
			req.Header.Set("Authorization", "Bearer admin-token")
			rec := httptest.NewRecorder()
			tarvisStageTestHandler(store).ServeHTTP(rec, req)
			if rec.Code != test.want {
				t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), test.want)
			}
		})
	}
}


func TestAdminListTarvisImportRegionsRequiresAdminAndReturnsEnabledTargets(t *testing.T) {
	store := &tarvisStageHTTPTestStore{
		adminAllowed: true,
		regionsResult: []AdminImportRegion{{
			ID: "de-1", Name: "Germany", CountryCode: "DE", City: "Frankfurt",
			Status: "online", Maintenance: false,
		}},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tarvis-import-regions", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	rec := httptest.NewRecorder()
	tarvisStageTestHandler(store).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if store.regionsCalls != 1 || !strings.Contains(rec.Body.String(), "de-1") ||
		!strings.Contains(rec.Body.String(), "Frankfurt") {
		t.Fatalf("unexpected target-region response: calls=%d body=%s", store.regionsCalls, rec.Body.String())
	}

	store.adminAllowed = false
	clientReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tarvis-import-regions", nil)
	clientReq.Header.Set("Authorization", "Bearer client-token")
	clientRec := httptest.NewRecorder()
	tarvisStageTestHandler(store).ServeHTTP(clientRec, clientReq)
	if clientRec.Code != http.StatusForbidden {
		t.Fatalf("client role status=%d, want 403", clientRec.Code)
	}
	if store.regionsCalls != 1 {
		t.Fatal("region listing was called for a non-admin session")
	}
}
