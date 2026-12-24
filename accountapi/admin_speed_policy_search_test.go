package accountapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type testAdminSpeedPolicyDirectory struct {
	*testAdminStore
	accounts []AdminSpeedPolicyAccount
	devices []AdminSpeedPolicyDevice
}

func (s *testAdminSpeedPolicyDirectory) SearchAdminSpeedPolicyAccounts(_ context.Context, _ string, _ int) ([]AdminSpeedPolicyAccount,error) {
	return s.accounts,nil
}
func (s *testAdminSpeedPolicyDirectory) ListAdminSpeedPolicyDevices(_ context.Context, _ string) ([]AdminSpeedPolicyDevice,error) {
	return s.devices,nil
}
type testRegionalSpeedPolicyAgent struct{}
func (testRegionalSpeedPolicyAgent) SetAccountSpeedLimit(context.Context,string,string,string,string,float64)(RegionalAccountSpeedPolicyResult,error) {
	return RegionalAccountSpeedPolicyResult{},nil
}

func TestAdminSpeedPolicyDirectoryRequiresSpeedPermission(t *testing.T) {
	for _,tc:=range []struct{role string;want int}{
		{"super_admin",http.StatusOK},
		{"support_readonly",http.StatusForbidden},
	} {
		t.Run(tc.role,func(t *testing.T){
			store:=&testAdminSpeedPolicyDirectory{
				testAdminStore:&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:tc.role}},
				accounts:[]AdminSpeedPolicyAccount{{ID:"00000000-0000-4000-8000-000000000001",Username:"customer",SubscriptionStatus:"active",ActiveDevices:1}},
				devices:[]AdminSpeedPolicyDevice{{ID:"00000000-0000-4000-8000-000000000002",DisplayName:"Android",Platform:"android",LastSeenAt:ptrTimeForAdminTest(time.Now())}},
			}
			handler:=NewHTTPHandlerWithAccountSpeedPolicy(store,YooMoneyConfig{},true,nil,nil,nil,nil,testRegionalSpeedPolicyAgent{})
			req:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/accounts/search?q=customer",nil)
			req.Header.Set("Authorization","Bearer admin-token")
			rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
			if rec.Code!=tc.want {t.Fatalf("search status=%d body=%s",rec.Code,rec.Body.String())}
			if tc.want==http.StatusOK {
				req=httptest.NewRequest(http.MethodGet,"/api/v1/admin/accounts/00000000-0000-4000-8000-000000000001/devices",nil)
				req.Header.Set("Authorization","Bearer admin-token")
				rec=httptest.NewRecorder();handler.ServeHTTP(rec,req)
				if rec.Code!=http.StatusOK || !containsAdminSpeedPolicyDevice(rec.Body.String()) {
					t.Fatalf("device list status=%d body=%s",rec.Code,rec.Body.String())
				}
			}
		})
	}
}

func TestAdminSpeedPolicySearchRejectsShortQuery(t *testing.T) {
	store:=&testAdminSpeedPolicyDirectory{testAdminStore:&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}}
	handler:=NewHTTPHandlerWithAccountSpeedPolicy(store,YooMoneyConfig{},true,nil,nil,nil,nil,testRegionalSpeedPolicyAgent{})
	req:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/accounts/search?q=x",nil)
	req.Header.Set("Authorization","Bearer admin-token")
	rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusBadRequest {t.Fatalf("short search status=%d body=%s",rec.Code,rec.Body.String())}
}

func ptrTimeForAdminTest(v time.Time)*time.Time{return &v}
func containsAdminSpeedPolicyDevice(body string)bool{return strings.Contains(body, `"display_name":"Android"`) && strings.Contains(body, `"platform":"android"`)}
