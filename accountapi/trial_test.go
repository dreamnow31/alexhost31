package accountapi

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

type trialTestStore struct{*Store;grant TrialGrant;err error;token string}
func(s *trialTestStore)CreateTrialGrant(token string)(TrialGrant,error){s.token=token;return s.grant,s.err}
func newTrialHandler(t *testing.T,grant TrialGrant,err error)(http.Handler,*trialTestStore){
 t.Helper();base,e:=OpenStore(privateTempPath(t,"trial-api.json"));if e!=nil{t.Fatal(e)}
 store:=&trialTestStore{Store:base,grant:grant,err:err}
 return NewHTTPHandler(store),store
}
func TestCreateTrialGrantEndpoint(t *testing.T){
 grant:=TrialGrant{SubscriptionID:"sub-1",PlanID:"personal",PlanName:"Personal",Status:"trial",GrantedAt:time.Now(),StartsAt:time.Now(),EndsAt:time.Now().Add(7*24*time.Hour),DeviceLimit:1,PolicyVersion:2}
 h,s:=newTrialHandler(t,grant,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/trial",nil);req.Header.Set("Authorization","Bearer account-token")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusCreated{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.token!="account-token"||!strings.Contains(rec.Body.String(),`"subscription_id":"sub-1"`){t.Fatalf("grant not returned: %s",rec.Body.String())}
}
func TestRepeatedTrialGrantReturnsExistingGrant(t *testing.T){
 grant:=TrialGrant{SubscriptionID:"sub-1",PlanID:"personal",Status:"expired",AlreadyGranted:true}
 h,_:=newTrialHandler(t,grant,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/trial",nil);req.Header.Set("Authorization","Bearer account-token")
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Body.String(),`"already_granted":true`){t.Fatalf("idempotent grant marker missing: %s",rec.Body.String())}
}
func TestTrialGrantRequiresAuthenticationAndMapsConflicts(t *testing.T){
 h,_:=newTrialHandler(t,TrialGrant{},nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/account/trial",nil)
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusUnauthorized{t.Fatalf("unauthenticated status=%d",rec.Code)}
 h,_=newTrialHandler(t,TrialGrant{},ErrTrialActiveSubscription)
 req=httptest.NewRequest(http.MethodPost,"/api/v1/account/trial",nil);req.Header.Set("Authorization","Bearer account-token")
 rec=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusConflict{t.Fatalf("active subscription status=%d",rec.Code)}
 h,_=newTrialHandler(t,TrialGrant{},errors.New("database down"))
 req=httptest.NewRequest(http.MethodPost,"/api/v1/account/trial",nil);req.Header.Set("Authorization","Bearer account-token")
 rec=httptest.NewRecorder();h.ServeHTTP(rec,req)
 if rec.Code!=http.StatusServiceUnavailable{t.Fatalf("storage error status=%d",rec.Code)}
}
