package regionagent

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

type fakeClientConfigAdapter struct{ calls int; fail bool; responseVersion string; responseStatus string }
func(f *fakeClientConfigAdapter)Capabilities()[]AdapterCapability{return []AdapterCapability{{Mode:"srtp-wrap-a",AdapterVersion:"test-1",Verified:true}}}
func(f *fakeClientConfigAdapter)Execute(_ context.Context,operation string,in ClientConfigurationOperation)(ClientConfigurationOperationResult,error){
 f.calls++
 if f.fail{return ClientConfigurationOperationResult{},context.DeadlineExceeded}
 version:=f.responseVersion;if version==""{version="test-1"}
 status:=f.responseStatus;if status==""{status=operation+"d"}
 return ClientConfigurationOperationResult{Status:status,AdapterVersion:version},nil
}
func configAgent(t *testing.T,adapter ClientConfigurationAdapter)(http.Handler,string){
 t.Helper();token:=strings.Repeat("t",32)
 h,err:=NewHandler(Config{RegionID:"eu1",AuthToken:token,AccountKey:[]byte(strings.Repeat("k",32)),ConfigDir:"/unused",AdminBinary:"/unused",ClientConfigAdapter:adapter},testExecutor{})
 if err!=nil{t.Fatal(err)}
 return h,token
}
func validAgentOperation()ClientConfigurationOperation{return ClientConfigurationOperation{
 OperationID:"123e4567-e89b-12d3-a456-426614174000",
 ConfigurationID:"123e4567-e89b-12d3-a456-426614174001",
 AccountID:"123e4567-e89b-12d3-a456-426614174002",
 DeviceID:"123e4567-e89b-12d3-a456-426614174003",
 RegionID:"eu1",ProtocolMode:"srtp-wrap-a",ConfigVersion:1,
 Metadata:json.RawMessage(`{"reason":"user_requested"}`),
}}
func TestClientConfigOperationRequiresInstalledAdapter(t *testing.T){
 h,token:=configAgent(t,nil);in:=validAgentOperation();body,_:=json.Marshal(in)
 req:=httptest.NewRequest(http.MethodPost,"/v1/configurations/"+in.ConfigurationID+"/prepare",strings.NewReader(string(body)))
 req.Header.Set("Authorization","Bearer "+token);res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusNotImplemented{t.Fatalf("expected 501, got %d: %s",res.Code,res.Body.String())}
}
func TestClientConfigOperationDispatchesVerifiedAdapter(t *testing.T){
 adapter:=&fakeClientConfigAdapter{};h,token:=configAgent(t,adapter);in:=validAgentOperation();body,_:=json.Marshal(in)
 req:=httptest.NewRequest(http.MethodPost,"/v1/configurations/"+in.ConfigurationID+"/prepare",strings.NewReader(string(body)))
 req.Header.Set("Authorization","Bearer "+token);res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusOK||adapter.calls!=1{t.Fatalf("unexpected result status=%d calls=%d body=%s",res.Code,adapter.calls,res.Body.String())}
 var got map[string]any;if err:=json.Unmarshal(res.Body.Bytes(),&got);err!=nil{t.Fatal(err)}
 if got["operation_id"]!=in.OperationID||got["status"]!="prepared"{t.Fatalf("unexpected response: %+v",got)}
}
func TestClientConfigOperationRejectsMismatchedAdapterVersion(t *testing.T){
 adapter:=&fakeClientConfigAdapter{responseVersion:"unexpected-version"};h,token:=configAgent(t,adapter);in:=validAgentOperation();body,_:=json.Marshal(in)
 req:=httptest.NewRequest(http.MethodPost,"/v1/configurations/"+in.ConfigurationID+"/prepare",strings.NewReader(string(body)))
 req.Header.Set("Authorization","Bearer "+token);res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusBadGateway||adapter.calls!=1{t.Fatalf("mismatched adapter version accepted: status=%d calls=%d body=%s",res.Code,adapter.calls,res.Body.String())}
}
func TestClientConfigOperationRejectsUnverifiedMode(t *testing.T){
 adapter:=&fakeClientConfigAdapter{};h,token:=configAgent(t,adapter);in:=validAgentOperation();in.ProtocolMode="csqtt";body,_:=json.Marshal(in)
 req:=httptest.NewRequest(http.MethodPost,"/v1/configurations/"+in.ConfigurationID+"/prepare",strings.NewReader(string(body)))
 req.Header.Set("Authorization","Bearer "+token);res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusConflict||adapter.calls!=0{t.Fatalf("unverified mode was dispatched: status=%d calls=%d",res.Code,adapter.calls)}
}
func TestClientConfigOperationRejectsUnsafeMetadata(t *testing.T){
 in:=validAgentOperation()
 for _,payload:=range []string{`{"private_key":"secret"}`,`{"reason":{"nested":true}}`,`[]`,`null`}{
  in.Metadata=json.RawMessage(payload)
  if validClientConfigurationOperation(in,"eu1",in.ConfigurationID){t.Fatalf("unsafe metadata accepted: %s",payload)}
 }
}
func TestCapabilitiesAdvertiseOnlyInjectedAdapter(t *testing.T){
 adapter:=&fakeClientConfigAdapter{};h,token:=configAgent(t,adapter)
 req:=httptest.NewRequest(http.MethodGet,"/v1/capabilities",nil);req.Header.Set("Authorization","Bearer "+token)
 res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 var got CapabilityResponse;if err:=json.Unmarshal(res.Body.Bytes(),&got);err!=nil{t.Fatal(err)}
 if len(got.Protocols)!=1||!got.Protocols[0].Verified||got.Protocols[0].Mode!="srtp-wrap-a"{t.Fatalf("unexpected capabilities: %+v",got.Protocols)}
}

func TestClientConfigOperationRejectsStatusForDifferentOperation(t *testing.T){
 adapter:=&fakeClientConfigAdapter{responseStatus:"active"}
 h,token:=configAgent(t,adapter);in:=validAgentOperation();body,_:=json.Marshal(in)
 req:=httptest.NewRequest(http.MethodPost,"/v1/configurations/"+in.ConfigurationID+"/prepare",strings.NewReader(string(body)))
 req.Header.Set("Authorization","Bearer "+token);res:=httptest.NewRecorder();h.ServeHTTP(res,req)
 if res.Code!=http.StatusBadGateway||adapter.calls!=1{
  t.Fatalf("operation-incompatible status accepted: status=%d calls=%d body=%s",res.Code,adapter.calls,res.Body.String())
 }
}

func TestClientConfigurationOperationStatusContract(t *testing.T){
 cases:=[]struct{operation,status string;want bool}{
  {"prepare","prepared",true},{"prepare","already_prepared",true},{"prepare","pending",false},
  {"prepare","active",false},{"validate","validated",true},{"validate","already_validated",true},{"validate","pending",false},
  {"activate","active",true},{"activate","already_active",true},{"activate","pending",false},
  {"deactivate","deactivated",true},{"deactivate","already_deactivated",true},{"deactivate","pending",false},
  {"revoke","revoked",true},{"revoke","already_revoked",true},{"revoke","pending",false},
  {"status","expired",true},{"status","failed",true},{"status","pending",true},
  {"status","already_active",false},{"unknown","pending",false},
 }
 for _,tc:=range cases{
  if got:=validClientConfigurationOperationStatus(tc.operation,tc.status);got!=tc.want{
   t.Errorf("status contract (%s,%s)=%v want %v",tc.operation,tc.status,got,tc.want)
  }
 }
}
