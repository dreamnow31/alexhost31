package accountapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testAdminStore struct {
	identity AdminIdentity
	token string
	revoked bool
}
func (s *testAdminStore) AuthenticateAdmin(email,password string)(string,error) {
	if email!="admin@example.com" || password!="correct-password" { return "",errors.New("invalid credentials") }
	return "admin-token",nil
}
func (s *testAdminStore) AdminForToken(token string)(AdminIdentity,error) {
	if token!="admin-token" || s.revoked { return AdminIdentity{},errors.New("invalid session") }
	return s.identity,nil
}
func (s *testAdminStore) RevokeAdminToken(token string)error { if token!="admin-token" { return errors.New("invalid token") };s.revoked=true;return nil }
func (s *testAdminStore) BootstrapSuperAdmin(string,string)error{return nil}
func (s *testAdminStore) Authenticate(string,string)(string,error){return "",errors.New("customer authentication is not implemented in this test fake")}
func (s *testAdminStore) SummaryForToken(string)(Summary,error){return Summary{},errors.New("customer session not found")}
func (s *testAdminStore) RevokeToken(string)error{return nil}

func TestAdminPermissionMatrix(t *testing.T) {
	tests:=[]struct{role,permission string;want bool}{
		{"super_admin","admins.manage",true},
		{"billing_admin","plans.publish",true},
		{"billing_admin","admins.manage",false},
		{"support_readonly","plans.read",true},
		{"support_readonly","plans.write",false},
		{"support_readonly","billing.write",false},
		{"unknown","admin.profile.read",false},
		{"super_admin","unknown.permission",false},
	}
	for _,tt:=range tests { t.Run(tt.role+"/"+tt.permission,func(t *testing.T){if got:=AdminHasPermission(tt.role,tt.permission);got!=tt.want{t.Fatalf("permission=%v, want %v",got,tt.want)}}) }
}

func TestAdminMiddlewareRequiresSeparateAdminSession(t *testing.T) {
	store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"support@example.com",Role:"support_readonly"}}
	api:=&API{store:store,adminLimiter:newLoginLimiter()}
	handler:=api.requireAdminPermission("plans.write",http.HandlerFunc(func(w http.ResponseWriter,_ *http.Request){w.WriteHeader(http.StatusNoContent)}))

	for _,tt:=range []struct{name,authorization string;want int}{
		{"missing token","",http.StatusUnauthorized},
		{"customer token","Bearer customer-session",http.StatusUnauthorized},
		{"read-only denied","Bearer admin-token",http.StatusForbidden},
	} {
		t.Run(tt.name,func(t *testing.T){req:=httptest.NewRequest(http.MethodGet,"/",nil);if tt.authorization!=""{req.Header.Set("Authorization",tt.authorization)};rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req);if rec.Code!=tt.want{t.Fatalf("status=%d, want %d: %s",rec.Code,tt.want,rec.Body.String())}})
	}
	store.identity.Role="super_admin"
	req:=httptest.NewRequest(http.MethodGet,"/",nil);req.Header.Set("Authorization","Bearer admin-token")
	rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
	if rec.Code!=http.StatusNoContent{t.Fatalf("super admin status=%d",rec.Code)}
}

func TestAdminLoginUsesDedicatedCredentialFields(t *testing.T) {
	store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}
	api:=&API{store:store,adminLimiter:newLoginLimiter()}
	req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/auth/login",strings.NewReader(`{"email":"admin@example.com","password":"correct-password"}`))
	rec:=httptest.NewRecorder();api.adminLogin(rec,req)
	if rec.Code!=http.StatusOK{t.Fatalf("status=%d body=%s",rec.Code,rec.Body.String())}
	if !strings.Contains(rec.Body.String(),`"expires_in":28800`){t.Fatalf("missing 8h expiry: %s",rec.Body.String())}
}

func TestAdminSessionRevocation(t *testing.T) {
	store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}
	if err:=store.RevokeAdminToken("admin-token");err!=nil{t.Fatal(err)}
	if _,err:=store.AdminForToken("admin-token");err==nil{t.Fatal("revoked session accepted")}
}

func TestWDTTImportPreviewIsSuperAdminOnly(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"support@example.com",Role:"support_readonly"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,[]byte(strings.Repeat("k",32)))
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/import/wdtt/preview",strings.NewReader(`{"panel_url":"https://wdtt.example","username":"admin","password":"secret"}`))
 req.Header.Set("Authorization","Bearer admin-token")
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusForbidden {t.Fatalf("read-only administrator status=%d body=%s",rec.Code,rec.Body.String())}
}

func TestWDTTImportPreviewRequiresFingerprintSecret(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/import/wdtt/preview",strings.NewReader(`{"panel_url":"https://wdtt.example","username":"admin","password":"secret"}`))
 req.Header.Set("Authorization","Bearer admin-token")
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusServiceUnavailable {t.Fatalf("missing fingerprint secret status=%d body=%s",rec.Code,rec.Body.String())}
}

func TestWDTTImportAdminPageUsesLocalAssetsAndStrictCSP(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,[]byte(strings.Repeat("k",32)))
 req:=httptest.NewRequest(http.MethodGet,"/admin/import/wdtt",nil)
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("page status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Header().Get("Content-Security-Policy"),"script-src 'self'"){t.Fatalf("missing strict CSP: %s",rec.Header().Get("Content-Security-Policy"))}
 if !strings.Contains(rec.Body.String(),"/admin/import/wdtt/app.js"){t.Fatal("local app script missing")}
}

func TestImportedAccountSetupPageUsesLocalAssetsAndStrictCSP(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,nil)
 req:=httptest.NewRequest(http.MethodGet,"/setup-password?token=sample",nil)
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusOK{t.Fatalf("setup page status=%d body=%s",rec.Code,rec.Body.String())}
 if !strings.Contains(rec.Header().Get("Content-Security-Policy"),"script-src 'self'"){t.Fatalf("missing strict CSP: %s",rec.Header().Get("Content-Security-Policy"))}
 if !strings.Contains(rec.Body.String(),"/setup-password/app.js"){t.Fatal("local setup script missing")}
}
