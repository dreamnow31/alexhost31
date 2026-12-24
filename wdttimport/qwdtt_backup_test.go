package wdttimport

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseQWDTTBackupReadsPasswordsOnly(t *testing.T) {
	raw := []byte(`{
		"passwords": {
			"client-key-1": {
				"label":"Alice","device_id":"legacy-device","device_ids":["d1","d2","d2"],
				"max_devices":7,"expires_at":2000000000,"down_bytes":1200,"up_bytes":800,
				"vk_hash":"vk-hash","ports":"56000,56001,9000","is_deactivated":false
			}
		},
		"devices": {
			"d1":{"priv_key":"must-not-be-imported","pub_key":"public","ip":"10.0.0.2"}
		}
	}`)
	users, err := ParseQWDTTBackup(raw)
	if err != nil { t.Fatal(err) }
	if len(users) != 1 { t.Fatalf("users: %+v", users) }
	u := users[0]
	if u.PasswordKey != "client-key-1" || u.Password != "" || u.Comment != "Alice" {
		t.Fatalf("client identity mapping: %+v", u)
	}
	if u.MaxDevices != 7 || u.DevicesBound != 2 || u.ExpiresAt != 2000000000 || u.Active == nil || !*u.Active {
		t.Fatalf("client state mapping: %+v", u)
	}
	if u.DownBytes != 1200 || u.UpBytes != 800 || u.SourceVkHash != "vk-hash" || u.SourcePorts != "56000,56001,9000" {
		t.Fatalf("migration metadata missing: %+v", u)
	}
	preview, err := BuildPreview(users, ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))})
	if err != nil { t.Fatal(err) }
	encoded, _ := json.Marshal(preview)
	if strings.Contains(string(encoded), "client-key-1") || strings.Contains(string(encoded), "must-not-be-imported") || strings.Contains(string(encoded), "vk-hash") {
		t.Fatal("source credential, device key, or private metadata leaked into preview")
	}
	if preview.SourceVersion != qwdttBackupSourceVersion || preview.Importable != 1 {
		t.Fatalf("preview: %+v", preview)
	}
}

func TestParseQWDTTBackupMapsUnlimitedAndLegacyDeviceLimit(t *testing.T) {
	raw := []byte(`{"passwords":{"legacy":{"max_devices":0,"expires_at":0,"down_bytes":0,"up_bytes":0,"device_ids":null}}}`)
	users, err := ParseQWDTTBackup(raw)
	if err != nil { t.Fatal(err) }
	if len(users) != 1 || users[0].MaxDevices != 1 || users[0].ExpiresLabel != "бессрочно" || users[0].Active == nil || !*users[0].Active {
		t.Fatalf("legacy mapping: %+v", users)
	}
	preview, err := BuildPreview(users, ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))})
	if err != nil { t.Fatal(err) }
	if preview.Importable != 1 || preview.Users[0].ExpiresAt != nil {
		t.Fatalf("unlimited client should be importable: %+v", preview)
	}
}

func TestParseQWDTTBackupMarksMalformedRecordsInvalid(t *testing.T) {
	raw := []byte(`{"passwords":{"broken":{"max_devices":"many","expires_at":0,"down_bytes":0,"up_bytes":0}}}`)
	users, err := ParseQWDTTBackup(raw)
	if err != nil { t.Fatal(err) }
	if len(users) != 1 || users[0].MaxDevices >= 1 {
		t.Fatalf("malformed record should remain non-importable: %+v", users)
	}
	preview, err := BuildPreview(users, ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))})
	if err != nil { t.Fatal(err) }
	if preview.Invalid != 1 || preview.Importable != 0 { t.Fatalf("malformed record was imported: %+v", preview) }
}

func TestParseQWDTTBackupRejectsMissingPasswordsAndOversizedInput(t *testing.T) {
	if _, err := ParseQWDTTBackup([]byte(`{"devices":{}}`)); err == nil { t.Fatal("missing passwords map accepted") }
	if _, err := ParseQWDTTBackup(make([]byte, qwdttBackupMaxBytes+1)); err == nil { t.Fatal("oversized backup accepted") }
}

func TestParseQWDTTBackupRejectsUnrecognizedClientFields(t *testing.T) {
 raw := []byte(`{"passwords":{"client":{"max_devices":1,"expires_at":0,"down_bytes":0,"up_bytes":0,"priv_key":"must-not-be-uploaded"}}}`)
 if _, err := ParseQWDTTBackup(raw); err == nil {
  t.Fatal("unrecognized client field/private key must be rejected")
 }
}

func TestParseQWDTTBackupHoldsUnknownLegacyMultiDeviceCount(t *testing.T) {
 raw := []byte(`{"passwords":{"legacy-multi":{"device_id":"multi","device_ids":null,"max_devices":5,"expires_at":2000000000,"down_bytes":0,"up_bytes":0}}}`)
 users, err := ParseQWDTTBackup(raw)
 if err != nil { t.Fatal(err) }
 preview, err := BuildPreview(users, ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))})
 if err != nil { t.Fatal(err) }
 if preview.Importable != 0 || preview.Invalid != 1 {
  t.Fatalf("unknown legacy device count must require manual review: %+v", preview)
 }
}

func TestParseQWDTTBackupDoesNotTreatNullStateAsLegacyDefaults(t *testing.T) {
 raw := []byte(`{"passwords":{
  "null-limit":{"max_devices":null,"expires_at":0,"down_bytes":0,"up_bytes":0},
  "null-expiry":{"max_devices":1,"expires_at":null,"down_bytes":0,"up_bytes":0},
  "null-active":{"max_devices":1,"expires_at":0,"down_bytes":0,"up_bytes":0,"is_deactivated":null}
 }}`)
 users, err := ParseQWDTTBackup(raw)
 if err != nil { t.Fatal(err) }
 preview, err := BuildPreview(users, ImportPolicy{SourceNamespace:"qwdtt+https://qwdtt.example", FingerprintKey:[]byte(strings.Repeat("k",32))})
 if err != nil { t.Fatal(err) }
 if preview.Importable != 0 || preview.Invalid != 2 || len(preview.Users) != 3 {
  t.Fatalf("null source state must not be interpreted as valid legacy values: %+v", preview)
 }
 for _, user := range preview.Users {
  if user.Importable { t.Fatalf("null source state unexpectedly became importable: %+v", user) }
 }
}
