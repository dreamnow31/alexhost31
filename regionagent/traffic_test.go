package regionagent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountTrafficEndpointReturnsAuthoritativeCountersWithoutCredential(t *testing.T) {
	token := strings.Repeat("t",32)
	key := []byte(strings.Repeat("k",32))
	accountRef := "123e4567-e89b-12d3-a456-426614174000"
	executor := &recordingExecutor{responses:[]AdminResponse{{
		OK:true,
		Password:&AdminPassword{
			Password:deriveClientPassword(key,accountRef),
			TrafficSessionID:"AbCdEf0123456789_-AbCd",
			TrafficGeneration:3,
			UpBytes:1200,
			DownBytes:3400,
		},
	}}}
	handler,err:=NewHandler(Config{RegionID:"de-frankfurt",AuthToken:token,AccountKey:key,ConfigDir:"/unused",AdminBinary:"/unused"},executor)
	if err!=nil { t.Fatal(err) }
	req:=httptest.NewRequest(http.MethodGet,"/v1/accounts/"+accountRef+"/traffic",nil)
	req.Header.Set("Authorization","Bearer "+token)
	rec:=httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
	body:=rec.Body.String()
	for _,expected:=range []string{
		`"account_ref":"123e4567-e89b-12d3-a456-426614174000"`,
		`"traffic_session_id":"AbCdEf0123456789_-AbCd"`,
		`"counter_generation":3`,
		`"uploaded_bytes":1200`,
		`"downloaded_bytes":3400`,
		`"observed_at"`,
	} {
		if !strings.Contains(body,expected) { t.Fatalf("response missing %s: %s",expected,body) }
	}
	for _,forbidden:=range []string{"client_password","password"} {
		if strings.Contains(body,forbidden) { t.Fatalf("traffic response leaked %s: %s",forbidden,body) }
	}
	if len(executor.calls)!=1 || len(executor.calls[0])!=2 || executor.calls[0][0]!="details" || executor.calls[0][1]!=deriveClientPassword(key,accountRef) {
		t.Fatalf("unexpected local admin invocation: %#v",executor.calls)
	}
}

func TestAccountTrafficEndpointRejectsInvalidAdminCounters(t *testing.T) {
	token:=strings.Repeat("t",32)
	key:=[]byte(strings.Repeat("k",32))
	accountRef:="123e4567-e89b-12d3-a456-426614174000"
	cases:=[]struct{name string;entry AdminPassword}{
		{"missing session",AdminPassword{TrafficGeneration:0,UpBytes:1,DownBytes:1}},
		{"negative generation",AdminPassword{TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficGeneration:-1,UpBytes:1,DownBytes:1}},
		{"negative upload",AdminPassword{TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficGeneration:0,UpBytes:-1,DownBytes:1}},
		{"negative download",AdminPassword{TrafficSessionID:"AbCdEf0123456789_-AbCd",TrafficGeneration:0,UpBytes:1,DownBytes:-1}},
	}
	for _,tc:=range cases {
		t.Run(tc.name,func(t *testing.T){
			executor:=&recordingExecutor{responses:[]AdminResponse{{OK:true,Password:&tc.entry}}}
			handler,err:=NewHandler(Config{RegionID:"de-frankfurt",AuthToken:token,AccountKey:key,ConfigDir:"/unused",AdminBinary:"/unused"},executor)
			if err!=nil { t.Fatal(err) }
			req:=httptest.NewRequest(http.MethodGet,"/v1/accounts/"+accountRef+"/traffic",nil)
			req.Header.Set("Authorization","Bearer "+token)
			rec:=httptest.NewRecorder()
			handler.ServeHTTP(rec,req)
			if rec.Code!=http.StatusNotFound { t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String()) }
		})
	}
}

func TestAccountTrafficEndpointRequiresAuthentication(t *testing.T) {
	token:=strings.Repeat("t",32)
	handler,err:=NewHandler(Config{RegionID:"de-frankfurt",AuthToken:token,AccountKey:[]byte(strings.Repeat("k",32)),ConfigDir:"/unused",AdminBinary:"/unused"},&recordingExecutor{})
	if err!=nil { t.Fatal(err) }
	req:=httptest.NewRequest(http.MethodGet,"/v1/accounts/123e4567-e89b-12d3-a456-426614174000/traffic",nil)
	rec:=httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusUnauthorized { t.Fatalf("status=%d",rec.Code) }
}
