package accountapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomerCabinetCookieSessionLifecycle(t *testing.T) {
	handler, _ := testAPI(t)

	csrfRequest := httptest.NewRequest(http.MethodGet, "/cabinet/auth/csrf", nil)
	csrfResponse := httptest.NewRecorder()
	handler.ServeHTTP(csrfResponse, csrfRequest)
	if csrfResponse.Code != http.StatusOK { t.Fatalf("CSRF bootstrap status=%d body=%s", csrfResponse.Code, csrfResponse.Body.String()) }
	var csrfCookie *http.Cookie
	for _, cookie := range csrfResponse.Result().Cookies() {
		if cookie.Name == customerCSRFCookieName { csrfCookie = cookie }
	}
	if csrfCookie == nil || csrfCookie.Value == "" { t.Fatal("CSRF cookie was not set") }

	loginRequest := httptest.NewRequest(http.MethodPost, "/cabinet/auth/login", strings.NewReader(`{"username":"test.user","password":"correct-horse-battery-42"}`))
	loginRequest.AddCookie(csrfCookie)
	loginRequest.Header.Set("X-CSRF-Token", csrfCookie.Value)
	loginRequest.RemoteAddr = "192.0.2.41:1234"
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK { t.Fatalf("cabinet login status=%d body=%s", loginResponse.Code, loginResponse.Body.String()) }

	var sessionCookie *http.Cookie
	for _, cookie := range loginResponse.Result().Cookies() {
		if cookie.Name == customerSessionCookieName { sessionCookie = cookie }
	}
	if sessionCookie == nil || sessionCookie.Value == "" || !sessionCookie.HttpOnly { t.Fatal("secure HttpOnly customer session cookie was not set") }

	summaryRequest := httptest.NewRequest(http.MethodGet, "/api/v1/account/summary", nil)
	summaryRequest.AddCookie(sessionCookie)
	summaryResponse := httptest.NewRecorder()
	handler.ServeHTTP(summaryResponse, summaryRequest)
	if summaryResponse.Code != http.StatusOK { t.Fatalf("cookie-authenticated summary status=%d body=%s", summaryResponse.Code, summaryResponse.Body.String()) }

	logoutRequest := httptest.NewRequest(http.MethodPost, "/cabinet/auth/logout", strings.NewReader(`{}`))
	logoutRequest.AddCookie(sessionCookie)
	logoutRequest.AddCookie(csrfCookie)
	logoutRequest.Header.Set("X-CSRF-Token", csrfCookie.Value)
	logoutResponse := httptest.NewRecorder()
	handler.ServeHTTP(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusOK { t.Fatalf("cabinet logout status=%d body=%s", logoutResponse.Code, logoutResponse.Body.String()) }

	afterRequest := httptest.NewRequest(http.MethodGet, "/api/v1/account/summary", nil)
	afterRequest.AddCookie(sessionCookie)
	afterResponse := httptest.NewRecorder()
	handler.ServeHTTP(afterResponse, afterRequest)
	if afterResponse.Code != http.StatusUnauthorized { t.Fatalf("revoked cabinet session status=%d, want 401", afterResponse.Code) }
}

func TestCustomerCabinetRejectsStateChangingRequestWithoutCSRF(t *testing.T) {
	handler, _ := testAPI(t)
	csrfRequest := httptest.NewRequest(http.MethodGet, "/cabinet/auth/csrf", nil)
	csrfResponse := httptest.NewRecorder()
	handler.ServeHTTP(csrfResponse, csrfRequest)
	var csrfCookie *http.Cookie
	for _, cookie := range csrfResponse.Result().Cookies() { if cookie.Name == customerCSRFCookieName { csrfCookie = cookie } }
	if csrfCookie == nil { t.Fatal("CSRF cookie missing") }

	loginRequest := httptest.NewRequest(http.MethodPost, "/cabinet/auth/login", strings.NewReader(`{"username":"test.user","password":"correct-horse-battery-42"}`))
	loginRequest.AddCookie(csrfCookie)
	loginRequest.RemoteAddr = "192.0.2.42:1234"
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusForbidden { t.Fatalf("login without CSRF header status=%d, want 403", loginResponse.Code) }
}
