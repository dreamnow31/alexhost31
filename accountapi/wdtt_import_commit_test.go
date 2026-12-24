package accountapi

import (
 "net/http"
 "net/http/httptest"
 "fmt"
 "strings"
 "testing"
 "time"
 "wg-turn-client/wdttimport"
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
  {"too many users",func(v *WDTTImportCommitRequest){v.SelectedSourceKeys=make([]string,21);for i:=range v.SelectedSourceKeys{v.SelectedSourceKeys[i]=fmt.Sprintf("%064x",i+1)}}},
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

func qwdttPreviewFixture(t *testing.T) []wdttimport.PreviewUser {
 t.Helper()
 raw:=[]byte(`{"passwords":{"legacy-secret":{"label":"Synthetic","device_ids":["d1","d2"],"max_devices":7,"expires_at":2000000000,"down_bytes":123,"up_bytes":456}}}`)
 users,err:=wdttimport.ParseQWDTTBackup(raw)
 if err!=nil{t.Fatal(err)}
 preview,err:=wdttimport.BuildPreview(users,wdttimport.ImportPolicy{
  Now:time.Unix(1900000000,0).UTC(),
  SourceNamespace:"qwdtt+https://synthetic.invalid",
  SourceSystem:"qwdtt",
  SourceVersion:"qwdtt-passwords-json",
  FingerprintKey:[]byte(strings.Repeat("k",32)),
 })
 if err!=nil{t.Fatal(err)}
 if preview.Importable!=1||len(preview.Users)!=1{t.Fatalf("fixture did not produce one importable record: %+v",preview)}
 return preview.Users
}

func TestQWDTTPreviewPassesTransactionalCommitValidation(t *testing.T) {
 users:=qwdttPreviewFixture(t)
 source,version,maxDevices,err:=validateWDTTImportPreviewUsers(users)
 if err!=nil{t.Fatalf("valid synthetic qWDTT record rejected: %v",err)}
 if source!="qwdtt"||version!="qwdtt-passwords-json"||maxDevices!=wdttimport.QWDTTMaxDevices{
  t.Fatalf("unexpected validated source metadata: %q %q %d",source,version,maxDevices)
 }
}

func TestQWDTTCommitValidationRejectsTamperedOrMixedPreview(t *testing.T) {
 cases:=[]struct{name string;mutate func([]wdttimport.PreviewUser) []wdttimport.PreviewUser}{
  {"missing source device limit",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{v[0].SourceDeviceLimit=0;return v}},
  {"target exceeds source limit",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{v[0].TargetDeviceLimit=v[0].SourceDeviceLimit+1;return v}},
  {"bound devices exceed target",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{v[0].BoundDevices=v[0].TargetDeviceLimit+1;return v}},
  {"active state unknown",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{v[0].ActiveKnown=false;return v}},
  {"source record not importable",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{v[0].Importable=false;return v}},
  {"source systems mixed",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{second:=v[0];second.SourceKey=strings.Repeat("b",64);second.SourceSystem="wdtt";return append(v,second)}},
  {"duplicate source fingerprint",func(v []wdttimport.PreviewUser) []wdttimport.PreviewUser{return append(v,v[0])}},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){
  users:=qwdttPreviewFixture(t)
  users=tc.mutate(users)
  if _,_,_,err:=validateWDTTImportPreviewUsers(users);err==nil{t.Fatal("unsafe or inconsistent preview accepted")}
 })}
}
