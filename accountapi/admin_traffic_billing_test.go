package accountapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type trafficBillingAdminHTTPStore struct {
	AccountStore
	identity AdminIdentity
	settings AdminTrafficBillingSettings
	updateErr error
	updateCalls int
}

func (s *trafficBillingAdminHTTPStore) AuthenticateAdmin(string, string) (string, error) {
	return "traffic-billing-admin-token", nil
}

func (s *trafficBillingAdminHTTPStore) AdminForToken(token string) (AdminIdentity, error) {
	if token != "traffic-billing-admin-token" {
		return AdminIdentity{}, errors.New("invalid admin token")
	}
	return s.identity, nil
}

func (*trafficBillingAdminHTTPStore) RevokeAdminToken(string) error { return nil }
func (*trafficBillingAdminHTTPStore) BootstrapSuperAdmin(string, string) error { return nil }

func (s *trafficBillingAdminHTTPStore) GetAdminTrafficBillingSettings() (AdminTrafficBillingSettings, error) {
	return s.settings, nil
}

func (s *trafficBillingAdminHTTPStore) UpdateAdminTrafficBillingSettings(expected int64, enabled bool, price int64, _ AdminIdentity, _ string) error {
	s.updateCalls++
	if s.updateErr != nil {
		return s.updateErr
	}
	if expected != s.settings.Version {
		return ErrAdminTrafficBillingVersionConflict
	}
	s.settings.Enabled = enabled
	s.settings.PricePerGBKopecks = price
	s.settings.Version++
	s.settings.UpdatedAt = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	return nil
}

func TestAdminTrafficBillingSettingsRoutes(t *testing.T) {
	_, base := testAPI(t)
	store := &trafficBillingAdminHTTPStore{
		AccountStore: base,
		identity: AdminIdentity{ID: "123e4567-e89b-12d3-a456-426614174000", Email: "billing@example.test", Role: "billing_admin"},
		settings: AdminTrafficBillingSettings{Enabled: false, PricePerGBKopecks: 0, Version: 1},
	}
	handler := NewHTTPHandlerWithAdmin(store, YooMoneyConfig{}, true)

	get := httptest.NewRequest(http.MethodGet, "/api/v1/admin/billing/traffic", nil)
	get.Header.Set("Authorization", "Bearer traffic-billing-admin-token")
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, get)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("GET status=%d body=%s", getResponse.Code, getResponse.Body.String())
	}
	if !strings.Contains(getResponse.Body.String(), `"enabled":false`) || !strings.Contains(getResponse.Body.String(), `"price_per_gb_kopecks":0`) {
		t.Fatalf("GET returned unexpected settings: %s", getResponse.Body.String())
	}

	update := httptest.NewRequest(http.MethodPut, "/api/v1/admin/billing/traffic",
		strings.NewReader(`{"expected_version":1,"enabled":true,"price_per_gb_kopecks":7500}`))
	update.Header.Set("Authorization", "Bearer traffic-billing-admin-token")
	updateResponse := httptest.NewRecorder()
	handler.ServeHTTP(updateResponse, update)
	if updateResponse.Code != http.StatusOK {
		t.Fatalf("PUT status=%d body=%s", updateResponse.Code, updateResponse.Body.String())
	}
	if !store.settings.Enabled || store.settings.PricePerGBKopecks != 7500 || store.settings.Version != 2 {
		t.Fatalf("settings were not updated: %+v", store.settings)
	}

	invalid := httptest.NewRequest(http.MethodPut, "/api/v1/admin/billing/traffic",
		strings.NewReader(`{"expected_version":2,"enabled":true,"price_per_gb_kopecks":0}`))
	invalid.Header.Set("Authorization", "Bearer traffic-billing-admin-token")
	invalidResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidResponse, invalid)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid settings status=%d body=%s", invalidResponse.Code, invalidResponse.Body.String())
	}
	if store.updateCalls != 1 {
		t.Fatalf("invalid settings reached storage; update calls=%d", store.updateCalls)
	}
}

func TestAdminTrafficBillingSettingsPermissionsAndConflicts(t *testing.T) {
	_, base := testAPI(t)
	newHandler := func(role string, updateErr error) (*trafficBillingAdminHTTPStore, http.Handler) {
		store := &trafficBillingAdminHTTPStore{
			AccountStore: base,
			identity: AdminIdentity{ID: "123e4567-e89b-12d3-a456-426614174000", Email: "admin@example.test", Role: role},
			settings: AdminTrafficBillingSettings{Version: 2},
			updateErr: updateErr,
		}
		return store, NewHTTPHandlerWithAdmin(store, YooMoneyConfig{}, true)
	}

	readonlyStore, readonlyHandler := newHandler("support_readonly", nil)
	readonly := httptest.NewRequest(http.MethodPut, "/api/v1/admin/billing/traffic",
		strings.NewReader(`{"expected_version":2,"enabled":false,"price_per_gb_kopecks":0}`))
	readonly.Header.Set("Authorization", "Bearer traffic-billing-admin-token")
	readonlyResponse := httptest.NewRecorder()
	readonlyHandler.ServeHTTP(readonlyResponse, readonly)
	if readonlyResponse.Code != http.StatusForbidden {
		t.Fatalf("read-only role PUT status=%d body=%s", readonlyResponse.Code, readonlyResponse.Body.String())
	}
	if readonlyStore.updateCalls != 0 {
		t.Fatal("read-only administrator reached traffic billing update storage")
	}

	conflictStore, conflictHandler := newHandler("billing_admin", ErrAdminTrafficBillingVersionConflict)
	conflict := httptest.NewRequest(http.MethodPut, "/api/v1/admin/billing/traffic",
		strings.NewReader(`{"expected_version":2,"enabled":false,"price_per_gb_kopecks":0}`))
	conflict.Header.Set("Authorization", "Bearer traffic-billing-admin-token")
	conflictResponse := httptest.NewRecorder()
	conflictHandler.ServeHTTP(conflictResponse, conflict)
	if conflictResponse.Code != http.StatusConflict {
		t.Fatalf("version conflict status=%d body=%s", conflictResponse.Code, conflictResponse.Body.String())
	}
	if conflictStore.updateCalls != 1 {
		t.Fatalf("version conflict update calls=%d, want 1", conflictStore.updateCalls)
	}

	unauthorizedStore, unauthorizedHandler := newHandler("billing_admin", nil)
	unauthorized := httptest.NewRequest(http.MethodGet, "/api/v1/admin/billing/traffic", nil)
	unauthorizedResponse := httptest.NewRecorder()
	unauthorizedHandler.ServeHTTP(unauthorizedResponse, unauthorized)
	if unauthorizedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized GET status=%d body=%s", unauthorizedResponse.Code, unauthorizedResponse.Body.String())
	}
	if unauthorizedStore.updateCalls != 0 {
		t.Fatal("unauthorized request changed traffic billing settings")
	}
}

func TestAdminTrafficBillingSettingsPageServesAssets(t *testing.T) {
	_, base := testAPI(t)
	store := &trafficBillingAdminHTTPStore{
		AccountStore: base,
		identity: AdminIdentity{ID: "123e4567-e89b-12d3-a456-426614174000", Email: "billing@example.test", Role: "billing_admin"},
		settings: AdminTrafficBillingSettings{Version: 1},
	}
	handler := NewHTTPHandlerWithAdmin(store, YooMoneyConfig{}, true)
	for _, tc := range []struct {
		path string
		contentType string
		want string
	}{
		{path: "/admin/billing/traffic", contentType: "text/html", want: "Оплата по фактическому трафику"},
		{path: "/admin/billing/traffic/style.css", contentType: "text/css", want: ".warning"},
		{path: "/admin/billing/traffic/app.js", contentType: "application/javascript", want: "/api/v1/admin/billing/traffic"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Header().Get("Content-Type"), tc.contentType) {
				t.Fatalf("content type=%q, want %q", response.Header().Get("Content-Type"), tc.contentType)
			}
			if !strings.Contains(response.Body.String(), tc.want) {
				t.Fatalf("response does not contain %q", tc.want)
			}
		})
	}
}
