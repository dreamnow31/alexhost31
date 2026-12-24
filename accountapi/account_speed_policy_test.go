package accountapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type speedPolicyTestStore struct {
	*Store
	op AccountSpeedPolicyOperation
	completed bool
	retryCode string
}

func (s *speedPolicyTestStore) BeginAccountSpeedPolicy(_ context.Context, token, deviceID, key string, speed float64) (AccountSpeedPolicyOperation, error) {
	if token == "" { return AccountSpeedPolicyOperation{}, ErrClientConfigSessionInvalid }
	if s.op.OperationID == "" {
		s.op = AccountSpeedPolicyOperation{
			OperationID: "123e4567-e89b-12d3-a456-426614174002",
			AccountID: "123e4567-e89b-12d3-a456-426614174000",
			DeviceID: deviceID, RegionID: "de-frankfurt", RemoteAccountRef: "123e4567-e89b-12d3-a456-426614174000",
			IdempotencyKey: key, SpeedMbps: speed, State: "pending",
		}
	}
	if s.op.DeviceID != deviceID || s.op.IdempotencyKey != key || s.op.SpeedMbps != speed {
		return AccountSpeedPolicyOperation{}, ErrAccountSpeedPolicyConflict
	}
	return s.op, nil
}
func (s *speedPolicyTestStore) CompleteAccountSpeedPolicy(_ context.Context, _ string, applied *int) error {
	s.completed = true
	s.op.State = "committed"
	s.op.AppliedDevices = applied
	return nil
}
func (s *speedPolicyTestStore) RecordAccountSpeedPolicyRetry(_ context.Context, _ string, code string) error {
	s.retryCode = code
	return nil
}

type speedPolicyTestAgent struct {
	calls int
	result RegionalAccountSpeedPolicyResult
	err error
}
func (a *speedPolicyTestAgent) SetAccountSpeedLimit(_ context.Context, regionID, accountRef, deviceID, operationID string, speed float64) (RegionalAccountSpeedPolicyResult, error) {
	a.calls++
	if regionID != "de-frankfurt" || accountRef == "" || deviceID == "" || operationID == "" || speed != 0.1 {
		return RegionalAccountSpeedPolicyResult{}, context.Canceled
	}
	if a.err != nil { return RegionalAccountSpeedPolicyResult{}, a.err }
	return a.result, nil
}

func TestAccountSpeedPolicyEndpointPersistsCommittedResult(t *testing.T) {
	base, fileStore := testAPI(t)
	_ = base
	store := &speedPolicyTestStore{Store: fileStore}
	agent := &speedPolicyTestAgent{result: RegionalAccountSpeedPolicyResult{
		AccountRef: "123e4567-e89b-12d3-a456-426614174000",
		OperationID: "123e4567-e89b-12d3-a456-426614174002",
		State: "committed", SpeedMbps: 0.1, AppliedDevices: ptrInt(3),
	}}
	handler := NewHTTPHandlerWithAccountSpeedPolicy(store, YooMoneyConfig{}, false, nil, nil, nil, nil, agent)
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil { t.Fatal(err) }
	body := `{"device_id":"123e4567-e89b-12d3-a456-426614174001","idempotency_key":"speed-policy-request-0001","speed_mbps":0.1}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/speed-limit", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
	if agent.calls != 1 || !store.completed || store.op.State != "committed" {
		t.Fatalf("agent calls=%d completed=%v op=%+v", agent.calls, store.completed, store.op)
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil { t.Fatal(err) }
	if response["state"] != "committed" || response["speed_mbps"] != 0.1 || response["applied_devices"] != float64(3) {
		t.Fatalf("unexpected response: %+v", response)
	}
}

func TestAccountSpeedPolicyEndpointReplaysCommittedOperationWithoutRemoteCall(t *testing.T) {
	_, fileStore := testAPI(t)
	store := &speedPolicyTestStore{Store: fileStore, op: AccountSpeedPolicyOperation{
		OperationID: "123e4567-e89b-12d3-a456-426614174002",
		AccountID: "123e4567-e89b-12d3-a456-426614174000",
		DeviceID: "123e4567-e89b-12d3-a456-426614174001",
		RegionID: "de-frankfurt", RemoteAccountRef: "123e4567-e89b-12d3-a456-426614174000",
		IdempotencyKey: "speed-policy-request-0001", SpeedMbps: 0.1, State: "committed",
	}}
	agent := &speedPolicyTestAgent{}
	handler := NewHTTPHandlerWithAccountSpeedPolicy(store, YooMoneyConfig{}, false, nil, nil, nil, nil, agent)
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil { t.Fatal(err) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/speed-limit",
		strings.NewReader(`{"device_id":"123e4567-e89b-12d3-a456-426614174001","idempotency_key":"speed-policy-request-0001","speed_mbps":0.1}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || agent.calls != 0 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, agent.calls, rec.Body.String())
	}
}

func TestAccountSpeedPolicyEndpointKeepsRetryableOperation(t *testing.T) {
	_, fileStore := testAPI(t)
	store := &speedPolicyTestStore{Store: fileStore}
	agent := &speedPolicyTestAgent{err: context.DeadlineExceeded}
	handler := NewHTTPHandlerWithAccountSpeedPolicy(store, YooMoneyConfig{}, false, nil, nil, nil, nil, agent)
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil { t.Fatal(err) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/account/speed-limit",
		strings.NewReader(`{"device_id":"123e4567-e89b-12d3-a456-426614174001","idempotency_key":"speed-policy-request-0001","speed_mbps":0.1}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || store.retryCode == "" || store.op.State != "pending" {
		t.Fatalf("status=%d retry=%q op=%+v body=%s", rec.Code, store.retryCode, store.op, rec.Body.String())
	}
}

func TestValidateAccountSpeedPolicyInput(t *testing.T) {
	valid := accountSpeedPolicyInput{
		DeviceID: "123e4567-e89b-12d3-a456-426614174001",
		IdempotencyKey: "speed-policy-request-0001",
		SpeedMbps: ptrFloat(0.1),
	}
	if err := validateAccountSpeedPolicyInput(valid); err != nil { t.Fatalf("valid input rejected: %v", err) }
	for _, speed := range []float64{0.099, 0.1011, -1, 10000.001} {
		in := valid
		in.SpeedMbps = ptrFloat(speed)
		if err := validateAccountSpeedPolicyInput(in); err == nil { t.Fatalf("invalid speed %.4f accepted", speed) }
	}
}
func ptrFloat(value float64) *float64 { return &value }
