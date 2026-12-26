package accountapi

import (
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"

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

func TestValidateWDTTImportCommitPerRecordOverrides(t *testing.T) {
	validKey := strings.Repeat("a", 64)
	expiry := "2027-01-01T00:00:00Z"
	deviceLimit := 10
	quotaBytes := int64(0)
	base := WDTTImportCommitRequest{
		PanelURL: "https://wdtt.example/wdtt",
		Username: "admin",
		Password: "secret",
		PlanID: "personal",
		IdempotencyKey: "wdtt-import-batch-0001",
		SelectedSourceKeys: []string{validKey},
		UserOverrides: []WDTTImportUserOverride{{
			SourceFingerprint: validKey,
			Username: "alex_wdtt_123",
			PlanID: "personal",
			ExpiresAt: &expiry,
			TargetDeviceLimit: &deviceLimit,
			QuotaBytes: &quotaBytes,
		}},
	}
	if err := validateWDTTImportCommit(base); err != nil {
		t.Fatalf("valid per-record override rejected: %v", err)
	}
	cases := []struct {
		name string
		mutate func(*WDTTImportCommitRequest)
	}{
		{"partial override set", func(v *WDTTImportCommitRequest) { v.SelectedSourceKeys = append(v.SelectedSourceKeys, strings.Repeat("b", 64)) }},
		{"wrong fingerprint", func(v *WDTTImportCommitRequest) { v.UserOverrides[0].SourceFingerprint = strings.Repeat("b", 64) }},
		{"invalid username", func(v *WDTTImportCommitRequest) { v.UserOverrides[0].Username = "bad username" }},
		{"invalid plan", func(v *WDTTImportCommitRequest) { v.UserOverrides[0].PlanID = "../main" }},
		{"invalid expiry", func(v *WDTTImportCommitRequest) { invalidExpiry := "tomorrow"; v.UserOverrides[0].ExpiresAt = &invalidExpiry }},
		{"missing expiry", func(v *WDTTImportCommitRequest) { v.UserOverrides[0].ExpiresAt = nil }},
		{"invalid device limit", func(v *WDTTImportCommitRequest) { zero := 0; v.UserOverrides[0].TargetDeviceLimit = &zero }},
		{"missing device limit", func(v *WDTTImportCommitRequest) { v.UserOverrides[0].TargetDeviceLimit = nil }},
		{"negative quota", func(v *WDTTImportCommitRequest) { negative := int64(-1); v.UserOverrides[0].QuotaBytes = &negative }},
		{"missing quota", func(v *WDTTImportCommitRequest) { v.UserOverrides[0].QuotaBytes = nil }},
		{"duplicate override", func(v *WDTTImportCommitRequest) { v.UserOverrides = append(v.UserOverrides, v.UserOverrides[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := base
			v.SelectedSourceKeys = append([]string(nil), base.SelectedSourceKeys...)
			v.UserOverrides = append([]WDTTImportUserOverride(nil), base.UserOverrides...)
			tc.mutate(&v)
			if err := validateWDTTImportCommit(v); err == nil {
				t.Fatal("invalid per-record override accepted")
			}
		})
	}
}

func TestWDTTImportPreviewResponseAdvertisesPerRecordOverrideCapability(t *testing.T) {
	payload, err := json.Marshal(wdttImportPreviewResponse{
		Preview: wdttimport.Preview{
			SourceVersion: "1.5.76",
			SourceNamespace: "https://wdtt.example/panel",
			Total: 1,
		},
		SupportsUserOverrides: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["supports_user_overrides"] != true || decoded["source_version"] != "1.5.76" {
		t.Fatalf("preview capability response is not flattened correctly: %s", payload)
	}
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
