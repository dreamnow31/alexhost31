package accountapi

import (
 "context"\n "crypto/tls"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"\n "time"
)

type staticRegionalResolver struct{ target RegionalAgentTarget; err error }
func(r staticRegionalResolver)ResolveRegionalAgent(context.Context,string)(RegionalAgentTarget,error){return r.target,r.err}

func TestRegionalAgentHTTPClientRequiresVerifiedAdapter(t *testing.T){
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path!="/v1/capabilities"{t.Fatalf("unexpected path %s",r.URL.Path)}
  if r.Header.Get("Authorization")!="Bearer "+strings.Repeat("t",32){t.Fatal("missing bearer auth")}
  w.Header().Set("Content-Type","application/json")
  _,_=w.Write([]byte(`{"region_id":"eu1","agent_version":"1.0","contract_version":"1","protocols":[]}`))
 }))
 defer server.Close()
 c:=RegionalAgentHTTPClient{Resolver:staticRegionalResolver{target:RegionalAgentTarget{BaseURL:server.URL,BearerToken:strings.Repeat("t",32)}},HTTPClient:server.Client()}
 op:=ClientConfigOperation{OperationID:"123e4567-e89b-12d3-a456-426614174000",ConfigurationID:"123e4567-e89b-12d3-a456-426614174001",AccountID:"123e4567-e89b-12d3-a456-426614174002",DeviceID:"123e4567-e89b-12d3-a456-426614174003",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,Payload:json.RawMessage(`{}`)}
 code,err:=c.ExecuteClientConfigOperation(context.Background(),op)
 if err==nil||code!="regional_protocol_not_verified"{t.Fatalf("expected fail-closed protocol check, got code=%q err=%v",code,err)}
}

func TestRegionalAgentHTTPClientExecutesVerifiedOperation(t *testing.T){
 token:=strings.Repeat("t",32)
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("Authorization")!="Bearer "+token{t.Fatal("authorization header missing")}
  w.Header().Set("Content-Type","application/json")
  switch r.URL.Path{
  case "/v1/capabilities":
   _,_=w.Write([]byte(`{"region_id":"eu1","agent_version":"1.0","contract_version":"1","protocols":[{"mode":"srtp-wrap-a","adapter_version":"test-1","verified":true}]}`))
  case "/v1/configurations/123e4567-e89b-12d3-a456-426614174001/prepare":
   if r.Method!=http.MethodPost{t.Fatalf("method=%s",r.Method)}
   var in regionalOperationRequest
   if err:=json.NewDecoder(r.Body).Decode(&in);err!=nil{t.Fatal(err)}
   if in.OperationID!="123e4567-e89b-12d3-a456-426614174000"||in.ProtocolMode!="srtp-wrap-a"{t.Fatalf("unexpected operation metadata: %+v",in)}
   _,_=w.Write([]byte(`{"operation_id":"123e4567-e89b-12d3-a456-426614174000","configuration_id":"123e4567-e89b-12d3-a456-426614174001","config_version":1,"status":"prepared","adapter_version":"test-1"}`))
  default:t.Fatalf("unexpected endpoint %s",r.URL.Path)
  }
 }))
 defer server.Close()
 c:=RegionalAgentHTTPClient{Resolver:staticRegionalResolver{target:RegionalAgentTarget{BaseURL:server.URL,BearerToken:token}},HTTPClient:server.Client()}
 op:=ClientConfigOperation{OperationID:"123e4567-e89b-12d3-a456-426614174000",ConfigurationID:"123e4567-e89b-12d3-a456-426614174001",AccountID:"123e4567-e89b-12d3-a456-426614174002",DeviceID:"123e4567-e89b-12d3-a456-426614174003",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,Payload:json.RawMessage(`{"reason":"user_requested"}`)}
 code,err:=c.ExecuteClientConfigOperation(context.Background(),op)
 if err!=nil||code!=""{t.Fatalf("operation failed: code=%q err=%v",code,err)}
}

func TestRegionalAgentTargetRejectsInsecureURL(t *testing.T){
 for _,raw:=range []string{"http://agent.example","https://user:pass@agent.example","https://agent.example?token=x","https://agent.example#fragment"}{
  if _,err:=validateRegionalAgentTarget(RegionalAgentTarget{BaseURL:raw,BearerToken:strings.Repeat("t",32)});err==nil{t.Fatalf("unsafe URL accepted: %s",raw)}
 }
}

func TestRegionalAgentHTTPClientRejectsAdapterVersionDowngrade(t *testing.T) {
 token:=strings.Repeat("t",32)
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Content-Type","application/json")
  switch r.URL.Path {
  case "/v1/capabilities":
   _,_=w.Write([]byte(`{"region_id":"eu1","agent_version":"1.0","contract_version":"1","protocols":[{"mode":"srtp-wrap-a","adapter_version":"verified-2","verified":true}]}`))
  case "/v1/configurations/123e4567-e89b-12d3-a456-426614174001/prepare":
   _,_=w.Write([]byte(`{"operation_id":"123e4567-e89b-12d3-a456-426614174000","configuration_id":"123e4567-e89b-12d3-a456-426614174001","config_version":1,"status":"prepared","adapter_version":"unverified-1"}`))
  default: t.Fatalf("unexpected endpoint %s",r.URL.Path)
  }
 }))
 defer server.Close()
 c:=RegionalAgentHTTPClient{Resolver:staticRegionalResolver{target:RegionalAgentTarget{BaseURL:server.URL,BearerToken:token}},HTTPClient:server.Client()}
 op:=ClientConfigOperation{OperationID:"123e4567-e89b-12d3-a456-426614174000",ConfigurationID:"123e4567-e89b-12d3-a456-426614174001",AccountID:"123e4567-e89b-12d3-a456-426614174002",DeviceID:"123e4567-e89b-12d3-a456-426614174003",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,Payload:json.RawMessage(`{}`)}
 code,err:=c.ExecuteClientConfigOperation(context.Background(),op)
 if err==nil||code!="regional_response_mismatch"{t.Fatalf("expected adapter version mismatch, got code=%q err=%v",code,err)}
}


func TestRegionalHTTPClientDisablesRedirectsAndBoundsTimeout(t *testing.T) {
	original := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	safe := regionalHTTPClient(original)
	if safe == original {
		t.Fatal("regional client policy must not mutate the caller's HTTP client")
	}
	if safe.Timeout <= 0 || safe.Timeout > 12*time.Second {
		t.Fatalf("regional HTTP timeout = %s, want a finite timeout no greater than 12s", safe.Timeout)
	}
	if err := safe.CheckRedirect(nil, nil); err != http.ErrUseLastResponse {
		t.Fatalf("redirect policy error = %v, want ErrUseLastResponse", err)
	}
	if original.Timeout != 0 {
		t.Fatal("regional policy unexpectedly mutated the caller's HTTP client")
	}
	transport, ok := safe.Transport.(*http.Transport)
	if !ok {
		t.Fatal("regional HTTP client must use a cloned standard transport")
	}
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Fatal("regional HTTP client must enforce TLS 1.2 or newer")
	}
}

func TestRegionalAgentHTTPClientDoesNotForwardBearerTokenAcrossRedirect(t *testing.T) {
	token := strings.Repeat("t", 32)
	redirectedRequests := make(chan struct{}, 1)
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectedRequests <- struct{}{}
		if r.Header.Get("Authorization") != "" {
			t.Error("bearer token was forwarded to redirect destination")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()

	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/capabilities" {
			t.Fatalf("unexpected source path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("source request did not contain regional bearer token")
		}
		http.Redirect(w, r, destination.URL+"/capture", http.StatusFound)
	}))
	defer source.Close()

	client := RegionalAgentHTTPClient{
		Resolver: staticRegionalResolver{target: RegionalAgentTarget{BaseURL: source.URL, BearerToken: token}},
		HTTPClient: source.Client(),
	}
	op := ClientConfigOperation{
		OperationID: "123e4567-e89b-12d3-a456-426614174000",
		ConfigurationID: "123e4567-e89b-12d3-a456-426614174001",
		AccountID: "123e4567-e89b-12d3-a456-426614174002",
		DeviceID: "123e4567-e89b-12d3-a456-426614174003",
		RegionID: "eu1", ProtocolMode: "srtp-wrap-a",
		Type: ClientConfigPrepare, ConfigVersion: 1, Payload: json.RawMessage(`{}`),
	}
	code, err := client.ExecuteClientConfigOperation(context.Background(), op)
	if err == nil || code != "regional_capability_check_failed" {
		t.Fatalf("redirect response should fail closed, got code=%q err=%v", code, err)
	}
	select {
	case <-redirectedRequests:
		t.Fatal("regional HTTP client followed a redirect")
	default:
	}
}
