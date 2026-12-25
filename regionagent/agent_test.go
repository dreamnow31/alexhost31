package regionagent

import (
 "context"
 "encoding/json"
 "errors"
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

type recordingExecutor struct {
	calls [][]string
	responses []AdminResponse
	err error
}
func (e *recordingExecutor) Execute(_ context.Context,args []string)(AdminResponse,error) {
	e.calls=append(e.calls,append([]string(nil),args...))
	if e.err != nil { return AdminResponse{}, e.err }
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

func TestAccountConnectionReturnsCumulativeTrafficCounters(t *testing.T) {
	token := strings.Repeat("t", 32)
	account := "123e4567-e89b-12d3-a456-426614174000"
	password := deriveClientPassword([]byte(strings.Repeat("k", 32)), account)
	executor := &recordingExecutor{responses: []AdminResponse{{
		OK: true,
		Password: &AdminPassword{Password: password, Ports: "wg", Status: "active", DownBytes: 12345, UpBytes: 6789, BillingDownBytes: 11111, BillingUpBytes: 22222},
	}}}
	handler, err := NewHandler(Config{RegionID: "eu-central-1", AuthToken: token, AccountKey: []byte(strings.Repeat("k", 32)), ConfigDir: "/unused", AdminBinary: "/unused"}, executor)
	if err != nil { t.Fatal(err) }
	request := httptest.NewRequest(http.MethodGet, "/v1/accounts/"+account+"/connection", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("status=%d body=%s", response.Code, response.Body.String()) }
	var got AccountResponse
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil { t.Fatal(err) }
	if got.DownBytes != 12345 || got.UpBytes != 6789 { t.Fatalf("traffic counters=%d/%d, want 12345/6789", got.DownBytes, got.UpBytes) }
	if got.BillingDownBytes != 11111 || got.BillingUpBytes != 22222 { t.Fatalf("billing counters=%d/%d, want 11111/22222", got.BillingDownBytes, got.BillingUpBytes) }
	if got.ClientPassword == "" { t.Fatal("connection response omitted the account credential") }
}

func TestAccountConnectionDistinguishesMissingAccountFromAdminFailure(t *testing.T) {
	token := strings.Repeat("t", 32)
	account := "123e4567-e89b-12d3-a456-426614174000"
	newHandler := func(executor *recordingExecutor) http.Handler {
		handler, err := NewHandler(Config{RegionID: "eu-central-1", AuthToken: token, AccountKey: []byte(strings.Repeat("k", 32)), ConfigDir: "/unused", AdminBinary: "/unused"}, executor)
		if err != nil { t.Fatal(err) }
		return handler
	}
	for _, tc := range []struct {
		name string
		executor *recordingExecutor
		want int
	}{
		{name: "missing account", executor: &recordingExecutor{responses: []AdminResponse{{OK: true}}}, want: http.StatusNotFound},
		{name: "admin unavailable", executor: &recordingExecutor{err: errors.New("admin command unavailable")}, want: http.StatusBadGateway},
		{name: "invalid counters", executor: &recordingExecutor{responses: []AdminResponse{{OK: true, Password: &AdminPassword{Password: deriveClientPassword([]byte(strings.Repeat("k", 32)), account), Ports: "wg", Status: "active", DownBytes: -1}}}}, want: http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/v1/accounts/"+account+"/connection", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			newHandler(tc.executor).ServeHTTP(response, request)
			if response.Code != tc.want { t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.want) }
		})
	}
}
