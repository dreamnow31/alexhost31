package main

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func testWGPublicKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

func testWGDump(publicKey, allowedIPs string) string {
	interfaceRow := strings.Join([]string{"private-key-redacted", "server-public-key", "51820", "off"}, "\t")
	peerRow := strings.Join([]string{
		publicKey, "(none)", "(none)", allowedIPs, "0", "0", "0", "off",
	}, "\t")
	return interfaceRow + "\n" + peerRow + "\n"
}

func TestWireGuardDumpToIPCExposesOnlyPeerIdentityAndAllowedIPs(t *testing.T) {
	publicKey := testWGPublicKey(0x42)
	ipc, err := wireGuardDumpToIPC(testWGDump(publicKey, "10.66.66.42/32"))
	if err != nil {
		t.Fatalf("wireGuardDumpToIPC: %v", err)
	}
	publicHex, err := wireGuardBase64ToHex(publicKey)
	if err != nil {
		t.Fatalf("expected public key conversion failed: %v", err)
	}
	if !strings.Contains(ipc, "public_key="+publicHex) {
		t.Fatalf("converted IPC does not contain expected public key: %q", ipc)
	}
	if !strings.Contains(ipc, "allowed_ip=10.66.66.42/32") {
		t.Fatalf("converted IPC does not contain expected allowed IP: %q", ipc)
	}
	if strings.Contains(ipc, "private-key-redacted") || strings.Contains(ipc, "(none)") {
		t.Fatalf("converted IPC leaked non-peer dump columns: %q", ipc)
	}
}

func TestWireGuardDumpToIPCRejectsMalformedRowsAndKeys(t *testing.T) {
	interfaceRow := strings.Join([]string{"private", "public", "51820", "off"}, "\t")
	tests := []struct {
		name string
		dump string
	}{
		{name: "invalid interface row", dump: "only-one-field\n"},
		{name: "short peer row", dump: interfaceRow + "\nshort\trow\n"},
		{name: "invalid peer key", dump: interfaceRow + "\nnot-base64\t(none)\t(none)\t10.66.66.42/32\t0\t0\t0\toff\n"},
		{name: "empty allowed IP", dump: interfaceRow + "\n" + strings.Join([]string{testWGPublicKey(1), "(none)", "(none)", "10.66.66.42/32,", "0", "0", "0", "off"}, "\t")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := wireGuardDumpToIPC(test.dump); err == nil {
				t.Fatal("malformed WireGuard dump was accepted")
			}
		})
	}
}

func TestVerifyWireGuardPeerIPCRequiresExactPeerAndSingleAllowedIP(t *testing.T) {
	publicKey := testWGPublicKey(0x51)
	publicHex, _ := wireGuardBase64ToHex(publicKey)
	tests := []struct {
		name string
		ipc string
		wantErr bool
	}{
		{name: "exact peer", ipc: "public_key=" + publicHex + "\nallowed_ip=10.66.66.42/32\n"},
		{name: "missing peer", ipc: "", wantErr: true},
		{name: "wrong IP", ipc: "public_key=" + publicHex + "\nallowed_ip=10.66.66.43/32\n", wantErr: true},
		{name: "extra IP", ipc: "public_key=" + publicHex + "\nallowed_ip=10.66.66.42/32\nallowed_ip=10.66.66.43/32\n", wantErr: true},
		{name: "duplicate peer", ipc: "public_key=" + publicHex + "\nallowed_ip=10.66.66.42/32\npublic_key=" + publicHex + "\nallowed_ip=10.66.66.42/32\n", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := verifyWireGuardPeerIPC(test.ipc, publicKey, "10.66.66.42/32")
			if (err != nil) != test.wantErr {
				t.Fatalf("verifyWireGuardPeerIPC error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

type readBackWGDevice struct {
	state string
	err error
}

func (d *readBackWGDevice) IpcSet(string) error { return nil }
func (d *readBackWGDevice) IpcGet() (string, error) { return d.state, d.err }
func (d *readBackWGDevice) Close() {}

type writeOnlyWGDevice struct{}

func (writeOnlyWGDevice) IpcSet(string) error { return nil }
func (writeOnlyWGDevice) Close() {}

func TestInspectWireGuardPeerRequiresBackendReadBack(t *testing.T) {
	device := &ClientDevice{PubKey: testWGPublicKey(0x61), IP: "10.66.66.42"}
	if err := inspectWireGuardPeer(writeOnlyWGDevice{}, device); err == nil || !strings.Contains(err.Error(), "does not support peer inspection") {
		t.Fatalf("write-only backend inspection error = %v", err)
	}
}

func TestInspectWireGuardPeerChecksBackendState(t *testing.T) {
	device := &ClientDevice{PubKey: testWGPublicKey(0x62), IP: "10.66.66.42"}
	publicHex, _ := wireGuardBase64ToHex(device.PubKey)
	backend := &readBackWGDevice{state: "public_key=" + publicHex + "\nallowed_ip=10.66.66.42/32\n"}
	if err := inspectWireGuardPeer(backend, device); err != nil {
		t.Fatalf("exact backend state rejected: %v", err)
	}
	backend.state = "public_key=" + publicHex + "\nallowed_ip=10.66.66.43/32\n"
	if err := inspectWireGuardPeer(backend, device); err == nil {
		t.Fatal("backend with mismatched allowed IP was accepted")
	}
}
