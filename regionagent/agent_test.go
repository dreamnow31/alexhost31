package regionagent

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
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
 if !validAccountRef("123E4567-E89B-12D3-A456-426614174000"){t.Fatal("uppercase valid UUID rejected")}
 if validAccountRef("not-a-uuid"){t.Fatal("invalid UUID accepted")}
 for _, value := range []string{
  " 123e4567-e89b-12d3-a456-426614174000",
  "123e4567-e89b-12d3-a456-426614174000 ",
  "\t123e4567-e89b-12d3-a456-426614174000",
  "123e4567-e89b-12d3-a456-426614174000\n",
 } {
  if validAccountRef(value) { t.Fatalf("non-canonical account reference %q accepted", value) }
 }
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

type recordingExecutor struct {
	calls [][]string
	responses []AdminResponse
}
func (e *recordingExecutor) Execute(_ context.Context,args []string)(AdminResponse,error) {
	e.calls=append(e.calls,append([]string(nil),args...))
	if len(e.responses)==0 { return AdminResponse{OK:true},nil }
	response:=e.responses[0]
	e.responses=e.responses[1:]
	return response,nil
}

func TestProvisionPerpetualAccountUsesZeroExpiry(t *testing.T) {
	key:=[]byte(strings.Repeat("k",32))
	account:="123e4567-e89b-12d3-a456-426614174000"
	password:=deriveClientPassword(key,account)
	executor:=&recordingExecutor{responses:[]AdminResponse{
		{OK:true,Passwords:nil},
		{OK:true},
		{OK:true,Password:&AdminPassword{Password:password,Ports:"wg",Status:"active",ExpiresAt:0}},
	}}
	handler,err:=NewHandler(Config{RegionID:"eu-central-1",AuthToken:strings.Repeat("t",32),AccountKey:key,ConfigDir:"/unused",AdminBinary:"/unused"},executor)
	if err!=nil { t.Fatal(err) }
	request:=httptest.NewRequest(http.MethodPost,"/v1/accounts/provision",strings.NewReader(`{"account_ref":"123e4567-e89b-12d3-a456-426614174000","expires_at":0}`))
	request.Header.Set("Authorization","Bearer "+strings.Repeat("t",32))
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	if response.Code!=http.StatusOK { t.Fatalf("status=%d body=%s",response.Code,response.Body.String()) }
	if !strings.Contains(response.Body.String(),`"expires_at":0`) { t.Fatalf("perpetual expiry not returned: %s",response.Body.String()) }
	found:=false
	for _,args:=range executor.calls {
		for _,arg:=range args { if arg=="--expires-at=0" { found=true } }
	}
	if !found { t.Fatalf("perpetual expiry was not passed to WDTT admin: %#v",executor.calls) }
}

func TestProvisionRejectsNegativeExpiry(t *testing.T) {
	token:=strings.Repeat("t",32)
	executor:=&recordingExecutor{}
	handler,err:=NewHandler(Config{RegionID:"eu-central-1",AuthToken:token,AccountKey:[]byte(strings.Repeat("k",32)),ConfigDir:"/unused",AdminBinary:"/unused"},executor)
	if err!=nil { t.Fatal(err) }
	request:=httptest.NewRequest(http.MethodPost,"/v1/accounts/provision",strings.NewReader(`{"account_ref":"123e4567-e89b-12d3-a456-426614174000","expires_at":-1}`))
	request.Header.Set("Authorization","Bearer "+token)
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	if response.Code!=http.StatusBadRequest { t.Fatalf("status=%d body=%s",response.Code,response.Body.String()) }
	if len(executor.calls)!=0 { t.Fatalf("invalid expiry reached WDTT admin: %#v",executor.calls) }
}

func TestRenewExistingAccountAsPerpetualClearsExpiry(t *testing.T) {
	key:=[]byte(strings.Repeat("k",32))
	account:="123e4567-e89b-12d3-a456-426614174000"
	password:=deriveClientPassword(key,account)
	executor:=&recordingExecutor{responses:[]AdminResponse{
		{OK:true,Passwords:[]AdminPassword{{Password:password,ExpiresAt:time.Now().Add(24*time.Hour).Unix()}}},
		{OK:true},
		{OK:true},
		{OK:true,Password:&AdminPassword{Password:password,Ports:"wg",Status:"active",ExpiresAt:0}},
	}}
	agent:=&Handler{cfg:Config{AccountKey:key},executor:executor}
	accountResult,err:=agent.ensureAccount(context.Background(),account,0)
	if err!=nil { t.Fatal(err) }
	if accountResult.ExpiresAt!=0 { t.Fatalf("renewed account must be perpetual: %+v",accountResult) }
	found:=false
	for _,args:=range executor.calls {
		for _,arg:=range args { if arg=="--expires-at=0" { found=true } }
	}
	if !found { t.Fatalf("renewal did not clear expiry: %#v",executor.calls) }
}
