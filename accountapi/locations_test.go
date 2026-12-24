package accountapi

import (
	"errors"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type locationTestStore struct {
	AccountStore
	result AccountLocations
	err    error
}

func (s locationTestStore) ListLocations(string) (AccountLocations, error) {
	return s.result, s.err
}

func TestListLocationsRequiresBearerSession(t *testing.T) {
	_, store := testAPI(t)
	handler := NewHTTPHandler(locationTestStore{AccountStore: store})

	request := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
}

func TestListLocationsReturnsOnlyPublicAccountLocationFields(t *testing.T) {
	_, store := testAPI(t)
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil {
		t.Fatal(err)
	}
	load := 42
	result := AccountLocations{
		Locations: []Location{{
			ID: "de-fra-1", Name: "Germany — Frankfurt", CountryCode: "DE",
			City: "Frankfurt", Status: "available", LoadPercent: &load,
		}},
	}
	handler := NewHTTPHandler(locationTestStore{AccountStore: store, result: result})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	var payload AccountLocations
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Locations) != 1 || payload.Locations[0].ID != "de-fra-1" {
		t.Fatalf("unexpected locations payload: %+v", payload)
	}
	if payload.Locations[0].LoadPercent == nil || *payload.Locations[0].LoadPercent != 42 {
		t.Fatalf("unexpected load percent: %+v", payload.Locations[0].LoadPercent)
	}
	for _, forbidden := range []string{"api_base_url", "private_key", "hostname", "connection_password"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("response leaked forbidden field %q: %s", forbidden, response.Body.String())
		}
	}
}

func TestListLocationsMapsExpiredSessionToUnauthorized(t *testing.T) {
	_, store := testAPI(t)
	handler := NewHTTPHandler(locationTestStore{
		AccountStore: store,
		err:          ErrInvalidAccountSession,
	})
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}

func TestListLocationsMapsStorageFailureToInternalServerError(t *testing.T) {
	_, store := testAPI(t)
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHTTPHandler(locationTestStore{
		AccountStore: store,
		err:          errors.New("database connection lost"),
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", response.Code)
	}
}
