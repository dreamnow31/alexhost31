package accountapi

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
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
 op:=ClientConfigOperation{OperationID:"op-1",ConfigurationID:"cfg-1",AccountID:"acct-1",DeviceID:"dev-1",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,Payload:json.RawMessage(`{}`)}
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
  case "/v1/configurations/cfg-1/prepare":
   if r.Method!=http.MethodPost{t.Fatalf("method=%s",r.Method)}
   var in regionalOperationRequest
   if err:=json.NewDecoder(r.Body).Decode(&in);err!=nil{t.Fatal(err)}
   if in.OperationID!="op-1"||in.ProtocolMode!="srtp-wrap-a"{t.Fatalf("unexpected operation metadata: %+v",in)}
   _,_=w.Write([]byte(`{"operation_id":"op-1","configuration_id":"cfg-1","config_version":1,"status":"prepared","adapter_version":"test-1"}`))
  default:t.Fatalf("unexpected endpoint %s",r.URL.Path)
  }
 }))
 defer server.Close()
 c:=RegionalAgentHTTPClient{Resolver:staticRegionalResolver{target:RegionalAgentTarget{BaseURL:server.URL,BearerToken:token}},HTTPClient:server.Client()}
 op:=ClientConfigOperation{OperationID:"op-1",ConfigurationID:"cfg-1",AccountID:"acct-1",DeviceID:"dev-1",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,Payload:json.RawMessage(`{"reason":"user_requested"}`)}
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
  case "/v1/configurations/cfg-1/prepare":
   _,_=w.Write([]byte(`{"operation_id":"op-1","configuration_id":"cfg-1","config_version":1,"status":"prepared","adapter_version":"unverified-1"}`))
  default: t.Fatalf("unexpected endpoint %s",r.URL.Path)
  }
 }))
 defer server.Close()
 c:=RegionalAgentHTTPClient{Resolver:staticRegionalResolver{target:RegionalAgentTarget{BaseURL:server.URL,BearerToken:token}},HTTPClient:server.Client()}
 op:=ClientConfigOperation{OperationID:"op-1",ConfigurationID:"cfg-1",AccountID:"acct-1",DeviceID:"dev-1",RegionID:"eu1",ProtocolMode:"srtp-wrap-a",Type:ClientConfigPrepare,ConfigVersion:1,Payload:json.RawMessage(`{}`)}
 code,err:=c.ExecuteClientConfigOperation(context.Background(),op)
 if err==nil||code!="regional_response_mismatch"{t.Fatalf("expected adapter version mismatch, got code=%q err=%v",code,err)}
}
