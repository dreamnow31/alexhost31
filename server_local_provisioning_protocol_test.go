package main

import (
	"reflect"
	"strings"
	"testing"
)

func validLocalProvisioningJSON() string {
	return `{"version":1,"operation_id":"op-1","account_id":"acct-1","device_id":"dev-1","speed_mbps":0.1,"action":"prepare"}`
}

func TestDecodeLocalProvisioningRequestDerivesStableDigest(t *testing.T) {
	first, digest1, err := decodeLocalProvisioningRequest(strings.NewReader(validLocalProvisioningJSON()))
	if err != nil {
		t.Fatal(err)
	}
	second, digest2, err := decodeLocalProvisioningRequest(strings.NewReader(validLocalProvisioningJSON()))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || digest1 == "" || digest1 != digest2 {
		t.Fatalf("request/digest mismatch: first=%+v second=%+v digest1=%q digest2=%q", first, second, digest1, digest2)
	}
}

func TestLocalProvisioningDigestIsStableAcrossPrepareAndCommit(t *testing.T) {
	prepare := validLocalProvisioningJSON()
	commit := strings.Replace(prepare, "\"prepare\"", "\"commit\"", 1)
	_, prepareDigest, err := decodeLocalProvisioningRequest(strings.NewReader(prepare))
	if err != nil { t.Fatal(err) }
	_, commitDigest, err := decodeLocalProvisioningRequest(strings.NewReader(commit))
	if err != nil { t.Fatal(err) }
	if prepareDigest != commitDigest { t.Fatalf("prepare and commit digest differ: %s != %s", prepareDigest, commitDigest) }

	changedSpeed := strings.Replace(prepare, "\"speed_mbps\":0.1", "\"speed_mbps\":0.2", 1)
	_, changedDigest, err := decodeLocalProvisioningRequest(strings.NewReader(changedSpeed))
	if err != nil { t.Fatal(err) }
	if changedDigest == prepareDigest { t.Fatal("changing the speed policy did not change the digest") }
}

func TestDecodeLocalProvisioningRequestRejectsUnsafeInput(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "unknown field", body: strings.TrimSuffix(validLocalProvisioningJSON(), "}") + `, "main_password":"secret"}`},
		{name: "unknown action", body: strings.Replace(validLocalProvisioningJSON(), "prepare", "exec", 1)},
		{name: "unknown version", body: strings.Replace(validLocalProvisioningJSON(), `"version":1`, `"version":2`, 1)},
		{name: "trailing JSON", body: validLocalProvisioningJSON() + ` {}`},
		{name: "invalid JSON", body: `{"version":`},
		{name: "whitespace operation ID", body: strings.Replace(validLocalProvisioningJSON(), `"op-1"`, `" op-1"`, 1)},
		{name: "missing speed", body: strings.Replace(validLocalProvisioningJSON(), `,"speed_mbps":0.1`, "", 1)},
		{name: "account ID control character", body: strings.Replace(validLocalProvisioningJSON(), `"acct-1"`, `"acct` + `\u0001` + `"`, 1)},
		{name: "operation ID control character", body: strings.Replace(validLocalProvisioningJSON(), `"op-1"`, `"op` + `\u0001` + `"`, 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := decodeLocalProvisioningRequest(strings.NewReader(test.body)); err == nil {
				t.Fatal("unsafe request was accepted")
			}
		})
	}
}

func TestDecodeLocalProvisioningRequestRejectsOversizedBody(t *testing.T) {
	body := strings.Repeat(" ", localProvisioningRequestMaxBytes+1)
	if _, _, err := decodeLocalProvisioningRequest(strings.NewReader(body)); err == nil {
		t.Fatal("oversized request was accepted")
	}
}
