package accountapi

import (
 "net/http"
 "net/http/httptest"
 "fmt"
 "strings"
 "testing"
 "encoding/json"
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"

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


func TestWDTTOfflineIdentityKeyIsStableAndNamespaceScoped(t *testing.T) {
	master := []byte(strings.Repeat("master-secret-", 4))
	first := deriveWDTTOfflineIdentityKey(master, "offline-0123456789abcdef0123456789abcdef")
	repeated := deriveWDTTOfflineIdentityKey(master, "offline-0123456789abcdef0123456789abcdef")
	other := deriveWDTTOfflineIdentityKey(master, "offline-fedcba9876543210fedcba9876543210")
	if !hmac.Equal(first, repeated) {
		t.Fatal("same source namespace must derive the same identity key")
	}
	if hmac.Equal(first, other) {
		t.Fatal("different source namespaces must derive different identity keys")
	}
	if len(first) != sha256.Size || len(hex.EncodeToString(first)) != 64 {
		t.Fatalf("derived identity key has unexpected size: %d", len(first))
	}
	clear(first)
	clear(repeated)
	clear(other)
}

func TestWDTTOfflineImportRecordSignatureBindsNamespaceFingerprintAndUsername(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	record := WDTTOfflineImportRecord{
		User: wdttimport.PreviewUser{
			SourceKey: strings.Repeat("a", 64),
			Username: "wdtt_" + strings.Repeat("a", 20),
		},
	}
	record.Signature = signWDTTOfflineImportRecord(key, "offline-0123456789abcdef0123456789abcdef", record.User)
	if !verifyWDTTOfflineImportRecord(key, "offline-0123456789abcdef0123456789abcdef", record) {
		t.Fatal("valid signed offline import record was rejected")
	}
	record.User.Username = "wdtt_" + strings.Repeat("b", 20)
	if verifyWDTTOfflineImportRecord(key, "offline-0123456789abcdef0123456789abcdef", record) {
		t.Fatal("changed username must invalidate the record signature")
	}
	record.User.Username = "wdtt_" + strings.Repeat("a", 20)
	record.User.TargetDeviceLimit = 10
	if verifyWDTTOfflineImportRecord(key, "offline-0123456789abcdef0123456789abcdef", record) {
		t.Fatal("changed normalized import data must invalidate the record signature")
	}
	record.User.TargetDeviceLimit = 0
	if verifyWDTTOfflineImportRecord(key, "offline-fedcba9876543210fedcba9876543210", record) {
		t.Fatal("changed source namespace must invalidate the record signature")
	}
}

func TestValidateWDTTOfflineImportCommit(t *testing.T) {
	fingerprint := strings.Repeat("a", 64)
	base := WDTTOfflineImportCommitRequest{
		SourceNamespace: "offline-0123456789abcdef0123456789abcdef",
		PlanID: "personal",
		IdempotencyKey: "offline-import-batch-0001",
		Records: []WDTTOfflineImportRecord{{
			User: wdttimport.PreviewUser{
				SourceKey: fingerprint,
				Username: "wdtt_" + fingerprint[:20],
				Active: true,
				ActiveKnown: true,
				SourceDeviceLimit: 5,
				TargetDeviceLimit: 5,
				Importable: true,
				RequiresPasswordReset: true,
			},
			Signature: strings.Repeat("b", 64),
		}},
	}
	if err := validateWDTTOfflineImportCommit(base); err != nil {
		t.Fatalf("valid offline import request rejected: %v", err)
	}
	cases := []struct {
		name string
		mutate func(*WDTTOfflineImportCommitRequest)
	}{
		{"invalid source namespace", func(v *WDTTOfflineImportCommitRequest) { v.SourceNamespace = "https://legacy.example" }},
		{"missing password reset requirement", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.RequiresPasswordReset = false }},
		{"inactive status unknown", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.ActiveKnown = false }},
		{"inactive account", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.Active = false }},
		{"expiry needs review", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.ExpiryNeedsReview = true }},
		{"duplicate fingerprint", func(v *WDTTOfflineImportCommitRequest) { v.Records = append(v.Records, v.Records[0]) }},
		{"device limit exceeds source", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.TargetDeviceLimit = v.Records[0].User.SourceDeviceLimit + 1 }},
		{"duplicate flag cannot be importable", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.Duplicate = true }},
		{"billable device count mismatch", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.BillableDevices = 1 }},
		{"extra device charge mismatch", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.ExtraDeviceMonthlyKopecks = 2000 }},
		{"device IDs exceed bound count", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.DeviceIDs = []string{"device-1"} }},
		{"oversized display name", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.DisplayName = strings.Repeat("x", 101) }},
		{"oversized traffic label", func(v *WDTTOfflineImportCommitRequest) { v.Records[0].User.TrafficUsedLabel = strings.Repeat("x", 65) }},
		{"too many selected records", func(v *WDTTOfflineImportCommitRequest) {
			v.Records = make([]WDTTOfflineImportRecord, 21)
			for i := range v.Records {
				fp := fmt.Sprintf("%064x", i+1)
				v.Records[i] = WDTTOfflineImportRecord{
					User: wdttimport.PreviewUser{SourceKey: fp, Username: "wdtt_" + fp[:20], ActiveKnown: true, SourceDeviceLimit: 5, TargetDeviceLimit: 5, Importable: true, RequiresPasswordReset: true},
					Signature: strings.Repeat("b", 64),
				}
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := base
			value.Records = append([]WDTTOfflineImportRecord(nil), base.Records...)
			tc.mutate(&value)
			if err := validateWDTTOfflineImportCommit(value); err == nil {
				t.Fatal("invalid offline import request accepted")
			}
		})
	}
}

func TestWDTTOfflineIdentityKeyEndpointIsSuperAdminOnlyAndNoStore(t *testing.T) {
	namespace := "offline-0123456789abcdef0123456789abcdef"
	store := &testAdminStore{identity: AdminIdentity{ID: "admin-1", Email: "admin@example.com", Role: "super_admin"}}
	handler := NewHTTPHandlerWithAdminAndWDTTImport(store, YooMoneyConfig{}, true, []byte(strings.Repeat("m", 32)))
	body := `{"source_namespace":"` + namespace + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/import/wdtt/offline/identity-key", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer admin-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("identity key status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("identity key response cache policy=%q", rec.Header().Get("Cache-Control"))
	}
	var response WDTTOfflineIdentityKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode identity key response: %v", err)
	}
	if response.SourceNamespace != namespace || len(response.IdentityKey) != 64 {
		t.Fatalf("unexpected identity key response: %#v", response)
	}

	readOnly := &testAdminStore{identity: AdminIdentity{ID: "support-1", Email: "support@example.com", Role: "support_readonly"}}
	readOnlyHandler := NewHTTPHandlerWithAdminAndWDTTImport(readOnly, YooMoneyConfig{}, true, []byte(strings.Repeat("m", 32)))
	readOnlyReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/import/wdtt/offline/identity-key", strings.NewReader(body))
	readOnlyReq.Header.Set("Authorization", "Bearer admin-token")
	readOnlyRec := httptest.NewRecorder()
	readOnlyHandler.ServeHTTP(readOnlyRec, readOnlyReq)
	if readOnlyRec.Code != http.StatusForbidden {
		t.Fatalf("read-only identity key status=%d body=%s", readOnlyRec.Code, readOnlyRec.Body.String())
	}
}


func TestWDTTOfflineCommitIsSuperAdminOnly(t *testing.T) {
	store := &testAdminStore{identity: AdminIdentity{ID: "support-1", Email: "support@example.com", Role: "support_readonly"}}
	handler := NewHTTPHandlerWithAdminAndWDTTImport(store, YooMoneyConfig{}, true, []byte(strings.Repeat("m", 32)))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/import/wdtt/offline/commit", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer admin-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read-only offline commit status=%d body=%s", rec.Code, rec.Body.String())
	}
}
