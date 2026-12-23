package accountapi

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestValidateWDTTImportCommit(t *testing.T) {
 validKey:=strings.Repeat("a",64)
 base:=WDTTImportCommitRequest{
  PanelURL:"https://wdtt.example/wdtt",Username:"admin",Password:"secret",
  PlanID:"personal",IdempotencyKey:"wdtt-import-batch-0001",SelectedSourceKeys:[]string{validKey},
 }
 if err:=validateWDTTImportCommit(base);err!=nil{t.Fatalf("valid request rejected: %v",err)}
 cases:=[]struct{name string;mutate func(*WDTTImportCommitRequest)}{
  {"empty selection",func(v *WDTTImportCommitRequest){v.SelectedSourceKeys=nil}},
  {"malformed fingerprint",func(v *WDTTImportCommitRequest){v.SelectedSourceKeys=[]string{"not-a-fingerprint"}}},
  {"duplicate fingerprint",func(v *WDTTImportCommitRequest){v.SelectedSourceKeys=[]string{validKey,validKey}}},
  {"short idempotency key",func(v *WDTTImportCommitRequest){v.IdempotencyKey="short"}},
  {"missing plan",func(v *WDTTImportCommitRequest){v.PlanID=""}},
  {"too many users",func(v *WDTTImportCommitRequest){v.SelectedSourceKeys=make([]string,21);for i:=range v.SelectedSourceKeys{v.SelectedSourceKeys[i]=strings.Repeat("a",63)+string(rune('a'+i%26))}}},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){v:=base;v.SelectedSourceKeys=append([]string(nil),base.SelectedSourceKeys...);tc.mutate(&v);if err:=validateWDTTImportCommit(v);err==nil{t.Fatal("invalid commit request accepted")}})}
}

func TestWDTTImportCommitIsSuperAdminOnly(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"support@example.com",Role:"support_readonly"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,[]byte(strings.Repeat("k",32)))
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/import/wdtt/commit",strings.NewReader(`{}`))
 req.Header.Set("Authorization","Bearer admin-token")
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusForbidden{t.Fatalf("read-only administrator status=%d body=%s",rec.Code,rec.Body.String())}
}

func TestImportedAccountSetupValidatesInputBeforeStorage(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,nil)
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/auth/password-setup",strings.NewReader(`{"token":"short","password":"short"}`))
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusBadRequest{t.Fatalf("invalid setup request status=%d body=%s",rec.Code,rec.Body.String())}
}

func TestWDTTSetupTokenReissueIsSuperAdminOnly(t *testing.T) {
 store:=&testAdminStore{identity:AdminIdentity{ID:"admin-1",Email:"support@example.com",Role:"support_readonly"}}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,[]byte(strings.Repeat("k",32)))
 req:=httptest.NewRequest(http.MethodPost,"/api/v1/admin/import/wdtt/setup-token/reissue",strings.NewReader(`{"source_namespace":"https://wdtt.example/wdtt","source_fingerprint":"`+strings.Repeat("a",64)+`"}`))
 req.Header.Set("Authorization","Bearer admin-token")
 rec:=httptest.NewRecorder();handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusForbidden{t.Fatalf("read-only administrator status=%d body=%s",rec.Code,rec.Body.String())}
}
