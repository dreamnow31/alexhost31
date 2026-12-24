package accountapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegionalAccountAgentHTTPClientLifecycleContract(t *testing.T) {
	const token = "tttttttttttttttttttttttttttttttt"
	const accountRef = "123e4567-e89b-12d3-a456-426614174000"
	expires := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token { t.Fatal("missing regional bearer token") }
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/accounts/provision":
			var request regionalAccountRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil { t.Fatal(err) }
			if request.AccountRef != accountRef || request.ExpiresAt != expires.Unix() { t.Fatalf("unexpected provision request: %+v", request) }
			_ = json.NewEncoder(w).Encode(regionalAccountResponse{AccountRef: accountRef, ClientPassword: "secret-is-not-returned", Ports: "443", PublicIP: "203.0.113.10", ExpiresAt: expires.Unix(), Status: "active"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/accounts/"+accountRef+"/connection":
			_ = json.NewEncoder(w).Encode(regionalAccountResponse{AccountRef: accountRef, ClientPassword: "secret-is-not-returned", Ports: "443", ExpiresAt: expires.Unix(), Status: "active"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/accounts/deactivate":
			var request regionalAccountRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil { t.Fatal(err) }
			if request.AccountRef != accountRef { t.Fatalf("unexpected account reference: %s", request.AccountRef) }
			_ = json.NewEncoder(w).Encode(map[string]string{"account_ref": accountRef, "status": "disabled"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/accounts/activate":
			_ = json.NewEncoder(w).Encode(map[string]string{"account_ref": accountRef, "status": "active"})
		default:
			t.Fatalf("unexpected regional request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client := &RegionalAccountAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: server.URL, BearerToken: token}},
		HTTPClient: server.Client(),
	}
	provisioned, err := client.ProvisionAccount(context.Background(), "de-frankfurt", accountRef, expires)
	if err != nil { t.Fatal(err) }
	if provisioned.Status != "active" || provisioned.Ports != "443" || provisioned.AccountRef != accountRef { t.Fatalf("unexpected provision result: %+v", provisioned) }
	if strings.Contains(provisioned.Ports, "secret-is-not-returned") { t.Fatal("credential leaked into public status") }
	connected, err := client.AccountStatus(context.Background(), "de-frankfurt", accountRef)
	if err != nil || connected.Status != "active" { t.Fatalf("account status=%+v err=%v", connected, err) }
	if err := client.SetAccountActive(context.Background(), "de-frankfurt", accountRef, false); err != nil { t.Fatal(err) }
	if err := client.SetAccountActive(context.Background(), "de-frankfurt", accountRef, true); err != nil { t.Fatal(err) }
}

func TestRegionalAccountAgentRejectsMismatchedProvisionResponse(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(regionalAccountResponse{
			AccountRef: "123e4567-e89b-12d3-a456-426614174001", ClientPassword: "secret",
			Ports: "443", ExpiresAt: time.Now().Add(time.Hour).Unix(), Status: "active",
		})
	}))
	defer server.Close()
	client := &RegionalAccountAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: server.URL, BearerToken: strings.Repeat("t", 32)}},
		HTTPClient: server.Client(),
	}
	_, err := client.ProvisionAccount(context.Background(), "de-frankfurt", "123e4567-e89b-12d3-a456-426614174000", time.Now().Add(time.Hour))
	if err == nil { t.Fatal("mismatched account response was accepted") }
}

func TestRegionalAccountAgentRejectsExpiredAndInvalidRequests(t *testing.T) {
	client := &RegionalAccountAgentHTTPClient{Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: "https://agent.example", BearerToken: strings.Repeat("t", 32)}}}
	if _, err := client.ProvisionAccount(context.Background(), "de-frankfurt", "123e4567-e89b-12d3-a456-426614174000", time.Now().Add(-time.Minute)); err == nil {
		t.Fatal("expired account provisioning request was accepted")
	}
	if _, err := client.AccountStatus(context.Background(), "de-frankfurt", "not-a-uuid"); err == nil {
		t.Fatal("invalid account reference was accepted")
	}
	if err := client.SetAccountActive(context.Background(), "invalid region", "123e4567-e89b-12d3-a456-426614174000", false); err == nil {
		t.Fatal("invalid region id was accepted")
	}
}

func TestRegionalAccountAgentSupportsPerpetualExpiry(t *testing.T) {
	const token = "tttttttttttttttttttttttttttttttt"
	const accountRef = "123e4567-e89b-12d3-a456-426614174000"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token { t.Fatal("missing regional bearer token") }
		if r.Method == http.MethodPost && r.URL.Path == "/v1/accounts/provision" {
			var request regionalAccountRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil { t.Fatal(err) }
			if request.AccountRef != accountRef || request.ExpiresAt != 0 { t.Fatalf("perpetual expiry was not sent as zero: %+v", request) }
			_ = json.NewEncoder(w).Encode(regionalAccountResponse{AccountRef:accountRef,ClientPassword:"secret",Ports:"443",Status:"active",ExpiresAt:0})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/accounts/"+accountRef+"/connection" {
			_ = json.NewEncoder(w).Encode(regionalAccountResponse{AccountRef:accountRef,ClientPassword:"secret",Ports:"443",Status:"active",ExpiresAt:0})
			return
		}
		t.Fatalf("unexpected request %s %s",r.Method,r.URL.Path)
	}))
	defer server.Close()
	client:=&RegionalAccountAgentHTTPClient{Resolver:staticRegionalResolver{target:RegionalAgentTarget{BaseURL:server.URL,BearerToken:token}},HTTPClient:server.Client()}
	provisioned,err:=client.ProvisionAccount(context.Background(),"de-frankfurt",accountRef,time.Time{})
	if err!=nil { t.Fatal(err) }
	if !provisioned.ExpiresAt.IsZero() { t.Fatalf("perpetual expiry must remain zero: %v",provisioned.ExpiresAt) }
	verified,err:=client.AccountStatus(context.Background(),"de-frankfurt",accountRef)
	if err!=nil { t.Fatal(err) }
	if !verified.ExpiresAt.IsZero() { t.Fatalf("verified perpetual expiry must remain zero: %v",verified.ExpiresAt) }
}

func TestRegionalAccountAgentSetsAccountSpeedLimit(t *testing.T) {
	const token = "tttttttttttttttttttttttttttttttt"
	const accountID = "123e4567-e89b-12d3-a456-426614174000"
	const deviceID = "123e4567-e89b-12d3-a456-426614174001"
	const operationID = "123e4567-e89b-12d3-a456-426614174002"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/accounts/"+accountID+"/speed-limit" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token { t.Fatal("missing regional bearer token") }
		var request regionalAccountSpeedPolicyRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil { t.Fatal(err) }
		if request.OperationID != operationID || request.DeviceID != deviceID || request.SpeedMbps != 0.1 {
			t.Fatalf("unexpected speed policy request: %+v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(regionalAccountSpeedPolicyResponse{
			AccountRef: accountID, OperationID: operationID, State: "committed",
			SpeedMbps: 0.1, AppliedDevices: intPointerForTest(4),
		})
	}))
	defer server.Close()
	client := &RegionalAccountAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: server.URL, BearerToken: token}},
		HTTPClient: server.Client(),
	}
	result, err := client.SetAccountSpeedLimit(context.Background(), "de-frankfurt",
		strings.ToUpper(accountID), strings.ToUpper(deviceID), strings.ToUpper(operationID), 0.1)
	if err != nil { t.Fatal(err) }
	if result.State != "committed" || result.AppliedDevices == nil || *result.AppliedDevices != 4 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRegionalAccountAgentRejectsMismatchedSpeedPolicyResult(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(regionalAccountSpeedPolicyResponse{
			AccountRef: "123e4567-e89b-12d3-a456-426614174000",
			OperationID: "123e4567-e89b-12d3-a456-426614174002",
			State: "prepared", SpeedMbps: 0.2,
		})
	}))
	defer server.Close()
	client := &RegionalAccountAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: server.URL, BearerToken: strings.Repeat("t", 32)}},
		HTTPClient: server.Client(),
	}
	_, err := client.SetAccountSpeedLimit(context.Background(), "de-frankfurt",
		"123e4567-e89b-12d3-a456-426614174000",
		"123e4567-e89b-12d3-a456-426614174001",
		"123e4567-e89b-12d3-a456-426614174002", 0.1)
	if err == nil { t.Fatal("mismatched or uncommitted speed policy result was accepted") }
}

func TestRegionalAccountAgentRejectsInvalidSpeedPolicyInput(t *testing.T) {
	client := &RegionalAccountAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: "https://agent.example", BearerToken: strings.Repeat("t", 32)}},
	}
	valid := "123e4567-e89b-12d3-a456-426614174000"
	if _, err := client.SetAccountSpeedLimit(context.Background(), "de-frankfurt", valid, valid, valid, 0.099); err == nil {
		t.Fatal("speed below the supported three-decimal precision was accepted")
	}
	if _, err := client.SetAccountSpeedLimit(context.Background(), "de-frankfurt", valid, valid, "not-a-uuid", 0.1); err == nil {
		t.Fatal("invalid operation ID was accepted")
	}
	if _, err := client.SetAccountSpeedLimit(context.Background(), "invalid region", valid, valid, valid, 0.1); err == nil {
		t.Fatal("invalid region was accepted")
	}
}

func intPointerForTest(value int) *int { return &value }
