package accountapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type adminAuthorizationTestStore struct {
	AccountStore
	allowed bool
	err error
}

func (s *adminAuthorizationTestStore) IsAdminSession(string) (bool,error) {
	return s.allowed,s.err
}

func TestAdminRoutesRequireBearerSessionAndServerSideRole(t *testing.T) {
	_,base:=testAPI(t)
	store:=&adminAuthorizationTestStore{AccountStore:base,allowed:false}
	handler:=NewHTTPHandler(store)

	unauthorized:=httptest.NewRecorder()
	handler.ServeHTTP(unauthorized,httptest.NewRequest(http.MethodGet,"/api/v1/admin/me",nil))
	if unauthorized.Code!=http.StatusUnauthorized { t.Fatalf("missing token status=%d, want 401",unauthorized.Code) }

	client:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/me",nil)
	client.Header.Set("Authorization","Bearer client-session-token")
	clientRec:=httptest.NewRecorder()
	handler.ServeHTTP(clientRec,client)
	if clientRec.Code!=http.StatusForbidden { t.Fatalf("client role status=%d, want 403",clientRec.Code) }

	store.allowed=true
	admin:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/me",nil)
	admin.Header.Set("Authorization","Bearer admin-session-token")
	adminRec:=httptest.NewRecorder()
	handler.ServeHTTP(adminRec,admin)
	if adminRec.Code!=http.StatusOK { t.Fatalf("admin role status=%d body=%s",adminRec.Code,adminRec.Body.String()) }
	if !strings.Contains(adminRec.Body.String(),`"role":"admin"`) { t.Fatalf("unexpected admin response: %s",adminRec.Body.String()) }
}

func TestAdminRoutesFailClosedWithoutPostgresRoleSupport(t *testing.T) {
	handler,store:=testAPI(t)
	token,err:=store.Authenticate("test.user","correct-horse-battery-42")
	if err!=nil { t.Fatal(err) }
	req:=httptest.NewRequest(http.MethodGet,"/api/v1/admin/me",nil)
	req.Header.Set("Authorization","Bearer "+token)
	rec:=httptest.NewRecorder()
	handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusNotImplemented { t.Fatalf("status=%d body=%s, want 501",rec.Code,rec.Body.String()) }
}
