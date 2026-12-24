package accountapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func privateTempPath(t *testing.T, filename string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	return filepath.Join(dir, filename)
}

func testAPI(t *testing.T) (http.Handler, *Store) {
	t.Helper()
	store, err := OpenStore(privateTempPath(t, "accounts.json"))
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
	path := privateTempPath(t, "accounts.json")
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

func TestSummaryUpdateIsValidatedAndReturned(t *testing.T) {
	handler, store := testAPI(t)
	balance := 420.0
	status := "active"
	days := int64(21)
	used := int64(1_000_000_000)
	quota := int64(5_000_000_000)
	ping := int64(29)
	devices := 7
	plan := "Основной"
	summary := Summary{
		BalanceRub:&balance, SubscriptionStatus:&status, RemainingDays:&days,
		TrafficUsedBytes:&used, TrafficQuotaBytes:&quota, PingMs:&ping,
		DeviceCount:&devices, PlanName:&plan,
	}
	if err := store.UpdateSummary("TEST.USER", summary); err != nil { t.Fatal(err) }
	token, err := store.Authenticate("test.user", "correct-horse-battery-42")
	if err != nil { t.Fatal(err) }
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/summary", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("summary status=%d body=%s", rec.Code, rec.Body.String()) }
	var got Summary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil { t.Fatal(err) }
	if got.BalanceRub == nil || *got.BalanceRub != balance { t.Fatalf("balance=%v", got.BalanceRub) }
	if got.DeviceCount == nil || *got.DeviceCount != 7 { t.Fatalf("device count=%v", got.DeviceCount) }
	if got.TrafficQuotaBytes == nil || *got.TrafficQuotaBytes != quota { t.Fatalf("traffic quota=%v", got.TrafficQuotaBytes) }
	if err := store.UpdateSummary("test.user", Summary{DeviceCount:ptrInt(51)}); err == nil { t.Fatal("accepted more than 50 devices") }
}

func ptrInt(value int) *int { return &value }

func TestPasswordIsNeverStoredInPlaintext(t *testing.T) {
	path := privateTempPath(t, "accounts.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	password := "do-not-store-this-password"
	if err := store.CreateUser("private.user", password); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(data), password) { t.Fatal("plaintext password was persisted") }
	if !strings.Contains(string(data), "$2a$") && !strings.Contains(string(data), "$2b$") { t.Fatal("bcrypt hash not found in account store") }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0600 { t.Fatalf("account database permissions=%o, want 600", info.Mode().Perm()) }
}

func TestFailedCreateRollsBackInMemoryUser(t *testing.T) {
	path := privateTempPath(t, "accounts.json")
	store, err := OpenStore(path)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	if err := os.Mkdir(path, 0700); err != nil { t.Fatal(err) }
	err = store.CreateUser("rollback.user", "a-rollback-test-password")
	if err == nil { t.Fatal("expected persistence failure") }
	if _, err := store.Authenticate("rollback.user", "a-rollback-test-password"); err == nil {
		t.Fatal("user remained in memory after failed persistence")
	}
}

func TestUpdateSummaryRejectsNegativeValues(t *testing.T) {
	_, store := testAPI(t)
	negative := -1.0
	if err := store.UpdateSummary("test.user", Summary{BalanceRub:&negative}); err == nil {
		t.Fatal("negative balance was accepted")
	}
}

func TestSummaryRejectsUnknownSubscriptionState(t *testing.T) {
	_, store := testAPI(t)
	status := "paid_forever"
	if err := store.UpdateSummary("test.user", Summary{SubscriptionStatus:&status}); err == nil {
		t.Fatal("unknown subscription state was accepted")
	}
}


type cancellationHTTPStore struct {
	AccountStore
	purchase TariffPurchase
	err      error
	token    string
	id       string
}

func (s *cancellationHTTPStore) CancelPendingTariffPurchase(token, purchaseID string) (TariffPurchase, error) {
	s.token = token
	s.id = purchaseID
	return s.purchase, s.err
}

func TestCancelTariffPurchaseRouteRequiresAuthenticationAndReturnsServerResult(t *testing.T) {
	_, baseStore := testAPI(t)
	purchase := TariffPurchase{
		ID: "33333333-3333-4333-8333-333333333333",
		PlanID: "pro",
		PlanName: "Профессиональный",
		Status: "cancelled",
		PriceKopecks: 19900,
	}
	store := &cancellationHTTPStore{AccountStore: baseStore, purchase: purchase}
	handler := NewHTTPHandlerWithYooMoney(store, YooMoneyConfig{})

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost,
		"/api/v1/account/tariff-purchases/"+purchase.ID+"/cancel", strings.NewReader("{}")))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized cancellation status=%d, want 401", unauthorized.Code)
	}
	if store.token != "" {
		t.Fatal("cancellation store was called without authentication")
	}

	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/account/tariff-purchases/"+purchase.ID+"/cancel", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer cancellation-test-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancellation status=%d body=%s", rec.Code, rec.Body.String())
	}
	if store.token != "cancellation-test-token" || store.id != purchase.ID {
		t.Fatalf("store received token=%q purchaseID=%q", store.token, store.id)
	}
	var got TariffPurchase
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != purchase.ID || got.Status != "cancelled" || got.PriceKopecks != 19900 {
		t.Fatalf("unexpected cancellation response: %+v", got)
	}
}

func TestCancelTariffPurchaseRouteRejectsMalformedPurchaseID(t *testing.T) {
	_, baseStore := testAPI(t)
	store := &cancellationHTTPStore{AccountStore: baseStore}
	handler := NewHTTPHandlerWithYooMoney(store, YooMoneyConfig{})
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/account/tariff-purchases/not-a-uuid/cancel", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer cancellation-test-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), http.StatusBadRequest)
	}
	if store.token != "" || store.id != "" {
		t.Fatal("cancellation store was called with malformed purchase ID")
	}
}

func TestCancelTariffPurchaseRouteMapsBusinessErrors(t *testing.T) {
	_, baseStore := testAPI(t)
	cases := []struct {
		name string
		err error
		want int
	}{
		{name: "not found", err: ErrTariffPurchaseNotFound, want: http.StatusNotFound},
		{name: "already activated", err: ErrTariffPurchaseAlreadyActivated, want: http.StatusConflict},
		{name: "refund integrity", err: ErrTariffRefundIntegrity, want: http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &cancellationHTTPStore{AccountStore: baseStore, err: tc.err}
			handler := NewHTTPHandlerWithYooMoney(store, YooMoneyConfig{})
			req := httptest.NewRequest(http.MethodPost,
				"/api/v1/account/tariff-purchases/33333333-3333-4333-8333-333333333333/cancel",
				strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer cancellation-test-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}


type billingHistoryHTTPStore struct {
	AccountStore
	history BillingHistory
	token string
	limit int
	err error
}

func (s *billingHistoryHTTPStore) ListBillingHistory(token string, limit int) (BillingHistory, error) {
	s.token, s.limit = token, limit
	return s.history, s.err
}

func TestBillingHistoryRouteRequiresAuthenticationAndReturnsUnifiedItems(t *testing.T) {
	_, baseStore := testAPI(t)
	want := BillingHistory{Items: []BillingHistoryItem{{
		ID: "payment-1", Kind: "payment", Status: "pending", AmountKopecks: 25000,
		Currency: "RUB", Provider: "yoomoney",
	}}}
	store := &billingHistoryHTTPStore{AccountStore: baseStore, history: want}
	handler := NewHTTPHandlerWithYooMoney(store, YooMoneyConfig{})

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/v1/account/billing-history", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized billing history status=%d, want 401", unauthorized.Code)
	}
	if store.token != "" {
		t.Fatal("billing history store was called without authentication")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/billing-history", nil)
	req.Header.Set("Authorization", "Bearer billing-history-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("billing history status=%d body=%s", rec.Code, rec.Body.String())
	}
	if store.token != "billing-history-token" || store.limit != 100 {
		t.Fatalf("store received token=%q limit=%d", store.token, store.limit)
	}
	var got BillingHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != "payment-1" || got.Items[0].AmountKopecks != 25000 {
		t.Fatalf("unexpected billing history: %+v", got)
	}
}

func TestBillingHistoryRouteReportsUnsupportedStore(t *testing.T) {
	handler, _ := testAPI(t)
	token, err := func() (string, error) {
		store, openErr := OpenStore(privateTempPath(t, "second.json"))
		if openErr != nil { return "", openErr }
		if createErr := store.CreateUser("history.user", "correct-horse-battery-42"); createErr != nil { return "", createErr }
		return store.Authenticate("history.user", "correct-horse-battery-42")
	}()
	if err != nil { t.Fatal(err) }
	req := httptest.NewRequest(http.MethodGet, "/api/v1/account/billing-history", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unsupported billing history status=%d body=%s", rec.Code, rec.Body.String())
	}
}
