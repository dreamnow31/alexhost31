package main

import (
	"strings"
	"testing"
)

func validLocalProvisioningJSON() string {
	return `{"version":1,"operation_id":"op-1","account_id":"acct-1","device_id":"dev-1","action":"prepare"}`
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
	if first != second || digest1 == "" || digest1 != digest2 {
		t.Fatalf("request/digest mismatch: first=%+v second=%+v digest1=%q digest2=%q", first, second, digest1, digest2)
	}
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
