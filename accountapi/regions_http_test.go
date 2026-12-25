package accountapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type accountLocationsTestStore struct {
	AccountStore
	regions []Region
	listErr error
	listCalls int
	validationErr error
	validateCalls int
}

func (s *accountLocationsTestStore) ValidateAccountSession(token string) error {
	s.validateCalls++
	if s.validationErr != nil { return s.validationErr }
	_, err := s.AccountStore.SummaryForToken(token)
	if err != nil {
		return ErrAccountSessionInvalid
	}
	return nil
}

func (s *accountLocationsTestStore) ListRegions() ([]Region, error) {
	s.listCalls++
	return s.regions, s.listErr
}

func (s *accountLocationsTestStore) RegionForToken(string) (RegionBinding, error) {
	return RegionBinding{}, ErrRegionBindingNotFound
}

func (s *accountLocationsTestStore) RecordRegionHeartbeat(string, string, RegionHeartbeat) error {
	return errors.New("not used in account locations test")
}

func TestAccountLocationsRequiresValidSession(t *testing.T) {
	_, base := testAPI(t)
	store := &accountLocationsTestStore{AccountStore: base}
	handler := NewHTTPHandler(store)

	for _, authorization := range []string{"", "Bearer invalid-token"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("authorization %q status=%d body=%s, want 401", authorization, rec.Code, rec.Body.String())
		}
	}
	if store.listCalls != 0 {
		t.Fatalf("region catalog queried %d times before session validation", store.listCalls)
	}
}

func TestAccountLocationsMapsRegionAvailabilityForAndroid(t *testing.T) {
	_, base := testAPI(t)
	token, err := base.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil {
		t.Fatal(err)
	}
	store := &accountLocationsTestStore{
		AccountStore: base,
		regions: []Region{
			{ID: "de-frankfurt", DisplayName: "Frankfurt", CountryCode: "DE", Status: "online", Available: true, LoadPercent: 42},
			{ID: "nl-amsterdam", DisplayName: "Amsterdam", CountryCode: "NL", Status: "online", Available: false, LoadPercent: 100},
			{ID: "fi-helsinki", DisplayName: "Helsinki", CountryCode: "FI", Status: "offline", Available: false, LoadPercent: 0},
		},
	}
	handler := NewHTTPHandler(store)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}

	var payload struct {
		Locations []struct {
			ID string `json:"id"`
			Name string `json:"name"`
			CountryCode string `json:"country_code"`
			Status string `json:"status"`
			LoadPercent int `json:"load_percent"`
			Maintenance bool `json:"maintenance"`
		} `json:"locations"`
		GeneratedAt string `json:"generated_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Locations) != 3 {
		t.Fatalf("locations count=%d, want 3: %s", len(payload.Locations), rec.Body.String())
	}
	want := []struct {
		id, name, country, status string
		load int
	}{
		{"de-frankfurt", "Frankfurt", "DE", "available", 42},
		{"nl-amsterdam", "Amsterdam", "NL", "busy", 100},
		{"fi-helsinki", "Helsinki", "FI", "offline", 0},
	}
	for i, expected := range want {
		got := payload.Locations[i]
		if got.ID != expected.id || got.Name != expected.name || got.CountryCode != expected.country ||
			got.Status != expected.status || got.LoadPercent != expected.load || got.Maintenance {
			t.Errorf("location %d = %+v, want %+v", i, got, expected)
		}
	}
	if payload.GeneratedAt == "" {
		t.Fatal("generated_at is empty")
	}
	if store.listCalls != 1 {
		t.Fatalf("ListRegions calls=%d, want 1", store.listCalls)
	}
}

func TestAccountLocationsMapsCatalogFailureToServerError(t *testing.T) {
	_, base := testAPI(t)
	token, err := base.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil {
		t.Fatal(err)
	}
	store := &accountLocationsTestStore{AccountStore: base, listErr: errors.New("database unavailable")}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "could not load account locations") {
		t.Fatalf("unexpected error response: %s", rec.Body.String())
	}
}

func TestAccountLocationsMapsSessionValidationDatabaseFailureToServerError(t *testing.T) {
	_, base := testAPI(t)
	store := &accountLocationsTestStore{AccountStore: base, validationErr: errors.New("database unavailable")}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	req.Header.Set("Authorization", "Bearer any-token")
	rec := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
	}
	if store.listCalls != 0 {
		t.Fatalf("region catalog queried after session validation failure")
	}
}

func TestAccountLocationsMapsInvalidSessionToUnauthorized(t *testing.T) {
	_, base := testAPI(t)
	store := &accountLocationsTestStore{AccountStore: base, validationErr: ErrAccountSessionInvalid}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	req.Header.Set("Authorization", "Bearer invalid-token")
	rec := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s, want 401", rec.Code, rec.Body.String())
	}
}
