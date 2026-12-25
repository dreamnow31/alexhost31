package accountapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func validRegionalTrafficSnapshot() RegionalTrafficSnapshot {
	return RegionalTrafficSnapshot{
		RemoteAccountRef: "central-account-ref",
		TrafficSessionID: "AbCdEf0123456789_-AbCd",
		CounterGeneration: 0,
		Sequence: 1,
		UploadedBytes: 100,
		DownloadedBytes: 250,
		ObservedAt: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
	}
}

func TestValidateRegionalTrafficSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 1, 0, 0, time.UTC)
	if err := validateRegionalTrafficSnapshot(validRegionalTrafficSnapshot(), now); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	cases := []struct {
		name string
		mutate func(*RegionalTrafficSnapshot)
	}{
		{"empty account ref", func(s *RegionalTrafficSnapshot) { s.RemoteAccountRef = " " }},
		{"oversized account ref", func(s *RegionalTrafficSnapshot) { s.RemoteAccountRef = strings.Repeat("a", 161) }},
		{"malformed session id", func(s *RegionalTrafficSnapshot) { s.TrafficSessionID = "short" }},
		{"negative generation", func(s *RegionalTrafficSnapshot) { s.CounterGeneration = -1 }},
		{"zero sequence", func(s *RegionalTrafficSnapshot) { s.Sequence = 0 }},
		{"negative upload", func(s *RegionalTrafficSnapshot) { s.UploadedBytes = -1 }},
		{"negative download", func(s *RegionalTrafficSnapshot) { s.DownloadedBytes = -1 }},
		{"missing observed time", func(s *RegionalTrafficSnapshot) { s.ObservedAt = time.Time{} }},
		{"future observed time", func(s *RegionalTrafficSnapshot) { s.ObservedAt = now.Add(6*time.Minute) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := validRegionalTrafficSnapshot()
			tc.mutate(&snapshot)
			if err := validateRegionalTrafficSnapshot(snapshot, now); !errors.Is(err, ErrRegionalTrafficInvalid) {
				t.Fatalf("validation error=%v, want ErrRegionalTrafficInvalid", err)
			}
		})
	}
}

func TestRegionalTrafficDigestBindsEveryIdentityAndCounterField(t *testing.T) {
	base := validRegionalTrafficSnapshot()
	want, err := regionalTrafficDigest("de-frankfurt", base)
	if err != nil { t.Fatal(err) }
	cases := []struct {
		name string
		mutate func(*RegionalTrafficSnapshot)
		region string
	}{
		{"region", func(*RegionalTrafficSnapshot) {}, "nl-amsterdam"},
		{"account", func(s *RegionalTrafficSnapshot) { s.RemoteAccountRef += "-other" }, "de-frankfurt"},
		{"session", func(s *RegionalTrafficSnapshot) { s.TrafficSessionID += "x" }, "de-frankfurt"},
		{"generation", func(s *RegionalTrafficSnapshot) { s.CounterGeneration++ }, "de-frankfurt"},
		{"sequence", func(s *RegionalTrafficSnapshot) { s.Sequence++ }, "de-frankfurt"},
		{"upload", func(s *RegionalTrafficSnapshot) { s.UploadedBytes++ }, "de-frankfurt"},
		{"download", func(s *RegionalTrafficSnapshot) { s.DownloadedBytes++ }, "de-frankfurt"},
		{"observed_at", func(s *RegionalTrafficSnapshot) { s.ObservedAt = s.ObservedAt.Add(time.Second) }, "de-frankfurt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := base
			tc.mutate(&snapshot)
			got, err := regionalTrafficDigest(tc.region, snapshot)
			if err != nil { t.Fatal(err) }
			if got == want { t.Fatal("digest did not bind changed field") }
		})
	}
}

type regionalTrafficHTTPStore struct {
	AccountStore
	result RegionalTrafficSnapshotResult
	err error
	called bool
	token string
	regionID string
	snapshot RegionalTrafficSnapshot
}

func (s *regionalTrafficHTTPStore) RecordRegionalTrafficSnapshot(_ context.Context, regionID, token string, in RegionalTrafficSnapshot) (RegionalTrafficSnapshotResult, error) {
	s.called = true
	s.regionID, s.token, s.snapshot = regionID, token, in
	if err := validateRegionalTrafficSnapshot(in, time.Now().UTC()); err != nil { return RegionalTrafficSnapshotResult{}, err }
	return s.result, s.err
}

func TestRegionalTrafficSnapshotHTTPRequiresRegionBearerToken(t *testing.T) {
	_, base := testAPI(t)
	store := &regionalTrafficHTTPStore{AccountStore: base}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/regions/de-frankfurt/traffic-snapshots", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
	if store.called { t.Fatal("unauthenticated request reached store") }
}

func TestRegionalTrafficSnapshotHTTPAcceptsAuthenticatedSnapshot(t *testing.T) {
	_, base := testAPI(t)
	store := &regionalTrafficHTTPStore{AccountStore: base, result: RegionalTrafficSnapshotResult{Accepted:true, Sequence:7}}
	handler := NewHTTPHandler(store)
	snapshot := validRegionalTrafficSnapshot()
	snapshot.Sequence = 7
	body := `{"remote_account_ref":"central-account-ref","traffic_session_id":"AbCdEf0123456789_-AbCd","counter_generation":0,"sequence":7,"uploaded_bytes":100,"downloaded_bytes":250,"observed_at":"2026-12-24T10:00:00Z"}`
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/regions/de-frankfurt/traffic-snapshots", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("t", 40))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
	if !store.called || store.regionID != "de-frankfurt" || store.token != strings.Repeat("t",40) || store.snapshot.Sequence != 7 {
		t.Fatalf("store did not receive expected authenticated snapshot: %+v", store)
	}
	if !strings.Contains(rec.Body.String(), `"accepted":true`) { t.Fatalf("missing accepted result: %s", rec.Body.String()) }
}

func TestRegionalTrafficSnapshotHTTPMapsReplayConflictAndBindingErrors(t *testing.T) {
	_, base := testAPI(t)
	cases := []struct{name string; err error; status int}{
		{"unauthorized",ErrRegionalTrafficUnauthorized,http.StatusUnauthorized},
		{"missing binding",ErrRegionalTrafficBinding,http.StatusNotFound},
		{"conflict",ErrRegionalTrafficConflict,http.StatusConflict},
		{"bad payload",ErrRegionalTrafficInvalid,http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T) {
			store := &regionalTrafficHTTPStore{AccountStore:base,err:tc.err}
			handler := NewHTTPHandler(store)
			body := `{"remote_account_ref":"central-account-ref","traffic_session_id":"AbCdEf0123456789_-AbCd","counter_generation":0,"sequence":1,"uploaded_bytes":100,"downloaded_bytes":250,"observed_at":"2026-12-24T10:00:00Z"}`
			req := httptest.NewRequest(http.MethodPost,"/internal/v1/regions/de-frankfurt/traffic-snapshots",strings.NewReader(body))
			req.Header.Set("Authorization","Bearer "+strings.Repeat("t",40))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec,req)
			if rec.Code!=tc.status { t.Fatalf("status=%d want=%d body=%s",rec.Code,tc.status,rec.Body.String()) }
		})
	}
}

func TestRegionalTrafficSnapshotHTTPReturnsStaleAcknowledgement(t *testing.T) {
	_, base := testAPI(t)
	store := &regionalTrafficHTTPStore{AccountStore:base,result:RegionalTrafficSnapshotResult{Accepted:true,Stale:true,Sequence:9}}
	handler := NewHTTPHandler(store)
	body := `{"remote_account_ref":"central-account-ref","traffic_session_id":"AbCdEf0123456789_-AbCd","counter_generation":0,"sequence":7,"uploaded_bytes":100,"downloaded_bytes":250,"observed_at":"2026-12-24T10:00:00Z"}`
	req := httptest.NewRequest(http.MethodPost,"/internal/v1/regions/de-frankfurt/traffic-snapshots",strings.NewReader(body))
	req.Header.Set("Authorization","Bearer "+strings.Repeat("t",40))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
	if !strings.Contains(rec.Body.String(),`"stale":true`) { t.Fatalf("stale acknowledgement missing: %s",rec.Body.String()) }
}
