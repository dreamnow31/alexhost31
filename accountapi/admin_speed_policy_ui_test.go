package accountapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminSpeedPolicyUIRoutes(t *testing.T) {
	_, handler := newRegionAdminTestHandler("super_admin", nil)
	for _, tc := range []struct {
		path, contentType, marker string
	}{
		{"/admin/speed", "text/html; charset=utf-8", "Ограничение скорости аккаунта"},
		{"/admin/speed/style.css", "text/css; charset=utf-8", "--bg:#0b1220"},
		{"/admin/speed/app.js", "application/javascript; charset=utf-8", "idempotency_key"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", tc.path, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Content-Type"); got != tc.contentType {
			t.Fatalf("%s content type=%q", tc.path, got)
		}
		if !strings.Contains(rec.Body.String(), tc.marker) {
			t.Fatalf("%s missing marker %q", tc.path, tc.marker)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s should not be cached", tc.path)
		}
	}
}

func TestAdminSpeedPolicyUIKeepsBearerTokenInMemoryAndRetryKeyInSession(t *testing.T) {
	_, handler := newRegionAdminTestHandler("super_admin", nil)
	req := httptest.NewRequest(http.MethodGet, "/admin/speed/app.js", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	if strings.Contains(body, "localStorage") || strings.Contains(body, `sessionStorage.setItem("access_token"`) || strings.Contains(body, `sessionStorage.setItem("token"`) {
		t.Fatal("administrator bearer token must not be persisted in browser storage")
	}
	if !strings.Contains(body, `sessionStorage.setItem("alexhost31.speed-policy."`) || !strings.Contains(body, "var keyFor=function(fingerprint)") {
		t.Fatal("pending idempotency keys must survive a page refresh within the browser tab")
	}
	if !strings.Contains(body, "/api/v1/admin/accounts/search?q=") || !strings.Contains(body, "/devices") {
		t.Fatal("UI must search accounts and load active devices from the administrator API")
	}
	for _, marker := range []string{"dataset.regionName", "dataset.regionAvailable", "if(!regionAvailable)", "VPN-локация недоступна", "Несколько активных привязок", "subscriptionStatus!==\"active\"", "activeDevices<1", "el(\"apply\").disabled=false"} {
		if !strings.Contains(body, marker) { t.Fatalf("UI must prevent speed changes for ineligible account state: missing %q", marker) }
	}
	if strings.Contains(body, `id="accountID"`) || strings.Contains(body, `id="deviceID"`) {
		t.Fatal("UI must not require administrators to enter raw UUIDs manually")
	}
	pageReq := httptest.NewRequest(http.MethodGet, "/admin/speed", nil)
	pageRec := httptest.NewRecorder()
	handler.ServeHTTP(pageRec, pageReq)
	if !strings.Contains(pageRec.Body.String(), "clients.speed.write") {
		t.Fatal("page should explain the required administrator permission")
	}
}
