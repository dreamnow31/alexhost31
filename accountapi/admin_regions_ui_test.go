package accountapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminRegionsUIRoutes(t *testing.T) {
	_, handler := newRegionAdminTestHandler("super_admin", nil)
	for _, path := range []struct{ path, contentType, marker string }{
		{"/admin/regions", "text/html; charset=utf-8", "Управление VPN-локациями"},
		{"/admin/regions/style.css", "text/css; charset=utf-8", "--bg:#0b1220"},
		{"/admin/regions/app.js", "application/javascript; charset=utf-8", "/api/v1/admin/regions"},
	} {
		req := httptest.NewRequest(http.MethodGet, path.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK { t.Fatalf("%s status=%d body=%s", path.path, rec.Code, rec.Body.String()) }
		if got := rec.Header().Get("Content-Type"); got != path.contentType { t.Fatalf("%s content type=%q", path.path, got) }
		if !strings.Contains(rec.Body.String(), path.marker) { t.Fatalf("%s missing marker %q", path.path, path.marker) }
		if rec.Header().Get("Cache-Control") != "no-store" { t.Fatalf("%s should not be cached", path.path) }
	}
}

func TestAdminRegionsPageDoesNotExposeSessionTokenStorage(t *testing.T) {
	_, handler := newRegionAdminTestHandler("super_admin", nil)
	req := httptest.NewRequest(http.MethodGet, "/admin/regions/app.js", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "localStorage") || strings.Contains(rec.Body.String(), "sessionStorage") {
		t.Fatal("admin bearer token must not be persisted in browser storage")
	}
}
