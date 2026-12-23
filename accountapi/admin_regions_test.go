package accountapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testRegionAdminStore struct {
	*testAdminStore
	regions []AdminRegion
	lastInput AdminRegionInput
	rotated string
}

func (s *testRegionAdminStore) AdminRegions() ([]AdminRegion,error) {
	return append([]AdminRegion(nil),s.regions...),nil
}
func (s *testRegionAdminStore) CreateAdminRegion(in AdminRegionInput) (AdminRegion,string,error) {
	s.lastInput=in
	if len(s.regions)>0 && s.regions[0].ID==in.ID { return AdminRegion{},"",errors.New("duplicate") }
	item:=AdminRegion{ID:in.ID,DisplayName:in.DisplayName,CountryCode:in.CountryCode,APIBaseURL:in.APIBaseURL,Enabled:*in.Enabled,Status:"offline"}
	s.regions=append(s.regions,item)
	return item,"one-time-agent-token",nil
}
func (s *testRegionAdminStore) UpdateAdminRegion(id string,in AdminRegionInput) (AdminRegion,error) {
	s.lastInput=in
	for i:=range s.regions { if s.regions[i].ID==id {
		s.regions[i].DisplayName=in.DisplayName
		s.regions[i].CountryCode=in.CountryCode
		s.regions[i].APIBaseURL=in.APIBaseURL
		if in.Enabled!=nil { s.regions[i].Enabled=*in.Enabled }
		return s.regions[i],nil
	} }
	return AdminRegion{},ErrRegionNotFound
}
func (s *testRegionAdminStore) RotateAdminRegionToken(id string) (string,error) {
	for _,item:=range s.regions { if item.ID==id { s.rotated="replacement-token";return s.rotated,nil } }
	return "",ErrRegionNotFound
}

func newRegionAdminTestHandler(role string, regions []AdminRegion) (*testRegionAdminStore,http.Handler) {
	admin:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:role}}
	store:=&testRegionAdminStore{testAdminStore:admin,regions:regions}
	return store,NewHTTPHandlerWithAdmin(store,YooMoneyConfig{},true)
}

func TestAdminRegionPermissions(t *testing.T) {
	store,handler:=newRegionAdminTestHandler("support_readonly",[]AdminRegion{{ID:"de-frankfurt",DisplayName:"Frankfurt",CountryCode:"DE",Enabled:true}})
	req:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/regions",nil)
	req.Header.Set("Authorization","Bearer admin-token")
	rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK || !strings.Contains(rec.Body.String(),"de-frankfurt") { t.Fatalf("read regions status=%d body=%s",rec.Code,rec.Body.String()) }

	req=httptest.NewRequest(http.MethodPost,"/api/v1/admin/regions",strings.NewReader(`{"id":"de-berlin","display_name":"Berlin","country_code":"DE","api_base_url":"https://agent.example.com"}`))
	req.Header.Set("Authorization","Bearer admin-token")
	rec=httptest.NewRecorder();handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusForbidden { t.Fatalf("write regions status=%d body=%s",rec.Code,rec.Body.String()) }
	if len(store.regions)!=1 { t.Fatal("read-only administrator changed region state") }
}

func TestAdminCreateRegionRequiresHTTPSAndReturnsTokenOnce(t *testing.T) {
	store,handler:=newRegionAdminTestHandler("super_admin",nil)
	request:=func(body string)*httptest.ResponseRecorder {
		req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/regions",strings.NewReader(body))
		req.Header.Set("Authorization","Bearer admin-token")
		rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req);return rec
	}
	bad:=request(`{"id":"de-berlin","display_name":"Berlin","country_code":"DE","api_base_url":"http://agent.example.com"}`)
	if bad.Code!=http.StatusBadRequest { t.Fatalf("HTTP endpoint accepted: status=%d body=%s",bad.Code,bad.Body.String()) }
	good:=request(`{"id":"de-berlin","display_name":"Berlin","country_code":"DE","api_base_url":"https://agent.example.com"}`)
	if good.Code!=http.StatusCreated { t.Fatalf("create status=%d body=%s",good.Code,good.Body.String()) }
	if !strings.Contains(good.Body.String(),`"agent_token":"one-time-agent-token"`) { t.Fatalf("one-time token missing: %s",good.Body.String()) }
	if store.lastInput.Enabled==nil || !*store.lastInput.Enabled { t.Fatal("new region should default to enabled") }
}

func TestAdminRegionUpdateKeepsEnabledWhenOmitted(t *testing.T) {
	in,err:=validateAdminRegionInput(AdminRegionInput{DisplayName:"Frankfurt",CountryCode:"DE",APIBaseURL:"https://agent.example.com"},false)
	if err!=nil { t.Fatal(err) }
	if in.Enabled!=nil { t.Fatal("partial update should preserve enabled state when omitted") }
	if _,err:=validateAdminRegionInput(AdminRegionInput{ID:"other",DisplayName:"Frankfurt",CountryCode:"DE",APIBaseURL:"https://agent.example.com"},false);err==nil {
		t.Fatal("region ID must be immutable")
	}
}

func TestAdminRotateRegionToken(t *testing.T) {
	_,handler:=newRegionAdminTestHandler("super_admin",[]AdminRegion{{ID:"de-frankfurt",Enabled:true}})
	req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/regions/de-frankfurt/rotate-token",nil)
	req.Header.Set("Authorization","Bearer admin-token")
	rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK || !strings.Contains(rec.Body.String(),`"agent_token":"replacement-token"`) { t.Fatalf("rotate status=%d body=%s",rec.Code,rec.Body.String()) }
}
