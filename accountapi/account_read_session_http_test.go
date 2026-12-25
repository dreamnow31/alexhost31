package accountapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type accountReadErrorTestStore struct {
	AccountStore
	validationErr error
	devicesErr error
	tariffsErr error
	summaryErr error
	validateCalls int
}

func (s *accountReadErrorTestStore) ValidateAccountSession(string) error {
	s.validateCalls++
	return s.validationErr
}

func (s *accountReadErrorTestStore) SummaryForToken(token string) (Summary, error) {
	if s.summaryErr != nil {
		return Summary{}, s.summaryErr
	}
	return s.AccountStore.SummaryForToken(token)
}

func (s *accountReadErrorTestStore) ListDevices(string) ([]Device, error) {
	return nil, s.devicesErr
}

func (s *accountReadErrorTestStore) RegisterDevice(string, string, string, string) (Device, error) {
	return Device{}, errors.New("not used in list endpoint tests")
}

func (s *accountReadErrorTestStore) RevokeDevice(string, string) error {
	return errors.New("not used in list endpoint tests")
}

func (s *accountReadErrorTestStore) ListAccountTariffs(string) (AccountTariffs, error) {
	return AccountTariffs{}, s.tariffsErr
}

func accountReadRequest(path string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer test-account-session-token")
	return req
}

func TestListDevicesReturnsUnauthorizedOnlyForInvalidSession(t *testing.T) {
	_, base := testAPI(t)
	t.Run("invalid session", func(t *testing.T) {
		store := &accountReadErrorTestStore{AccountStore: base, validationErr: ErrAccountSessionInvalid}
		rec := httptest.NewRecorder()
		NewHTTPHandler(store).ServeHTTP(rec, accountReadRequest("/api/v1/account/devices"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d body=%s, want 401", rec.Code, rec.Body.String())
		}
		if store.validateCalls != 1 {
			t.Fatalf("session validation calls=%d, want 1", store.validateCalls)
		}
	})
	t.Run("database failure", func(t *testing.T) {
		store := &accountReadErrorTestStore{AccountStore: base, devicesErr: errors.New("database unavailable")}
		rec := httptest.NewRecorder()
		NewHTTPHandler(store).ServeHTTP(rec, accountReadRequest("/api/v1/account/devices"))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
		}
	})
}

func TestListAccountTariffsReturnsUnauthorizedOnlyForInvalidSession(t *testing.T) {
	_, base := testAPI(t)
	t.Run("invalid session", func(t *testing.T) {
		store := &accountReadErrorTestStore{AccountStore: base, validationErr: ErrAccountSessionInvalid}
		rec := httptest.NewRecorder()
		NewHTTPHandler(store).ServeHTTP(rec, accountReadRequest("/api/v1/account/subscriptions"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d body=%s, want 401", rec.Code, rec.Body.String())
		}
		if store.validateCalls != 1 {
			t.Fatalf("session validation calls=%d, want 1", store.validateCalls)
		}
	})
	t.Run("database failure", func(t *testing.T) {
		store := &accountReadErrorTestStore{AccountStore: base, tariffsErr: errors.New("database unavailable")}
		rec := httptest.NewRecorder()
		NewHTTPHandler(store).ServeHTTP(rec, accountReadRequest("/api/v1/account/subscriptions"))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
		}
	})
}

func TestAccountSummaryReturnsUnauthorizedOnlyForInvalidSession(t *testing.T) {
	_, base := testAPI(t)
	t.Run("invalid session", func(t *testing.T) {
		store := &accountReadErrorTestStore{AccountStore: base, validationErr: ErrAccountSessionInvalid}
		rec := httptest.NewRecorder()
		NewHTTPHandler(store).ServeHTTP(rec, accountReadRequest("/api/v1/account/summary"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d body=%s, want 401", rec.Code, rec.Body.String())
		}
		if store.validateCalls != 1 {
			t.Fatalf("session validation calls=%d, want 1", store.validateCalls)
		}
	})
	t.Run("database failure", func(t *testing.T) {
		store := &accountReadErrorTestStore{AccountStore: base, summaryErr: errors.New("database unavailable")}
		rec := httptest.NewRecorder()
		NewHTTPHandler(store).ServeHTTP(rec, accountReadRequest("/api/v1/account/summary"))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
		}
		if store.validateCalls != 1 {
			t.Fatalf("session validation calls=%d, want 1", store.validateCalls)
		}
	})
}
