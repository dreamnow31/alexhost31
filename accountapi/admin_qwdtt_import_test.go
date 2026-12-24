package accountapi

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "wg-turn-client/wdttimport"
)

func TestQWDTTImportNamespaceIsDistinctAndRequiresHTTPS(t *testing.T) {
	namespace, err := qwdttImportNamespace("https://vpn.example.com/qwdtt")
	if err != nil {
		t.Fatal(err)
	}
	if namespace != "qwdtt+https://vpn.example.com/qwdtt" {
		t.Fatalf("unexpected qWDTT namespace %q", namespace)
	}
	for _, value := range []string{
		"http://vpn.example.com",
		"https://user:pass@vpn.example.com",
		"https://vpn.example.com/?token=secret",
		"https://vpn.example.com/#fragment",
	} {
		if _, err := qwdttImportNamespace(value); err == nil {
			t.Fatalf("accepted unsafe qWDTT URL %q", value)
		}
	}
	wdttNamespace := "https://vpn.example.com/qwdtt"
	if namespace == wdttNamespace {
		t.Fatal("qWDTT and WDTT source namespaces must not collide")
	}
	canonicalA, err := qwdttImportNamespace("https://VPN.EXAMPLE.COM:443/qwdtt/")
	if err != nil { t.Fatal(err) }
	canonicalB, err := qwdttImportNamespace("https://vpn.example.com/qwdtt")
	if err != nil { t.Fatal(err) }
	if canonicalA != canonicalB {
		t.Fatalf("equivalent HTTPS source URLs must share a namespace: %q != %q", canonicalA, canonicalB)
	}
}

func TestQWDTTImportSnapshotTokenBindsSourceAndMetadata(t *testing.T) {
 key := []byte(strings.Repeat("k",32))
 passwords := map[string]json.RawMessage{
  "source-password": json.RawMessage(`{"label":"Alice","max_devices":2,"expires_at":2000000000}`),
 }
 first, err := qwdttSnapshotToken("qwdtt+https://qwdtt.example", passwords, key)
 if err != nil { t.Fatal(err) }
 same, err := qwdttSnapshotToken("qwdtt+https://qwdtt.example", passwords, key)
 if err != nil || first != same { t.Fatalf("snapshot token is not deterministic: %q %q %v", first, same, err) }
 changed := map[string]json.RawMessage{
  "source-password": json.RawMessage(`{"label":"Alice","max_devices":3,"expires_at":2000000000}`),
 }
 other, err := qwdttSnapshotToken("qwdtt+https://qwdtt.example", changed, key)
 if err != nil { t.Fatal(err) }
 if first == other { t.Fatal("metadata changes must invalidate the preview snapshot") }
}

func TestDecodeQWDTTImportBodyRejectsDevicePrivateKeyMap(t *testing.T) {
 body := `{"source_url":"https://qwdtt.example","passwords":{},"devices":{"d1":{"priv_key":"private"}}}`
 request := httptest.NewRequest("POST", "/api/v1/admin/import/qwdtt/preview", strings.NewReader(body))
 var decoded QWDTTImportPreviewRequest
 if err := decodeQWDTTImportBody(httptest.NewRecorder(), request, &decoded); err == nil {
  t.Fatal("device map/private keys must not be accepted by qWDTT import API")
 }
}

type qwdttImportTestStore struct {
 *testAdminStore
 commitCalls int
}

func (s *qwdttImportTestStore) ExistingAccountUsernames(context.Context, []string) (map[string]bool, error) {
 return map[string]bool{}, nil
}

func (s *qwdttImportTestStore) ImportWDTTAccounts(context.Context, string, string, string, AdminIdentity, string, []wdttimport.PreviewUser) (WDTTImportCommitResult, error) {
 s.commitCalls++
 return WDTTImportCommitResult{BatchID:"synthetic-batch",Imported:1}, nil
}

func (s *qwdttImportTestStore) CompleteImportedAccountSetup(string, string) error { return nil }

func (s *qwdttImportTestStore) ReissueImportedAccountSetupToken(string, string, AdminIdentity, string) (WDTTImportAccountResult, error) {
 return WDTTImportAccountResult{}, nil
}

func TestQWDTTCommitRejectsChangedBackupBeforeCallingStorage(t *testing.T) {
 key:=[]byte(strings.Repeat("k",32))
 sourceURL:="https://qwdtt.example"
 original:=map[string]json.RawMessage{
  "legacy-password":json.RawMessage(`{"label":"Alice","device_ids":["d1"],"max_devices":5,"expires_at":2000000000,"down_bytes":10,"up_bytes":20}`),
 }
 changed:=map[string]json.RawMessage{
  "legacy-password":json.RawMessage(`{"label":"Alice","device_ids":["d1"],"max_devices":6,"expires_at":2000000000,"down_bytes":10,"up_bytes":20}`),
 }
 namespace,err:=qwdttImportNamespace(sourceURL)
 if err!=nil{t.Fatal(err)}
 snapshot,err:=qwdttSnapshotToken(namespace,original,key)
 if err!=nil{t.Fatal(err)}
 body,err:=json.Marshal(QWDTTImportCommitRequest{
  SourceURL:sourceURL,Passwords:changed,SnapshotToken:snapshot,PlanID:"personal",
  IdempotencyKey:"qwdtt-import-batch-0001",SelectedSourceKeys:[]string{strings.Repeat("a",64)},
 })
 if err!=nil{t.Fatal(err)}
 store:=&qwdttImportTestStore{testAdminStore:&testAdminStore{
  identity:AdminIdentity{ID:"admin-1",Email:"admin@example.com",Role:"super_admin"},
 }}
 handler:=NewHTTPHandlerWithAdminAndWDTTImport(store,YooMoneyConfig{},true,key)
 req:=httptest.NewRequest("POST","/api/v1/admin/import/qwdtt/commit",strings.NewReader(string(body)))
 req.Header.Set("Authorization","Bearer admin-token")
 rec:=httptest.NewRecorder()
 handler.ServeHTTP(rec,req)
 if rec.Code!=http.StatusConflict{t.Fatalf("changed backup status=%d body=%s",rec.Code,rec.Body.String())}
 if store.commitCalls!=0{t.Fatalf("storage commit was called %d times for changed backup",store.commitCalls)}
}
