package accountapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type regionAgentTestStore struct {
	AccountStore
	regionID string
	authErr error
	event RegionSpeedPolicyEvent
	claimErr error
	ackErr error
	ackRegion string
	ackEvent string
	ackLease string
	ackSuccess bool
	ackCode string
}

func (s *regionAgentTestStore) AuthenticateRegionAgent(token string) (string, error) {
	if token != "region-secret-token" {
		return "", ErrRegionAgentUnauthorized
	}
	if s.authErr != nil {
		return "", s.authErr
	}
	return s.regionID, nil
}

func (s *regionAgentTestStore) ClaimRegionSpeedPolicy(regionID string) (RegionSpeedPolicyEvent, error) {
	if regionID != s.regionID {
		return RegionSpeedPolicyEvent{}, ErrRegionAgentUnauthorized
	}
	return s.event, s.claimErr
}

func (s *regionAgentTestStore) AcknowledgeRegionSpeedPolicy(regionID, eventID, leaseToken string, success bool, errorCode string) error {
	s.ackRegion = regionID
	s.ackEvent = eventID
	s.ackLease = leaseToken
	s.ackSuccess = success
	s.ackCode = errorCode
	return s.ackErr
}

func regionAgentRequest(method, path, body string, authenticated bool) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if authenticated {
		request.Header.Set("Authorization", "Bearer region-secret-token")
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

func TestRegionAgentClaimRequiresDedicatedBearerCredential(t *testing.T) {
	store := &regionAgentTestStore{regionID: "eu-central"}
	handler := NewHTTPHandler(store)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/claim", "", false))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestRegionAgentClaimReturnsRegionBoundEvent(t *testing.T) {
	store := &regionAgentTestStore{
		regionID: "eu-central",
		event: RegionSpeedPolicyEvent{
			EventID: "b5e9f1f0-98a4-4f4e-a6a2-22f8f2f12a01",
			OperationID: "e4f6b2a1-76e4-4a2a-a9c2-7f5a4a8f3a01",
			AccountID: "c1b2a3d4-e5f6-4789-8abc-1234567890ab",
			DeviceIDs: []string{"d1b2a3d4-e5f6-4789-8abc-1234567890ab"},
			SpeedMbps: 0.1,
			Revision: 7,
			Attempts: 1,
			LeaseToken: "a1b2c3d4-e5f6-4789-8abc-1234567890ab",
		},
	}
	handler := NewHTTPHandler(store)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/claim", "", true))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
	}
	var got RegionSpeedPolicyEvent
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.AccountID != store.event.AccountID || got.SpeedMbps != 0.1 || got.Revision != 7 || got.LeaseToken != store.event.LeaseToken {
		t.Fatalf("event = %+v", got)
	}
}

func TestRegionAgentClaimReturnsNoContentWhenQueueIsEmpty(t *testing.T) {
	store := &regionAgentTestStore{regionID: "eu-central", claimErr: ErrNoRegionSpeedPolicy}
	recorder := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/claim", "", true))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
}

func TestRegionAgentAcknowledgeBindsEventAndLeaseToAuthenticatedRegion(t *testing.T) {
	store := &regionAgentTestStore{regionID: "eu-central"}
	body := `{"lease_token":"a1b2c3d4-e5f6-4789-8abc-1234567890ab","success":false,"error_code":"no_matching_region_device"}`
	recorder := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(recorder, regionAgentRequest(
		http.MethodPost,
		"/api/v1/region-agent/speed-policies/b5e9f1f0-98a4-4f4e-a6a2-22f8f2f12a01/ack",
		body,
		true,
	))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body=%s", recorder.Code, recorder.Body.String())
	}
	if store.ackRegion != "eu-central" || store.ackEvent != "b5e9f1f0-98a4-4f4e-a6a2-22f8f2f12a01" ||
		store.ackLease != "a1b2c3d4-e5f6-4789-8abc-1234567890ab" || store.ackSuccess || store.ackCode != "no_matching_region_device" {
		t.Fatalf("acknowledgement forwarded incorrectly: %+v", store)
	}
}

func TestRegionAgentAcknowledgeRejectsMissingFieldsAndLostLease(t *testing.T) {
	store := &regionAgentTestStore{regionID: "eu-central"}
	handler := NewHTTPHandler(store)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/event/ack", `{"lease_token":"x"}`, true))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("missing success status = %d, want 400", recorder.Code)
	}

	store.ackErr = ErrRegionSpeedPolicyLeaseLost
	recorder = httptest.NewRecorder()
	body := `{"lease_token":"a1b2c3d4-e5f6-4789-8abc-1234567890ab","success":true}`
	handler.ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/b5e9f1f0-98a4-4f4e-a6a2-22f8f2f12a01/ack", body, true))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("lost lease status = %d, want 409", recorder.Code)
	}
}

func TestRegionAgentAcknowledgeMapsMissingEvent(t *testing.T) {
	store := &regionAgentTestStore{regionID: "eu-central", ackErr: ErrRegionSpeedPolicyNotFound}
	body := `{"lease_token":"a1b2c3d4-e5f6-4789-8abc-1234567890ab","success":true}`
	recorder := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/b5e9f1f0-98a4-4f4e-a6a2-22f8f2f12a01/ack", body, true))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing event status = %d, want 404", recorder.Code)
	}
}

func TestRegionAgentAuthenticationDatabaseErrorIsNotReportedAsInvalidToken(t *testing.T) {
	store := &regionAgentTestStore{regionID: "eu-central", authErr: errors.New("database unavailable")}
	recorder := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(recorder, regionAgentRequest(http.MethodPost, "/api/v1/region-agent/speed-policies/claim", "", true))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
}
