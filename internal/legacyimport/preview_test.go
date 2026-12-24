package legacyimport

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const fixture = "{\"main_password\":\"TOP_SECRET_MAIN\",\"bot_token\":\"TOP_SECRET_BOT\",\"passwords\":{\"OLD_CLIENT_PASSWORD\":{\"device_id\":\"DEVICE_SECRET\",\"expires_at\":1798761600,\"down_bytes\":1200,\"up_bytes\":300,\"label\":\"legacy phone\",\"limits\":{\"quota_mode\":\"total\",\"quota_bytes\":10000,\"used_bytes\":1500,\"download_kbps\":256,\"upload_kbps\":128},\"traffic\":[{\"date\":\"2026-12-01\",\"down_bytes\":1000,\"up_bytes\":200}],\"vk_hash\":\"VK_SECRET\"}},\"devices\":{\"DEVICE_SECRET\":{\"device_id\":\"DEVICE_SECRET\",\"priv_key\":\"PRIVATE_KEY_SECRET\",\"pub_key\":\"PUBLIC_KEY_SECRET\",\"ip\":\"10.66.66.2\",\"name\":\"Pixel\",\"model\":\"Pixel 9\"}}}"

func TestBuildPreviewAllowListsFieldsAndRedactsSecrets(t *testing.T) {
	preview, err := BuildPreview([]byte(fixture), Options{
		SourceID:"old-vps-1", IdentityKey:[]byte(strings.Repeat("k",32)),
		AsOf:time.Date(2026,12,24,0,0,0,0,time.UTC),
	})
	if err!=nil { t.Fatal(err) }
	if preview.Summary.TotalClients!=1 || preview.Summary.ActiveClients!=1 { t.Fatalf("unexpected summary: %+v",preview.Summary) }
	if preview.Summary.BoundDevices!=1 || preview.Summary.DeviceRecords!=1 { t.Fatalf("unexpected device summary: %+v",preview.Summary) }
	client:=preview.Clients[0]
	if client.LegacyClientID=="OLD_CLIENT_PASSWORD" || len(client.LegacyClientID)!=64 { t.Fatalf("legacy identity was not pseudonymized: %q",client.LegacyClientID) }
	if client.DeviceRef=="DEVICE_SECRET" || !client.DeviceFound || client.DeviceName!="Pixel" || client.DeviceModel!="Pixel 9" {
		t.Fatalf("unexpected device metadata: %+v",client)
	}
	if client.DownBytes!=1200 || client.UpBytes!=300 || client.Limits.QuotaBytes!=10000 { t.Fatalf("unexpected counters or limits: %+v",client) }
	encoded,err:=json.Marshal(preview); if err!=nil { t.Fatal(err) }
	for _,secret:=range []string{"TOP_SECRET_MAIN","TOP_SECRET_BOT","OLD_CLIENT_PASSWORD","DEVICE_SECRET","PRIVATE_KEY_SECRET","PUBLIC_KEY_SECRET","10.66.66.2","VK_SECRET"} {
		if strings.Contains(string(encoded),secret) { t.Fatalf("preview leaked %s",secret) }
	}
}

func TestBuildPreviewExpiryAndDeactivationSemantics(t *testing.T) {
	input:=[]byte("{\"main_password\":\"x\",\"passwords\":{\"never\":{\"expires_at\":0},\"expired\":{\"expires_at\":1798761600},\"disabled\":{\"expires_at\":1798761600,\"is_deactivated\":true}},\"devices\":{}}")
	preview,err:=BuildPreview(input,Options{SourceID:"legacy-vps",IdentityKey:[]byte(strings.Repeat("x",32)),AsOf:time.Unix(1798761600,0).UTC()})
	if err!=nil { t.Fatal(err) }
	if preview.Summary.ExpiredClients!=1 || preview.Summary.DisabledClients!=1 || preview.Summary.ActiveClients!=1 {
		t.Fatalf("unexpected expiry summary: %+v",preview.Summary)
	}
	for _,client:=range preview.Clients {
		if client.NeverExpires && client.ExpiresAt!=nil { t.Fatal("zero expiry must remain a no-expiry legacy entitlement") }
	}
}

func TestBuildPreviewIdentityIsStableAndKeyed(t *testing.T) {
	input:=[]byte("{\"main_password\":\"x\",\"passwords\":{\"same-client-key\":{}},\"devices\":{}}")
	first,err:=BuildPreview(input,Options{SourceID:"region-a",IdentityKey:[]byte(strings.Repeat("a",32))}); if err!=nil { t.Fatal(err) }
	replay,err:=BuildPreview(input,Options{SourceID:"region-a",IdentityKey:[]byte(strings.Repeat("a",32))}); if err!=nil { t.Fatal(err) }
	rotated,err:=BuildPreview(input,Options{SourceID:"region-a",IdentityKey:[]byte(strings.Repeat("b",32))}); if err!=nil { t.Fatal(err) }
	if first.Clients[0].LegacyClientID!=replay.Clients[0].LegacyClientID { t.Fatal("same source and identity key must produce a stable id") }
	if first.Clients[0].LegacyClientID==rotated.Clients[0].LegacyClientID { t.Fatal("rotating the identity key must change pseudonymous ids") }
}

func TestBuildPreviewRejectsInvalidOrIncompleteDatabase(t *testing.T) {
	valid:=[]byte("{\"main_password\":\"x\",\"passwords\":{},\"devices\":{}}")
	cases:=[]struct{name string; data []byte}{
		{"missing main password",[]byte("{\"passwords\":{},\"devices\":{}}")},
		{"null passwords",[]byte("{\"main_password\":\"x\",\"passwords\":null,\"devices\":{}}")},
		{"null devices",[]byte("{\"main_password\":\"x\",\"passwords\":{},\"devices\":null}")},
		{"null client record",[]byte("{\"main_password\":\"x\",\"passwords\":{\"secret\":null},\"devices\":{}}")},
		{"null device record",[]byte("{\"main_password\":\"x\",\"passwords\":{},\"devices\":{\"device\":null}}")},
		{"trailing document",append(append([]byte(nil),valid...),[]byte("{}")...)},
		{"invalid expiry",[]byte("{\"main_password\":\"x\",\"passwords\":{\"secret\":{\"expires_at\":-1}},\"devices\":{}}")},
		{"invalid limits",[]byte("{\"main_password\":\"x\",\"passwords\":{\"secret\":{\"limits\":{\"used_bytes\":5,\"download_used_bytes\":6}}},\"devices\":{}}")},
	}
	for _,tc:=range cases {
		t.Run(tc.name,func(t *testing.T) {
			opts:=Options{SourceID:"legacy-vps",IdentityKey:[]byte(strings.Repeat("k",32))}
			if _,err:=BuildPreview(tc.data,opts);err==nil { t.Fatal("expected validation error") }
		})
	}
}

func TestBuildPreviewRequiresStrongIdentityKeyAndValidSourceID(t *testing.T) {
	input:=[]byte("{\"main_password\":\"x\",\"passwords\":{},\"devices\":{}}")
	if _,err:=BuildPreview(input,Options{SourceID:"legacy",IdentityKey:[]byte("short")});err==nil { t.Fatal("expected short identity key to be rejected") }
	if _,err:=BuildPreview(input,Options{SourceID:"../legacy",IdentityKey:[]byte(strings.Repeat("k",32))});err==nil { t.Fatal("expected invalid source id to be rejected") }
}

func TestBuildPreviewSanitizesLabels(t *testing.T) {
	input:=[]byte("{\"main_password\":\"x\",\"passwords\":{\"client\":{\"label\":\"  phone\\n\\u0001 name  \"}},\"devices\":{}}")
	preview,err:=BuildPreview(input,Options{SourceID:"legacy",IdentityKey:[]byte(strings.Repeat("k",32))})
	if err!=nil { t.Fatal(err) }
	if preview.Clients[0].Label!="phone name" { t.Fatalf("unexpected safe label: %q",preview.Clients[0].Label) }
}
