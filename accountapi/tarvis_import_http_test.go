package accountapi

import (
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)

type tarvisImportHTTPTestStore struct {
    AccountStore
    allowed bool
    stageErr error
    token string
    request TarvisImportStageRequest
    operation TarvisImportOperation
}

func (s *tarvisImportHTTPTestStore) IsAdminSession(string) (bool, error) { return s.allowed, nil }
func (s *tarvisImportHTTPTestStore) ListAdminRegions(string) (AccountLocations, error) {
	return s.regions, nil
}

func (s *tarvisImportHTTPTestStore) StageTarvisImport(token string, request TarvisImportStageRequest) (TarvisImportOperation, error) {
    s.token = token
    s.request = request
    return s.operation, s.stageErr
}

func TestAdminTarvisImportStagingRequiresAdminAndUsesServerDigest(t *testing.T) {
    _, base := testAPI(t)
    store := &tarvisImportHTTPTestStore{AccountStore: base, allowed: true, operation: TarvisImportOperation{
        OperationID: "8a6e2df8-0a22-4b2c-ae73-2c7d74b9e2b3", TargetRegionID: "de-frankfurt", State: TarvisImportStaged, ClientCount: 1,
    }}
    handler := NewHTTPHandler(store)
    unauthorized := httptest.NewRecorder()
    handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader("{}")))
    if unauthorized.Code != http.StatusUnauthorized { t.Fatalf("missing bearer status=%d, want 401", unauthorized.Code) }
    req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader("{\"target_region_id\":\"de-frankfurt\",\"idempotency_key\":\"tarvis-http-test-0001\",\"source_format_version\":4,\"clients\":[{\"target_plan_id\":\"tarvis-basic\",\"duration_days\":30,\"source_record_sha256\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"source_label\":\"client-a\",\"source_status\":\"active\",\"download_speed_kbps\":100,\"upload_speed_kbps\":200,\"traffic_bytes\":1024,\"download_traffic_bytes\":700,\"upload_traffic_bytes\":324,\"quota_mode\":\"split\",\"download_quota_bytes\":4096,\"upload_quota_bytes\":2048,\"speed_limit_mbps\":25}]}"))
    req.Header.Set("Authorization", "Bearer admin-session-token")
    rec := httptest.NewRecorder()
    handler.ServeHTTP(rec, req)
    if rec.Code != http.StatusCreated { t.Fatalf("stage status=%d body=%s", rec.Code, rec.Body.String()) }
    if store.token != "admin-session-token" { t.Fatalf("store received token %q", store.token) }
    if store.request.TargetRegionID != "de-frankfurt" || store.request.SourceFormatVersion != 4 || len(store.request.Clients) != 1 ||
		store.request.Clients[0].TargetPlanID != "tarvis-basic" || store.request.Clients[0].DurationDays != 30 ||
		store.request.Clients[0].SourceLabel != "client-a" || store.request.Clients[0].DownloadSpeedKbps != 100 ||
		store.request.Clients[0].UploadSpeedKbps != 200 { t.Fatalf("unexpected staged request: %+v", store.request) }
    if store.request.Clients[0].DownloadQuotaBytes == nil || *store.request.Clients[0].DownloadQuotaBytes != 4096 { t.Fatalf("split quota lost: %+v", store.request.Clients[0]) }
    if store.request.RequestSHA256 == ([32]byte{}) { t.Fatal("server did not compute a request digest") }
    var response TarvisImportOperation
    if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil { t.Fatal(err) }
    if response.OperationID != store.operation.OperationID || response.State != TarvisImportStaged { t.Fatalf("unexpected response: %+v", response) }
}

func TestAdminTarvisImportStagingRejectsMalformedDigestAndUnknownFields(t *testing.T) {
    _, base := testAPI(t)
    store := &tarvisImportHTTPTestStore{AccountStore: base, allowed: true}
    handler := NewHTTPHandler(store)
    cases := map[string]string{
        "bad digest": "{\"target_region_id\":\"de\",\"idempotency_key\":\"tarvis-http-test-0002\",\"source_format_version\":4,\"clients\":[{\"target_plan_id\":\"tarvis-basic\",\"duration_days\":30,\"source_record_sha256\":\"not-a-digest\",\"source_label\":\"client-a\",\"source_status\":\"active\",\"download_speed_kbps\":100,\"upload_speed_kbps\":200}]}",
        "unknown field": "{\"target_region_id\":\"de\",\"idempotency_key\":\"tarvis-http-test-0003\",\"source_format_version\":4,\"clients\":[],\"backup_password\":\"must-not-be-accepted\"}",
    }
    for name, body := range cases {
        t.Run(name, func(t *testing.T) {
            req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(body))
            req.Header.Set("Authorization", "Bearer admin-session-token")
            rec := httptest.NewRecorder()
            handler.ServeHTTP(rec, req)
            if rec.Code != http.StatusBadRequest { t.Fatalf("status=%d body=%s, want 400", rec.Code, rec.Body.String()) }
        })
    }
}

func TestAdminTarvisImportStagingRejectsOversizedRequest(t *testing.T) {
	_, base := testAPI(t)
	store := &tarvisImportHTTPTestStore{AccountStore: base, allowed: true}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(strings.Repeat(" ", maxTarvisImportRequestBytes+1)))
	req.Header.Set("Authorization", "Bearer admin-session-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
}

func TestAdminTarvisImportStagingMapsIdempotencyConflict(t *testing.T) {
    _, base := testAPI(t)
    store := &tarvisImportHTTPTestStore{AccountStore: base, allowed: true, stageErr: ErrTarvisImportIdempotencyConflict}
    handler := NewHTTPHandler(store)
    req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader("{\"target_region_id\":\"de\",\"idempotency_key\":\"tarvis-http-test-0004\",\"source_format_version\":4,\"clients\":[{\"target_plan_id\":\"tarvis-basic\",\"duration_days\":30,\"source_record_sha256\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"source_label\":\"client-a\",\"source_status\":\"active\",\"download_speed_kbps\":100,\"upload_speed_kbps\":200}]}"))
    req.Header.Set("Authorization", "Bearer admin-session-token")
    rec := httptest.NewRecorder()
    handler.ServeHTTP(rec, req)
    if rec.Code != http.StatusConflict { t.Fatalf("status=%d body=%s, want 409", rec.Code, rec.Body.String()) }
}
func TestAdminRegionListingRequiresAdminAndReturnsAvailableTargets(t *testing.T) {
	_, base := testAPI(t)
	store := &tarvisImportHTTPTestStore{
		AccountStore: base,
		allowed: true,
		regions: AccountLocations{Locations: []Location{{ID: "de-frankfurt", Name: "Frankfurt", CountryCode: "DE", City: "Frankfurt", Status: "active"}}},
	}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/regions", nil)
	req.Header.Set("Authorization", "Bearer admin-session-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "de-frankfurt") {
		t.Fatalf("region response omitted target: %s", rec.Body.String())
	}
}

func TestAdminTarvisImportStagingRejectsDuplicateSourceRecordDigests(t *testing.T) {
	_, base := testAPI(t)
	store := &tarvisImportHTTPTestStore{AccountStore: base, allowed: true}
	handler := NewHTTPHandler(store)
	body := `{"target_region_id":"de","idempotency_key":"tarvis-http-duplicate-01","source_format_version":4,"clients":[{"target_plan_id":"tarvis-basic","duration_days":30,"source_label":"one","source_record_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","source_status":"active"},{"target_plan_id":"tarvis-basic","duration_days":30,"source_label":"two","source_record_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","source_status":"active"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tarvis-imports", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer admin-session-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
}

