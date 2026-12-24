package accountapi

import (
 "database/sql"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func TestRegionHealth(t *testing.T){
 now:=time.Date(2026,12,23,12,0,0,0,time.UTC)
 cases:=[]struct{name string;last sql.NullTime;enabled bool;wantStatus string;wantOnline bool}{
  {"fresh",sql.NullTime{Time:now.Add(-time.Minute),Valid:true},true,"online",true},
  {"stale",sql.NullTime{Time:now.Add(-3*time.Minute),Valid:true},true,"offline",false},
  {"missing",sql.NullTime{},true,"offline",false},
  {"disabled",sql.NullTime{Time:now,Valid:true},false,"offline",false},
  {"future clock",sql.NullTime{Time:now.Add(time.Minute),Valid:true},true,"offline",false},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){got,online:=regionHealth(tc.last,tc.enabled,now);if got!=tc.wantStatus||online!=tc.wantOnline{t.Fatalf("regionHealth()=(%q,%v), want (%q,%v)",got,online,tc.wantStatus,tc.wantOnline)}})}
}

func TestValidateRegionHeartbeat(t *testing.T){
 valid:=RegionHeartbeat{LoadPercent:75,ActiveClients:75,CapacityClients:100,AgentVersion:"23.1"}
 if err:=validateRegionHeartbeat(valid);err!=nil{t.Fatalf("valid heartbeat rejected: %v",err)}
 cases:=[]RegionHeartbeat{
  {LoadPercent:-1,ActiveClients:0,CapacityClients:10},
  {LoadPercent:101,ActiveClients:0,CapacityClients:10},
  {LoadPercent:0,ActiveClients:-1,CapacityClients:10},
  {LoadPercent:0,ActiveClients:11,CapacityClients:10},
  {LoadPercent:0,ActiveClients:0,CapacityClients:-1},
  {LoadPercent:0,ActiveClients:0,CapacityClients:10,AgentVersion:string(make([]byte,65))},
 }
 for i,h:=range cases{if err:=validateRegionHeartbeat(h);err==nil{t.Errorf("case %d: expected validation error",i)}}
}

type customerRegionsHTTPStore struct {
	AccountStore
	regions []Region
	binding RegionBinding
	bindingErr error
}
func (s customerRegionsHTTPStore) ListRegions()([]Region,error) { return s.regions,nil }
func (s customerRegionsHTTPStore) RegionForToken(string)(RegionBinding,error) {
	if s.bindingErr!=nil { return RegionBinding{},s.bindingErr }
	return s.binding,nil
}
func (s customerRegionsHTTPStore) RecordRegionHeartbeat(string,string,RegionHeartbeat) error { return nil }

func TestAccountRegionsEndpointReturnsChoicesAndCurrentBinding(t *testing.T) {
	_,baseStore:=testAPI(t)
	token,err:=baseStore.Authenticate("test.user","correct-horse-battery-42")
	if err!=nil { t.Fatal(err) }
	store:=customerRegionsHTTPStore{
		AccountStore:baseStore,
		regions:[]Region{{ID:"de-frankfurt",DisplayName:"Frankfurt",CountryCode:"DE",Status:"online",Available:true,LoadPercent:21,ActiveClients:10,CapacityClients:100}},
		binding:RegionBinding{RegionID:"de-frankfurt",DisplayName:"Frankfurt",CountryCode:"DE",Status:"active"},
	}
	handler:=NewHTTPHandler(store)
	request:=httptest.NewRequest(http.MethodGet,"/api/v1/account/regions",nil)
	request.Header.Set("Authorization","Bearer "+token)
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	if response.Code!=http.StatusOK { t.Fatalf("status=%d body=%s",response.Code,response.Body.String()) }
	body:=response.Body.String()
	for _,expected:=range []string{"\"regions\"","\"current_region\"","de-frankfurt","\"heartbeat_ttl_seconds\":120"} {
		if !strings.Contains(body,expected) { t.Fatalf("response missing %s: %s",expected,body) }
	}
	for _,forbidden:=range []string{"\"api_base_url\"","\"agent_token\"","\"bearer_token\""} {
		if strings.Contains(body,forbidden) { t.Fatalf("private region field %s leaked: %s",forbidden,body) }
	}
}

func TestAccountRegionsEndpointAllowsNoCurrentBinding(t *testing.T) {
	_,baseStore:=testAPI(t)
	token,err:=baseStore.Authenticate("test.user","correct-horse-battery-42")
	if err!=nil { t.Fatal(err) }
	store:=customerRegionsHTTPStore{AccountStore:baseStore,regions:[]Region{{ID:"nl-amsterdam",DisplayName:"Amsterdam",CountryCode:"NL",Status:"online",Available:true}},bindingErr:ErrRegionBindingNotFound}
	handler:=NewHTTPHandler(store)
	request:=httptest.NewRequest(http.MethodGet,"/api/v1/account/regions",nil)
	request.Header.Set("Authorization","Bearer "+token)
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	if response.Code!=http.StatusOK || !strings.Contains(response.Body.String(),"\"current_region\":null") {
		t.Fatalf("status=%d body=%s",response.Code,response.Body.String())
	}
}

func TestAccountRegionsEndpointRequiresAuthentication(t *testing.T) {
	_,baseStore:=testAPI(t)
	handler:=NewHTTPHandler(customerRegionsHTTPStore{AccountStore:baseStore})
	request:=httptest.NewRequest(http.MethodGet,"/api/v1/account/regions",nil)
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	if response.Code!=http.StatusUnauthorized { t.Fatalf("status=%d body=%s",response.Code,response.Body.String()) }
}
