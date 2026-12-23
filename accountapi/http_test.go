package accountapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func testAPI(t *testing.T) (http.Handler, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "accounts.json"))
	if err != nil { t.Fatal(err) }
	if err := store.CreateUser("test.user", "correct-horse-battery-42"); err != nil { t.Fatal(err) }
	return NewHTTPHandler(store), store
}

func TestLoginSummaryAndLogout(t *testing.T) {
	handler, _ := testAPI(t)
	login := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"TEST.USER","password":"correct-horse-battery-42"}`))
	login.RemoteAddr = "192.0.2.10:1234"
	loginRec := httptest.NewRecorder()
	handler.ServeHTTP(loginRec, login)
	if loginRec.Code != http.StatusOK { t.Fatalf("login status = %d, body=%s", loginRec.Code, loginRec.Body.String()) }
	var payload map[string]string
	if err := json.Unmarshal(loginRec.Body.Bytes(), &payload); err != nil { t.Fatal(err) }
	token := payload["access_token"]
	if token == "" { t.Fatal("login did not return access token") }

	summary := httptest.NewRequest(http.MethodGet, "/api/v1/account/summary", nil)
	summary.Header.Set("Authorization", "Bearer "+token)
	summaryRec := httptest.NewRecorder()
	handler.ServeHTTP(summaryRec, summary)
	if summaryRec.Code != http.StatusOK { t.Fatalf("summary status = %d, body=%s", summaryRec.Code, summaryRec.Body.String()) }

	logout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", strings.NewReader("{}"))
	logout.Header.Set("Authorization", "Bearer "+token)
	logoutRec := httptest.NewRecorder()
	handler.ServeHTTP(logoutRec, logout)
	if logoutRec.Code != http.StatusOK { t.Fatalf("logout status = %d", logoutRec.Code) }

	after := httptest.NewRecorder()
	handler.ServeHTTP(after, summary)
	if after.Code != http.StatusUnauthorized { t.Fatalf("revoked session status = %d, want 401", after.Code) }
}

func TestLoginRejectsInvalidCredentialsAndLimitsAttempts(t *testing.T) {
	handler, _ := testAPI(t)
	for i:=0; i<5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"test.user","password":"wrong-password"}`))
		req.RemoteAddr = "192.0.2.20:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized { t.Fatalf("attempt %d status=%d", i+1, rec.Code) }
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"test.user","password":"correct-horse-battery-42"}`))
	req.RemoteAddr = "192.0.2.20:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests { t.Fatalf("limited status=%d, want 429", rec.Code) }
}

func TestStorePersistsUsersAndRevokesSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "accounts.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	if err := store.CreateUser("persist.user", "a-long-test-password-123"); err != nil { t.Fatal(err) }
	token, err := store.Authenticate("persist.user", "a-long-test-password-123")
	if err != nil { t.Fatal(err) }
	reopened, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	if _, err := reopened.SummaryForToken(token); err != nil { t.Fatalf("session did not persist: %v", err) }
	if err := reopened.RevokeToken(token); err != nil { t.Fatal(err) }
	if _, err := reopened.SummaryForToken(token); err == nil { t.Fatal("revoked token remained valid") }
}

func TestLoginRejectsMalformedAndOversizedJSON(t *testing.T) {
	handler, _ := testAPI(t)
	for _, body := range []string{`{"username":"test.user","password":"correct-horse-battery-42","extra":true}`, strings.Repeat("x", 20<<10)} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
		req.RemoteAddr = "192.0.2.30:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest { t.Fatalf("malformed body status=%d", rec.Code) }
	}
}
