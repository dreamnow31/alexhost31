package accountapi

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

type trialTestStore struct {
 *Store
 result TrialGrant
 err error
 calls int
}
func (s *trialTestStore) GrantTrial(token,planID string)(TrialGrant,error){
 s.calls++
 if token!="valid-account-token"{return TrialGrant{},ErrTrialSessionInvalid}
 if planID!="personal"{return TrialGrant{},ErrTrialPlanUnavailable}
 return s.result,s.err
}

func newTrialHandler(t *testing.T,store *trialTestStore)http.Handler{
 t.Helper()
 base,err:=OpenStore(privateTempPath(t,"trial-accounts.json"));if err!=nil{t.Fatal(err)}
 store.Store=base
 return NewHTTPHandler(store)
}
func trialRequest(body,token string)*http.Request{
 r:=httptest.NewRequest(http.MethodPost,"/api/v1/account/trial",strings.NewReader(body))
 if token!=""{r.Header.Set("Authorization","Bearer "+token)}
 return r
}

func TestTrialGrantRequiresAccountSession(t *testing.T){
 s:=&trialTestStore{}
 h:=newTrialHandler(t,s)
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,trialRequest(`{"plan_id":"personal"}`,""))
 if rec.Code!=http.StatusUnauthorized{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if s.calls!=0{t.Fatal("store called without account token")}
}
func TestTrialGrantReturnsCreatedGrant(t *testing.T){
 now:=time.Now().UTC()
 s:=&trialTestStore{result:TrialGrant{SubscriptionID:"sub-1",PlanID:"personal",Status:"trial",GrantedAt:now,EndsAt:now.Add(7*24*time.Hour),DeviceLimit:1}}
 h:=newTrialHandler(t,s)
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,trialRequest(`{"plan_id":"personal"}`,"valid-account-token"))
 if rec.Code!=http.StatusCreated{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Body.String(),`"device_limit":1`){t.Fatalf("device limit missing: %s",rec.Body.String())}
}
func TestTrialGrantConflictAndDisabledResponses(t *testing.T){
 for _,tt:=range []struct{name string;err error;want int}{
  {"already granted",ErrTrialAlreadyGranted,http.StatusConflict},
  {"disabled",ErrTrialDisabled,http.StatusConflict},
  {"existing subscription",ErrTrialSubscriptionActive,http.StatusConflict},
  {"plan unavailable",ErrTrialPlanUnavailable,http.StatusNotFound},
 }{
  t.Run(tt.name,func(t *testing.T){
   s:=&trialTestStore{err:tt.err};h:=newTrialHandler(t,s)
   rec:=httptest.NewRecorder();h.ServeHTTP(rec,trialRequest(`{"plan_id":"personal"}`,"valid-account-token"))
   if rec.Code!=tt.want{t.Fatalf("status=%d want=%d body=%s",rec.Code,tt.want,rec.Body.String())}
  })
 }
}
func TestTrialGrantUnavailableWithoutPostgresStore(t *testing.T){
 base,err:=OpenStore(privateTempPath(t,"no-trial-store.json"));if err!=nil{t.Fatal(err)}
 h:=NewHTTPHandler(base)
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,trialRequest(`{"plan_id":"personal"}`,"valid-account-token"))
 if rec.Code!=http.StatusNotImplemented{t.Fatalf("status=%d",rec.Code)}
}
func TestTrialGrantMapsInvalidSession(t *testing.T){
 s:=&trialTestStore{err:errors.New("unused")}
 h:=newTrialHandler(t,s)
 rec:=httptest.NewRecorder();h.ServeHTTP(rec,trialRequest(`{"plan_id":"personal"}`,"bad-token"))
 if rec.Code!=http.StatusUnauthorized{t.Fatalf("status=%d",rec.Code)}
}
