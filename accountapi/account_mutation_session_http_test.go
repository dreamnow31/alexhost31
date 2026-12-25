package accountapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type accountMutationSessionTestStore struct {
	AccountStore
	validationErr error
	mutationCalls int
}

func (s *accountMutationSessionTestStore) ValidateAccountSession(string) error {
	return s.validationErr
}

func (s *accountMutationSessionTestStore) SetAutoRenew(string, bool) error {
	s.mutationCalls++
	return nil
}

func (s *accountMutationSessionTestStore) SetSubscriptionAutoRenew(string, string, bool) error {
	s.mutationCalls++
	return nil
}

func (s *accountMutationSessionTestStore) ListDevices(string) ([]Device, error) {
	s.mutationCalls++
	return nil, nil
}

func (s *accountMutationSessionTestStore) RegisterDevice(string, string, string, string) (Device, error) {
	s.mutationCalls++
	return Device{}, nil
}

func (s *accountMutationSessionTestStore) RevokeDevice(string, string) error {
	s.mutationCalls++
	return nil
}

func mutationRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-account-session-token")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func TestAccountMutationEndpointsValidateSessionBeforeChangingState(t *testing.T) {
	_, base := testAPI(t)
	cases := []struct {
		name string
		method string
		path string
		body string
	}{
		{"automatic renewal", http.MethodPatch, "/api/v1/account/subscription/auto-renew", `{"enabled":true}`},
		{"subscription renewal", http.MethodPatch, "/api/v1/account/subscriptions/123e4567-e89b-12d3-a456-426614174000/auto-renew", `{"enabled":true}`},
		{"register device", http.MethodPost, "/api/v1/account/devices", `{"device_key":"1234567890123456","display_name":"Phone","platform":"android"}`},
		{"revoke device", http.MethodDelete, "/api/v1/account/devices/123e4567-e89b-12d3-a456-426614174000", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/invalid session", func(t *testing.T) {
			store := &accountMutationSessionTestStore{AccountStore: base, validationErr: ErrAccountSessionInvalid}
			rec := httptest.NewRecorder()
			NewHTTPHandler(store).ServeHTTP(rec, mutationRequest(tc.method, tc.path, tc.body))
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d body=%s, want 401", rec.Code, rec.Body.String())
			}
			if store.mutationCalls != 0 {
				t.Fatalf("mutation calls=%d, want 0", store.mutationCalls)
			}
		})
		t.Run(tc.name+"/session validation database failure", func(t *testing.T) {
			store := &accountMutationSessionTestStore{AccountStore: base, validationErr: errors.New("database unavailable")}
			rec := httptest.NewRecorder()
			NewHTTPHandler(store).ServeHTTP(rec, mutationRequest(tc.method, tc.path, tc.body))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status=%d body=%s, want 500", rec.Code, rec.Body.String())
			}
			if store.mutationCalls != 0 {
				t.Fatalf("mutation calls=%d, want 0", store.mutationCalls)
			}
		})
	}
}
