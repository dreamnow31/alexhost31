package regionagent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeLocalProvisioningExecutor struct {
	requests  []LocalProvisioningRequest
	responses []LocalProvisioningResponse
	errors    map[int]error
}

func (f *fakeLocalProvisioningExecutor) Execute(_ context.Context, request LocalProvisioningRequest) (LocalProvisioningResponse, error) {
	f.requests = append(f.requests, request)
	index := len(f.requests) - 1
	if err := f.errors[index]; err != nil {
		return LocalProvisioningResponse{}, err
	}
	if index >= len(f.responses) {
		return LocalProvisioningResponse{}, errors.New("unexpected provisioning call")
	}
	return f.responses[index], nil
}

func speedPolicyTestHandler(t *testing.T, client LocalProvisioningExecutor) (http.Handler, string) {
	t.Helper()
	token := strings.Repeat("t", 32)
	handler, err := NewHandler(Config{
		RegionID: "eu-central-1", AuthToken: token,
		AccountKey: []byte(strings.Repeat("k", 32)),
		ConfigDir: "/unused", AdminBinary: "/unused",
		LocalProvisioningClient: client,
	}, testExecutor{})
	if err != nil {
		t.Fatal(err)
	}
	return handler, token
}

func TestAccountSpeedPolicyPreparesThenCommitsDurableOperation(t *testing.T) {
	speed := 0.1
	opID := "123e4567-e89b-12d3-a456-426614174001"
	accountID := "123e4567-e89b-12d3-a456-426614174000"
	deviceID := "123e4567-e89b-12d3-a456-426614174002"
	client := &fakeLocalProvisioningExecutor{responses: []LocalProvisioningResponse{
		{Version: 1, OperationID: opID, State: "prepared", SpeedMbps: &speed},
		{Version: 1, OperationID: opID, State: "committed", SpeedMbps: &speed, AppliedDevices: 3},
	}}
	handler, token := speedPolicyTestHandler(t, client)
	request := httptest.NewRequest(http.MethodPost, "/v1/accounts/"+strings.ToUpper(accountID)+"/speed-limit",
		strings.NewReader(`{"operation_id":"`+opID+`","device_id":"`+strings.ToUpper(deviceID)+`","speed_mbps":0.1}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(client.requests) != 2 || client.requests[0].Action != LocalProvisioningPrepare || client.requests[1].Action != LocalProvisioningCommit {
		t.Fatalf("unexpected provisioning sequence: %+v", client.requests)
	}
	for _, call := range client.requests {
		if call.AccountID != accountID || call.DeviceID != deviceID || call.OperationID != opID || call.SpeedMbps == nil || *call.SpeedMbps != speed {
			t.Fatalf("provisioning identity or speed changed: %+v", call)
		}
	}
	if !strings.Contains(response.Body.String(), `"applied_devices":3`) {
		t.Fatalf("applied device count missing: %s", response.Body.String())
	}
}

func TestAccountSpeedPolicyRetryDoesNotCommitAlreadyCommittedOperation(t *testing.T) {
	speed := 5.0
	opID := "123e4567-e89b-12d3-a456-426614174001"
	accountID := "123e4567-e89b-12d3-a456-426614174000"
	deviceID := "123e4567-e89b-12d3-a456-426614174002"
	client := &fakeLocalProvisioningExecutor{responses: []LocalProvisioningResponse{
		{Version: 1, OperationID: opID, State: "committed", SpeedMbps: &speed, AppliedDevices: 2},
	}}
	handler, token := speedPolicyTestHandler(t, client)
	request := httptest.NewRequest(http.MethodPost, "/v1/accounts/"+accountID+"/speed-limit",
		strings.NewReader(`{"operation_id":"`+opID+`","device_id":"`+deviceID+`","speed_mbps":5}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || len(client.requests) != 1 || client.requests[0].Action != LocalProvisioningPrepare {
		t.Fatalf("idempotent retry status=%d calls=%+v body=%s", response.Code, client.requests, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"applied_devices":2`) {
		t.Fatalf("idempotent retry omitted applied device count: %s", response.Body.String())
	}
}

func TestAccountSpeedPolicyRejectsInconsistentPrepareResponse(t *testing.T) {
	speed := 0.1
	opID := "123e4567-e89b-12d3-a456-426614174001"
	accountID := "123e4567-e89b-12d3-a456-426614174000"
	deviceID := "123e4567-e89b-12d3-a456-426614174002"
	cases := []struct {
		name string
		response LocalProvisioningResponse
	}{
		{name: "missing speed", response: LocalProvisioningResponse{Version: 1, OperationID: opID, State: "committed"}},
		{name: "wrong operation", response: LocalProvisioningResponse{Version: 1, OperationID: "123e4567-e89b-12d3-a456-426614174099", State: "committed", SpeedMbps: &speed}},
		{name: "negative applied count", response: LocalProvisioningResponse{Version: 1, OperationID: opID, State: "committed", SpeedMbps: &speed, AppliedDevices: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeLocalProvisioningExecutor{responses: []LocalProvisioningResponse{tc.response}}
			handler, token := speedPolicyTestHandler(t, client)
			request := httptest.NewRequest(http.MethodPost, "/v1/accounts/"+accountID+"/speed-limit",
				strings.NewReader(`{"operation_id":"`+opID+`","device_id":"`+deviceID+`","speed_mbps":0.1}`))
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadGateway || len(client.requests) != 1 {
				t.Fatalf("inconsistent prepare status=%d calls=%+v body=%s", response.Code, client.requests, response.Body.String())
			}
		})
	}
}

func TestAccountSpeedPolicyRejectsInconsistentCommitResponse(t *testing.T) {
	speed := 0.1
	opID := "123e4567-e89b-12d3-a456-426614174001"
	accountID := "123e4567-e89b-12d3-a456-426614174000"
	deviceID := "123e4567-e89b-12d3-a456-426614174002"
	cases := []struct {
		name string
		response LocalProvisioningResponse
	}{
		{name: "wrong version", response: LocalProvisioningResponse{Version: 2, OperationID: opID, State: "committed", SpeedMbps: &speed}},
		{name: "negative applied count", response: LocalProvisioningResponse{Version: 1, OperationID: opID, State: "committed", SpeedMbps: &speed, AppliedDevices: -1}},
		{name: "excessive applied count", response: LocalProvisioningResponse{Version: 1, OperationID: opID, State: "committed", SpeedMbps: &speed, AppliedDevices: 10001}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prepared := LocalProvisioningResponse{Version: 1, OperationID: opID, State: "prepared", SpeedMbps: &speed}
			client := &fakeLocalProvisioningExecutor{responses: []LocalProvisioningResponse{prepared, tc.response}}
			handler, token := speedPolicyTestHandler(t, client)
			request := httptest.NewRequest(http.MethodPost, "/v1/accounts/"+accountID+"/speed-limit",
				strings.NewReader(`{"operation_id":"`+opID+`","device_id":"`+deviceID+`","speed_mbps":0.1}`))
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadGateway || len(client.requests) != 2 {
				t.Fatalf("inconsistent commit status=%d calls=%+v body=%s", response.Code, client.requests, response.Body.String())
			}
		})
	}
}

func TestAccountSpeedPolicyRejectsAbortedOperation(t *testing.T) {
	speed := 1.0
	opID := "123e4567-e89b-12d3-a456-426614174001"
	accountID := "123e4567-e89b-12d3-a456-426614174000"
	deviceID := "123e4567-e89b-12d3-a456-426614174002"
	client := &fakeLocalProvisioningExecutor{responses: []LocalProvisioningResponse{
		{Version: 1, OperationID: opID, State: "aborted", SpeedMbps: &speed},
	}}
	handler, token := speedPolicyTestHandler(t, client)
	request := httptest.NewRequest(http.MethodPost, "/v1/accounts/"+accountID+"/speed-limit",
		strings.NewReader(`{"operation_id":"`+opID+`","device_id":"`+deviceID+`","speed_mbps":1}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || len(client.requests) != 1 {
		t.Fatalf("aborted operation status=%d calls=%+v body=%s", response.Code, client.requests, response.Body.String())
	}
}

func TestAccountSpeedPolicyRejectsInvalidRequestBeforeSocket(t *testing.T) {
	client := &fakeLocalProvisioningExecutor{}
	handler, token := speedPolicyTestHandler(t, client)
	request := httptest.NewRequest(http.MethodPost, "/v1/accounts/123e4567-e89b-12d3-a456-426614174000/speed-limit",
		strings.NewReader(`{"operation_id":"not-a-uuid","device_id":"bad","speed_mbps":0.1}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || len(client.requests) != 0 {
		t.Fatalf("invalid request status=%d calls=%+v body=%s", response.Code, client.requests, response.Body.String())
	}
}

func TestAccountSpeedPolicyRequiresConfiguredAdapter(t *testing.T) {
	handler, token := speedPolicyTestHandler(t, nil)
	request := httptest.NewRequest(http.MethodPost, "/v1/accounts/123e4567-e89b-12d3-a456-426614174000/speed-limit",
		strings.NewReader(`{"operation_id":"123e4567-e89b-12d3-a456-426614174001","device_id":"123e4567-e89b-12d3-a456-426614174002","speed_mbps":0.1}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured adapter status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestAccountSpeedPolicyRequiresExplicitSpeedValue(t *testing.T) {
	client := &fakeLocalProvisioningExecutor{}
	handler, token := speedPolicyTestHandler(t, client)
	request := httptest.NewRequest(http.MethodPost, "/v1/accounts/123e4567-e89b-12d3-a456-426614174000/speed-limit",
		strings.NewReader(`{"operation_id":"123e4567-e89b-12d3-a456-426614174001","device_id":"123e4567-e89b-12d3-a456-426614174002"}`))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || len(client.requests) != 0 {
		t.Fatalf("missing speed value status=%d calls=%+v body=%s", response.Code, client.requests, response.Body.String())
	}
}
