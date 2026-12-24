package accountapi

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

type adminPlanTestStore struct {
 *Store
 identity AdminIdentity
 plans []AdminPlan
 trial VersionedTrialPolicy
 lastExpected int64
 lastAction string
}
func (s *adminPlanTestStore) AuthenticateAdmin(string,string)(string,error){return "admin-token",nil}
func (s *adminPlanTestStore) AdminForToken(token string)(AdminIdentity,error){if token!="admin-token"{return AdminIdentity{},errors.New("bad token")};return s.identity,nil}
func (s *adminPlanTestStore) RevokeAdminToken(string)error{return nil}
func (s *adminPlanTestStore) BootstrapSuperAdmin(string,string)error{return nil}
func (s *adminPlanTestStore) AdminPlanCatalog()([]AdminPlan,error){return s.plans,nil}
func (s *adminPlanTestStore) CreateAdminPlan(p AdminPlan,_ AdminIdentity,_ string)error{s.lastAction="create";s.plans=append(s.plans,p);return nil}
func (s *adminPlanTestStore) UpdateAdminPlan(_ string,v int,_ AdminPlan,_ AdminIdentity,_ string)error{s.lastExpected=int64(v);s.lastAction="update";return nil}
func (s *adminPlanTestStore) SetAdminPlanPublication(_ string,v int,p bool,_ AdminIdentity,_ string)error{s.lastExpected=int64(v);s.lastAction="publish";if !p{s.lastAction="unpublish"};return nil}
func (s *adminPlanTestStore) ArchiveAdminPlan(_ string,v int,_ AdminIdentity,_ string)error{s.lastExpected=int64(v);s.lastAction="archive";return nil}
func (s *adminPlanTestStore) AdminTrialPolicy()(VersionedTrialPolicy,error){return s.trial,nil}
func (s *adminPlanTestStore) UpdateAdminTrialPolicy(v int64,p TrialPolicy,_ AdminIdentity,_ string)error{s.lastExpected=v;s.lastAction="trial";s.trial=VersionedTrialPolicy{TrialPolicy:p,Version:v+1};return nil}

func newAdminCatalogHandler(t *testing.T,role string)(http.Handler,*adminPlanTestStore){
 t.Helper()
 base,err:=OpenStore(privateTempPath(t,"admin-catalog.json"));if err!=nil{t.Fatal(err)}
 store:=&adminPlanTestStore{Store:base,identity:AdminIdentity{ID:"00000000-0000-4000-8000-000000000001",Email:"admin@example.com",Role:role},trial:VersionedTrialPolicy{TrialPolicy:TrialPolicy{Enabled:true,DurationDays:7,DeviceLimit:1},Version:1}}
 return NewHTTPHandlerWithAdmin(store,YooMoneyConfig{},true),store
}
func adminRequest(method,path,body string)*http.Request{r:=httptest.NewRequest(method,path,strings.NewReader(body));r.Header.Set("Authorization","Bearer admin-token");r.RemoteAddr="127.0.0.1:1234";return r}

func TestAdminPlanCatalogRequiresReadPermission(t *testing.T){
 h,_:=newAdminCatalogHandler(t,"support_readonly")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodGet,"/api/v1/admin/plans",""))
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 rec=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodPost,"/api/v1/admin/plans",`{}`))
 if rec.Code!=http.StatusForbidden{t.Fatalf("write status=%d",rec.Code)}
}
func TestAdminPlanCreateValidatesAndKeepsNewPlanUnpublished(t *testing.T){
 h,s:=newAdminCatalogHandler(t,"billing_admin")
 body:=`{"id":"personal_plus","name":"Personal Plus","category":"personal","billing_interval":"month","monthly_price_kopecks":22900,"price_on_request":false,"included_devices":5,"max_devices":50,"extra_device_monthly_kopecks":2000,"max_members":1,"features":{"locations":"all"},"sort_order":10}`
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodPost,"/api/v1/admin/plans",body))
 if rec.Code!=http.StatusCreated{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.lastAction!="create"||len(s.plans)!=1{t.Fatalf("create not recorded: %+v",s)}
 if s.plans[0].IsPublic{t.Fatal("new plan should remain unpublished")}
}
func TestAdminPlanRejectsInvalidPriceAndDevicePolicy(t *testing.T){
 p:=AdminPlan{CatalogPlan:CatalogPlan{ID:"invalid",Name:"Invalid",Category:"personal",BillingInterval:"month",MonthlyPriceKopecks:-1,IncludedDevices:5,MaxDevices:50,MaxMembers:1,Features:[]byte(`{}`)}}
 if err:=validateAdminPlan(p);err==nil{t.Fatal("negative price accepted")}
 p.MonthlyPriceKopecks=100;p.IncludedDevices=4
 if err:=validateAdminPlan(p);err==nil{t.Fatal("included device count other than five accepted")}
 p.IncludedDevices=5;p.MaxDevices=51\n if err:=validateAdminPlan(p);err==nil{t.Fatal("more than 50 devices accepted")}\n p.MaxDevices=50;p.Features=[]byte(`[]`)
 if err:=validateAdminPlan(p);err==nil{t.Fatal("non-object features accepted")}
}
func TestAdminPlanMutationUsesOptimisticVersion(t *testing.T){
 h,s:=newAdminCatalogHandler(t,"billing_admin")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodPost,"/api/v1/admin/plans/plus/publish",`{"expected_version":7}`))
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.lastExpected!=7||s.lastAction!="publish"{t.Fatalf("version/action = %d/%s",s.lastExpected,s.lastAction)}
}
func TestAdminTrialPolicyRequiresBillingWriteAndVersion(t *testing.T){
 h,s:=newAdminCatalogHandler(t,"billing_admin")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodPut,"/api/v1/admin/billing/trial-policy",`{"expected_version":3,"policy":{"enabled":true,"duration_days":14,"device_limit":2,"auto_renew":false}}`))
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.lastExpected!=3||s.lastAction!="trial"||s.trial.DurationDays!=14{t.Fatalf("trial update not applied: %+v",s)}
}
func TestAdminTrialPolicyRejectsInvalidLimits(t *testing.T){
 h,_:=newAdminCatalogHandler(t,"billing_admin")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodPut,"/api/v1/admin/billing/trial-policy",`{"expected_version":1,"policy":{"enabled":true,"duration_days":120,"device_limit":1,"auto_renew":false}}`))
 if rec.Code!=http.StatusBadRequest{t.Fatalf("status=%d",rec.Code)}
	rec=httptest.NewRecorder();h.ServeHTTP(rec,adminRequest(http.MethodPut,"/api/v1/admin/billing/trial-policy",`{"expected_version":1,"policy":{"enabled":true,"duration_days":7,"device_limit":51,"auto_renew":false}}`))
	if rec.Code!=http.StatusBadRequest{t.Fatalf("device limit status=%d",rec.Code)}
}
