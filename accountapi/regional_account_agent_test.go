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
			_ = json.NewEncoder(w).Encode(regionalAccountResponse{AccountRef: accountRef, ClientPassword: "secret-is-not-returned", Ports: "443", PublicIP: "203.0.113.10", ExpiresAt: expires.Unix(), Status: "active", DownBytes: 12345, UpBytes: 6789, BillingDownBytes: 11111, BillingUpBytes: 22222})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/accounts/"+accountRef+"/connection":
			_ = json.NewEncoder(w).Encode(regionalAccountResponse{AccountRef: accountRef, ClientPassword: "secret-is-not-returned", Ports: "443", ExpiresAt: expires.Unix(), Status: "active", DownBytes: 12345, UpBytes: 6789, BillingDownBytes: 11111, BillingUpBytes: 22222})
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
	if provisioned.DownBytes != 12345 || provisioned.UpBytes != 6789 { t.Fatalf("unexpected provision traffic counters: %+v", provisioned) }
	if provisioned.BillingDownBytes != 11111 || provisioned.BillingUpBytes != 22222 { t.Fatalf("unexpected billing traffic counters: %+v", provisioned) }
	if strings.Contains(provisioned.Ports, "secret-is-not-returned") { t.Fatal("credential leaked into public status") }
	connected, err := client.AccountStatus(context.Background(), "de-frankfurt", accountRef)
	if err != nil || connected.Status != "active" { t.Fatalf("account status=%+v err=%v", connected, err) }
	if connected.DownBytes != 12345 || connected.UpBytes != 6789 { t.Fatalf("unexpected account traffic counters: %+v", connected) }
	if connected.BillingDownBytes != 11111 || connected.BillingUpBytes != 22222 { t.Fatalf("unexpected billing traffic counters: %+v", connected) }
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

func TestRegionalAccountAgentRejectsNegativeTrafficCounters(t *testing.T) {
	const token = "tttttttttttttttttttttttttttttttt"
	const accountRef = "123e4567-e89b-12d3-a456-426614174000"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(regionalAccountResponse{
			AccountRef: accountRef, ClientPassword: "secret", Ports: "443",
			Status: "active", DownBytes: 0, UpBytes: 0, BillingDownBytes: -1, BillingUpBytes: 0,
		})
	}))
	defer server.Close()
	client := &RegionalAccountAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: server.URL, BearerToken: token}},
		HTTPClient: server.Client(),
	}
	if _, err := client.AccountStatus(context.Background(), "de-frankfurt", accountRef); err == nil {
		t.Fatal("negative regional traffic counter was accepted")
	}
}
