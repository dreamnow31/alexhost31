package accountapi

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

type planPolicyTestStore struct{ *Store; policy DevicePolicy; registerErr error }
func(s *planPolicyTestStore)ListDevices(string)([]Device,error){return []Device{},nil}
func(s *planPolicyTestStore)RegisterDevice(string,string,string,string)(Device,error){return Device{},s.registerErr}
func(s *planPolicyTestStore)RevokeDevice(string,string)error{return nil}
func(s *planPolicyTestStore)DevicePolicyForToken(string)(DevicePolicy,error){return s.policy,nil}

func newPlanPolicyHandler(t *testing.T,registerErr error)(http.Handler){
 t.Helper()
 base,err:=OpenStore(privateTempPath(t,"plan-policy.json"));if err!=nil{t.Fatal(err)}
 store:=&planPolicyTestStore{Store:base,policy:DevicePolicy{IncludedDevices:5,MaxDevices:12,ExtraDeviceMonthlyKopecks:3500},registerErr:registerErr}
 return NewHTTPHandler(store)
}
func TestDevicePolicyValidation(t *testing.T){
 for _,p:=range []DevicePolicy{
  {IncludedDevices:5,MaxDevices:12,ExtraDeviceMonthlyKopecks:3500},
  {IncludedDevices:5,MaxDevices:100,ExtraDeviceMonthlyKopecks:0},
 }{if err:=validateDevicePolicy(p);err!=nil{t.Fatalf("valid policy rejected: %+v: %v",p,err)}}
 for _,p:=range []DevicePolicy{
  {IncludedDevices:0,MaxDevices:12,ExtraDeviceMonthlyKopecks:100},
  {IncludedDevices:5,MaxDevices:4,ExtraDeviceMonthlyKopecks:100},
  {IncludedDevices:5,MaxDevices:101,ExtraDeviceMonthlyKopecks:100},
  {IncludedDevices:5,MaxDevices:10,ExtraDeviceMonthlyKopecks:-1},
 }{if err:=validateDevicePolicy(p);err==nil{t.Fatalf("invalid policy accepted: %+v",p)}}
}
func TestDeviceListReturnsPlanSpecificPolicy(t *testing.T){
 h:=newPlanPolicyHandler(t,nil)
 req:=httptest.NewRequest(http.MethodGet,"/api/v1/account/devices",nil);req.Header.Set("Authorization","Bearer test-session")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Body.String(),`"max_devices":12`)||!strings.Contains(rec.Body.String(),`"extra_device_monthly_kopecks":3500`){t.Fatalf("plan policy missing: %s",rec.Body.String())}
}
func TestDevicePaymentAndLimitErrorsReturnPlanPolicy(t *testing.T){
 for _,tt:=range []struct{err error;status int;field,value string}{
  {ErrDevicePaymentRequired,http.StatusPaymentRequired,"monthly_price_kopecks","3500"},
  {ErrDeviceLimitReached,http.StatusConflict,"max_devices","12"},
 }{
  h:=newPlanPolicyHandler(t,tt.err)
  req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/devices",strings.NewReader(`{"device_key":"1234567890123456","display_name":"Phone","platform":"android"}`))
  req.Header.Set("Authorization","Bearer test-session")
  rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
  if rec.Code!=tt.status{t.Fatalf("status=%d want=%d body=%s",rec.Code,tt.status,rec.Body.String())}
  expected:=`"`+tt.field+`":`+tt.value
  if !strings.Contains(rec.Body.String(),expected){t.Fatalf("expected %s in %s",expected,rec.Body.String())}
 }
}

func TestDeviceRegistrationBlockedWhenInvoiceSubscriptionPastDue(t *testing.T){
 h:=newPlanPolicyHandler(t,ErrSubscriptionPastDue)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/devices",strings.NewReader(`{"device_key":"1234567890123456","display_name":"Tablet","platform":"android"}`))
 req.Header.Set("Authorization","Bearer test-session")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusPaymentRequired{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Body.String(),`"code":"subscription_past_due"`){t.Fatalf("missing past due code: %s",rec.Body.String())}
}
