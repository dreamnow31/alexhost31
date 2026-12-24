package accountapi

import (
 "encoding/json"
 "net/http/httptest"
 "strings"
 "testing"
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
