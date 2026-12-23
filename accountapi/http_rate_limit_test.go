package accountapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostgresAuthenticationFailsClosedWithoutSharedLimiter(t *testing.T) {
	store := &PostgresStore{}
	handler := NewHTTPHandlerWithSharedRateLimiter(store, YooMoneyConfig{}, false, nil, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"user","password":"correct-horse-battery-42"}`))
	req.RemoteAddr = "192.0.2.10:12345"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want %d; body=%s", response.Code, http.StatusServiceUnavailable, response.Body.String())
	}
}

func TestClientIPDoesNotTrustForwardedHeadersWithoutProxyConfiguration(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "192.0.2.10:12345"
	req.Header.Set("X-Real-IP", "198.51.100.20")
	req.Header.Set("X-Forwarded-For", "203.0.113.30")
	if got := clientIP(req); got != "192.0.2.10" {
		t.Fatalf("clientIP=%q, want peer address 192.0.2.10", got)
	}
}
