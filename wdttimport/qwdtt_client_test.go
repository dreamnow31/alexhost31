package wdttimport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQWDTTClientFetchUsersUsesBearerAndReadOnlyEndpoint(t *testing.T) {
	var called bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != http.MethodGet || r.URL.Path != "/region/admin/passwords" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer qwdtt-admin-secret" {
			t.Fatal("admin token was not sent as bearer authorization")
		}
		if r.URL.RawQuery != "" {
			t.Fatal("admin token or other data leaked into query string")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"passwords":[{"password":"legacy-client-key","label":"Alice","vk_hash":"vk-hash","ports":"56000,56001,9000","max_devices":7,"device_ids":["d1","d2","d2"],"expires_at":2000000000,"is_deactivated":false,"down_bytes":1200,"up_bytes":800,"active_devices":1}]}`))
	}))
	defer srv.Close()
	client, err := NewQWDTTClient(srv.URL+"/region", "qwdtt-admin-secret", srv.Client())
	if err != nil { t.Fatal(err) }
	users, err := client.FetchUsers(context.Background())
	if err != nil { t.Fatal(err) }
	if !called || len(users) != 1 { t.Fatalf("unexpected users: %+v", users) }
	u := users[0]
	if u.PasswordKey != "legacy-client-key" || u.Password != "" || u.Comment != "Alice" {
		t.Fatalf("source identity mapping is unsafe: %+v", u)
	}
	if u.MaxDevices != 7 || u.DevicesBound != 2 || u.ExpiresAt != 2000000000 || u.Active == nil || !*u.Active {
		t.Fatalf("client fields were not mapped: %+v", u)
	}
	if u.DownBytes != 1200 || u.UpBytes != 800 || u.SourceVkHash != "vk-hash" || u.SourcePorts != "56000,56001,9000" {
		t.Fatalf("migration metadata missing: %+v", u)
	}
}

func TestQWDTTClientMapsUnlimitedAndLegacyDeviceLimit(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"passwords":[{"password":"legacy","max_devices":0,"expires_at":0,"is_deactivated":true}]}`))
	}))
	defer srv.Close()
	client, err := NewQWDTTClient(srv.URL, "token", srv.Client())
	if err != nil { t.Fatal(err) }
	users, err := client.FetchUsers(context.Background())
	if err != nil { t.Fatal(err) }
	if len(users) != 1 || users[0].MaxDevices != 1 || users[0].ExpiresLabel != "бессрочно" || users[0].Active == nil || *users[0].Active {
		t.Fatalf("legacy mapping: %+v", users)
	}
}

func TestQWDTTClientRejectsUnsafeURLAndCrossOriginRedirect(t *testing.T) {
	for _, raw := range []string{"http://example.test", "https://u:p@example.test", "https://example.test/?token=x", "https://example.test/#x"} {
		if _, err := NewQWDTTClient(raw, "token", nil); err == nil { t.Fatalf("accepted unsafe URL %q", raw) }
	}
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"passwords":[]}`))
	}))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/admin/passwords", http.StatusFound)
	}))
	defer source.Close()
	hc := source.Client()
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }
	client, err := NewQWDTTClient(source.URL, "token", hc)
	if err != nil { t.Fatal(err) }
	if _, err = client.FetchUsers(context.Background()); err == nil { t.Fatal("cross-origin redirect accepted") }
}

func TestQWDTTPreviewDoesNotExposeSourcePassword(t *testing.T) {
	active := true
	users := []User{{
		PasswordKey: "source-password",
		Comment: "Client",
		MaxDevices: 2,
		Active: &active,
		ExpiresAt: 2_000_000_000,
		SourceSystem: "qwdtt",
		SourceVersion: qwdttSourceVersion,
		SourceVkHash: "source-vk-hash",
		SourcePorts: "56000,56001,9000",
	}}
	p, err := BuildPreview(users, ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))})
	if err != nil { t.Fatal(err) }
	if p.Importable != 1 || p.SourceVersion != qwdttSourceVersion { t.Fatalf("preview: %+v", p) }
	if strings.Contains(mustJSON(p), "source-password") || strings.Contains(mustJSON(p), "source-vk-hash") || strings.Contains(mustJSON(p), "56000") {
		t.Fatal("sensitive source data leaked into preview")
	}
	if p.Users[0].SourceSystem != "qwdtt" || p.Users[0].SourceVersion != qwdttSourceVersion {
		t.Fatalf("server-side source metadata missing: %+v", p.Users[0])
	}
}

func TestQWDTTPreviewSupportsAlexHost31DeviceCap(t *testing.T) {
 active := true
 policy := ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))}
 valid := User{PasswordKey:"qwdtt-fifty", MaxDevices:50, Active:&active, ExpiresAt:2_000_000_000, SourceSystem:"qwdtt", SourceVersion:qwdttSourceVersion}
 preview, err := BuildPreview([]User{valid}, policy)
 if err != nil { t.Fatal(err) }
 if preview.Importable != 1 || preview.Users[0].TargetDeviceLimit != 50 { t.Fatalf("50-device qWDTT client should be importable: %+v", preview) }
 invalid := valid
 invalid.PasswordKey = "qwdtt-fifty-one"
 invalid.MaxDevices = 51
 preview, err = BuildPreview([]User{invalid}, policy)
 if err != nil { t.Fatal(err) }
 if preview.Invalid != 1 || preview.Importable != 0 { t.Fatalf("client above AlexHost31 device cap should be rejected: %+v", preview) }
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
