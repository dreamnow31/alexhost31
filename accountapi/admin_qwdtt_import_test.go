package accountapi

import "testing"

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
}
