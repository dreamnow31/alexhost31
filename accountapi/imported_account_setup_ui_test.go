package accountapi

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestImportedAccountSetupAssetsAreServedWithNoStore(t *testing.T) {
 store := &testAdminStore{}
 handler := NewHTTPHandlerWithAdminAndWDTTImport(store, YooMoneyConfig{}, false, nil)

 cases := []struct {
  path string
  contentType string
  contains []string
 }{
  {"/setup-password", "text/html; charset=utf-8", []string{"Завершение регистрации", "downloadCredentials"}},
  {"/setup-password/style.css", "text/css; charset=utf-8", []string{".download[hidden]"}},
  {"/setup-password/app.js", "application/javascript; charset=utf-8", []string{"AlexHost31-login.txt", "link.click()", "Скачать файл с логином и паролем", "TextEncoder", "replaceState", "12 до 72 байт"}},
 }
 for _, tc := range cases {
  t.Run(tc.path, func(t *testing.T) {
   req := httptest.NewRequest(http.MethodGet, tc.path, nil)
   rec := httptest.NewRecorder()
   handler.ServeHTTP(rec, req)
   if rec.Code != http.StatusOK { t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String()) }
   if got := rec.Header().Get("Content-Type"); got != tc.contentType { t.Fatalf("content type=%q want %q", got, tc.contentType) }
   if got := rec.Header().Get("Cache-Control"); got != "no-store" { t.Fatalf("cache control=%q", got) }
   for _, expected := range tc.contains {
    if !strings.Contains(rec.Body.String(), expected) { t.Errorf("response does not contain %q", expected) }
   }
  })
 }
}

func TestImportedAccountSetupPageHasRestrictiveCSP(t *testing.T) {
 handler := NewHTTPHandlerWithAdminAndWDTTImport(&testAdminStore{}, YooMoneyConfig{}, false, nil)
 rec := httptest.NewRecorder()
 handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/setup-password", nil))
 csp := rec.Header().Get("Content-Security-Policy")
 for _, directive := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'"} {
  if !strings.Contains(csp, directive) { t.Errorf("CSP %q missing %q", csp, directive) }
 }
}
