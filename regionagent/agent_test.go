package regionagent

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

type testExecutor struct{}
func(testExecutor) Execute(context.Context,[]string)(AdminResponse,error){ return AdminResponse{},nil }

func TestDerivedClientPassword(t *testing.T) {
 key:=[]byte(strings.Repeat("k",32))
 account:="123e4567-e89b-12d3-a456-426614174000"
 one:=deriveClientPassword(key,account)
 if len(one)!=16||one!=deriveClientPassword(key,account){t.Fatalf("derived password is not stable")}
 for _,r:=range one{if !strings.ContainsRune(passwordAlphabet,r){t.Fatalf("invalid character %q",r)}}
 if one==deriveClientPassword(key,"123e4567-e89b-12d3-a456-426614174001"){t.Fatal("different accounts share a password")}
}

func TestValidAccountRef(t *testing.T) {
 if !validAccountRef("123e4567-e89b-12d3-a456-426614174000"){t.Fatal("valid UUID rejected")}
 if validAccountRef("not-a-uuid"){t.Fatal("invalid UUID accepted")}
}

func TestCapabilitiesRequireAuthentication(t *testing.T) {
 handler,err:=NewHandler(Config{RegionID:"eu-central-1",AuthToken:strings.Repeat("t",32),AccountKey:[]byte(strings.Repeat("k",32)),ConfigDir:"/unused",AdminBinary:"/unused"},testExecutor{})
 if err!=nil{t.Fatal(err)}
 request:=httptest.NewRequest(http.MethodGet,"/v1/capabilities",nil)
 response:=httptest.NewRecorder()
 handler.ServeHTTP(response,request)
 if response.Code!=http.StatusUnauthorized{t.Fatalf("unauthenticated status=%d",response.Code)}
}

func TestCapabilitiesDoNotAdvertiseUnverifiedAdapters(t *testing.T) {
 token:=strings.Repeat("t",32)
 handler,err:=NewHandler(Config{RegionID:"eu-central-1",AuthToken:token,AccountKey:[]byte(strings.Repeat("k",32)),ConfigDir:"/unused",AdminBinary:"/unused"},testExecutor{})
 if err!=nil{t.Fatal(err)}
 request:=httptest.NewRequest(http.MethodGet,"/v1/capabilities",nil)
 request.Header.Set("Authorization","Bearer "+token)
 response:=httptest.NewRecorder()
 handler.ServeHTTP(response,request)
 if response.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",response.Code,response.Body.String())}
 var got CapabilityResponse
 if err:=json.Unmarshal(response.Body.Bytes(),&got);err!=nil{t.Fatal(err)}
 if got.RegionID!="eu-central-1"||got.AgentVersion!=AgentVersion||got.ContractVersion!=ContractVersion{t.Fatalf("unexpected metadata: %+v",got)}
 if got.Protocols==nil||len(got.Protocols)!=0{t.Fatalf("unverified adapters must not be advertised: %+v",got.Protocols)}
 if response.Header().Get("Cache-Control")!="no-store"{t.Fatal("capability response must not be cached")}
}
