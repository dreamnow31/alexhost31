package accountapi

import (
 "context"
 "errors"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

type registrationHTTPTestStore struct {
 created bool
 completed bool
}
func (*registrationHTTPTestStore) Authenticate(string,string)(string,error){return "",errors.New("unused")}
func (*registrationHTTPTestStore) SummaryForToken(string)(Summary,error){return Summary{},errors.New("unused")}
func (*registrationHTTPTestStore) RevokeToken(string)error{return nil}
func (s *registrationHTTPTestStore) CreatePendingRegistrationForDelivery(_ context.Context,email,username,password string,cipher *RegistrationDeliveryCipher)(string,error){
 if cipher==nil || email=="" || username=="" || password=="" { return "",errors.New("invalid") }
 s.created=true
 return "registration-id",nil
}
func (s *registrationHTTPTestStore) CompletePendingRegistration(_ context.Context,token string)(string,error){
 if token!="one-time-token" || s.completed { return "",ErrRegistrationUnavailable }
 s.completed=true
 return "new-user",nil
}

func TestRegistrationRoutesRequireCipherAndPostgresCapabilities(t *testing.T) {

 // File-backed stores cannot satisfy the registration interfaces and must not expose the routes.
 fileStore,err:=OpenStore(privateTempPath(t,"accounts.json"));if err!=nil{t.Fatal(err)}
 handler:=NewHTTPHandlerWithRegistration(fileStore,YooMoneyConfig{},false,nil,&RegistrationDeliveryCipher{})
 rec:=httptest.NewRecorder()
 handler.ServeHTTP(rec,httptest.NewRequest(http.MethodGet,"/verify-email",nil))
 if rec.Code!=http.StatusNotFound { t.Fatalf("file store verification route status=%d",rec.Code) }
}

func TestRegistrationHTTPFlowAndVerificationPage(t *testing.T) {
 encoded:="AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
 cipher,err:=NewRegistrationDeliveryCipher(encoded);if err!=nil{t.Fatal(err)}
 store:=&registrationHTTPTestStore{}
 handler:=NewHTTPHandlerWithRegistration(store,YooMoneyConfig{},false,nil,cipher)

 register:=httptest.NewRequest(http.MethodPost,"/api/v1/auth/register",strings.NewReader(`{"email":"new@example.test","username":"new.user","password":"correct-horse-battery-42"}`))
 register.RemoteAddr="192.0.2.20:1234"
 registerRec:=httptest.NewRecorder();handler.ServeHTTP(registerRec,register)
 if registerRec.Code!=http.StatusAccepted || !store.created { t.Fatalf("register status=%d created=%v body=%s",registerRec.Code,store.created,registerRec.Body.String()) }
 if strings.Contains(registerRec.Body.String(),"registration-id") || strings.Contains(registerRec.Body.String(),"token") { t.Fatalf("registration response leaked internal data: %s",registerRec.Body.String()) }

 verify:=func() *httptest.ResponseRecorder {
  req:=httptest.NewRequest(http.MethodPost,"/api/v1/auth/verify-email",strings.NewReader(`{"token":"one-time-token"}`))
  req.RemoteAddr="192.0.2.21:1234"
  rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req);return rec
 }
 if rec:=verify();rec.Code!=http.StatusOK { t.Fatalf("first verification status=%d body=%s",rec.Code,rec.Body.String()) }
 if rec:=verify();rec.Code!=http.StatusBadRequest { t.Fatalf("replayed verification status=%d",rec.Code) }

 page:=httptest.NewRecorder()
 handler.ServeHTTP(page,httptest.NewRequest(http.MethodGet,"/verify-email",nil))
 if page.Code!=http.StatusOK {t.Fatalf("page status=%d",page.Code)}
 if page.Header().Get("Content-Security-Policy")=="" || page.Header().Get("Referrer-Policy")!="no-referrer" {t.Fatal("verification page is missing security headers")}
 for _,required:=range []string{"location.hash","history.replaceState","/api/v1/auth/verify-email","JSON.stringify({token})"} {
  if !strings.Contains(page.Body.String(),required){t.Fatalf("verification page missing %q",required)}
 }
 if strings.Contains(page.Body.String(),"https://") {t.Fatal("verification page must not load third-party resources")}
}

func TestRegistrationRateLimitCountsFailuresNotSuccesses(t *testing.T) {
	encoded := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	cipher, err := NewRegistrationDeliveryCipher(encoded)
	if err != nil { t.Fatal(err) }
	store := &registrationHTTPTestStore{}
	handler := NewHTTPHandlerWithRegistration(store, YooMoneyConfig{}, false, nil, cipher)

	for i := 0; i < 7; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"new@example.test","username":"new.user","password":"correct-horse-battery-42"}`))
		req.RemoteAddr = "192.0.2.44:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("successful request %d was rate limited: status=%d body=%s", i+1, rec.Code, rec.Body.String())
		}
	}
}

func TestVerificationRateLimitCountsFailuresAndResetsOnSuccess(t *testing.T) {
	encoded := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	cipher, err := NewRegistrationDeliveryCipher(encoded)
	if err != nil { t.Fatal(err) }
	store := &registrationHTTPTestStore{}
	handler := NewHTTPHandlerWithRegistration(store, YooMoneyConfig{}, false, nil, cipher)

	verify := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/verify-email", strings.NewReader(`{"token":"`+token+`"}`))
		req.RemoteAddr = "192.0.2.45:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 4; i++ {
		if got := verify("invalid-token"); got != http.StatusBadRequest {
			t.Fatalf("invalid attempt %d status=%d", i+1, got)
		}
	}
	if got := verify("one-time-token"); got != http.StatusOK {
		t.Fatalf("valid verification should reset the failure counter, status=%d", got)
	}
	for i := 0; i < 4; i++ {
		if got := verify("another-invalid-token"); got != http.StatusBadRequest {
			t.Fatalf("post-success invalid attempt %d status=%d", i+1, got)
		}
	}
	if got := verify("another-invalid-token"); got != http.StatusBadRequest {
		t.Fatalf("fifth failed verification should return the generic invalid-link response, status=%d", got)
	}
	if got := verify("another-invalid-token"); got != http.StatusTooManyRequests {
		t.Fatalf("request after five consecutive failures should be rate limited, status=%d", got)
	}
}
