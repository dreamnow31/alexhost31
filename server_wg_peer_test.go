package main

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

type recordingWGDevice struct {
	configuration string
	err           error
}

func (d *recordingWGDevice) IpcSet(configuration string) error {
	d.configuration = configuration
	return d.err
}

func (d *recordingWGDevice) Close() {}

func validTestWGPublicKey() string {
	return base64.StdEncoding.EncodeToString(make([]byte, 32))
}

func TestUpsertPeerInWGCheckedAppliesPeerAndReturnsSuccess(t *testing.T) {
	backend := &recordingWGDevice{}
	dev := &ClientDevice{PubKey: validTestWGPublicKey(), IP: "10.66.66.42"}

	if err := upsertPeerInWGChecked(backend, dev); err != nil {
		t.Fatalf("upsertPeerInWGChecked() error = %v", err)
	}
	if !strings.Contains(backend.configuration, "allowed_ip=10.66.66.42/32") {
		t.Fatalf("WireGuard peer config does not contain expected address: %q", backend.configuration)
	}
	if !strings.Contains(backend.configuration, "public_key=") {
		t.Fatalf("WireGuard peer config does not contain public key: %q", backend.configuration)
	}
}

func TestUpsertPeerInWGCheckedReturnsBackendError(t *testing.T) {
	want := errors.New("backend rejected peer")
	backend := &recordingWGDevice{err: want}
	err := upsertPeerInWGChecked(backend, &ClientDevice{PubKey: validTestWGPublicKey(), IP: "10.66.66.42"})
	if !errors.Is(err, want) {
		t.Fatalf("upsertPeerInWGChecked() error = %v, want wrapped %v", err, want)
	}
}

func TestUpsertPeerInWGCheckedRejectsInvalidInputs(t *testing.T) {
	tests := []struct {
		name    string
		backend wgDevice
		device  *ClientDevice
	}{
		{name: "nil backend", device: &ClientDevice{PubKey: validTestWGPublicKey(), IP: "10.66.66.42"}},
		{name: "nil device", backend: &recordingWGDevice{}},
		{name: "missing public key", backend: &recordingWGDevice{}, device: &ClientDevice{IP: "10.66.66.42"}},
		{name: "invalid public key", backend: &recordingWGDevice{}, device: &ClientDevice{PubKey: "not-a-key", IP: "10.66.66.42"}},
		{name: "invalid address", backend: &recordingWGDevice{}, device: &ClientDevice{PubKey: validTestWGPublicKey(), IP: "not-an-ip"}},
		{name: "IPv6 address", backend: &recordingWGDevice{}, device: &ClientDevice{PubKey: validTestWGPublicKey(), IP: "2001:db8::1"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := upsertPeerInWGChecked(test.backend, test.device); err == nil {
				t.Fatal("upsertPeerInWGChecked() unexpectedly succeeded")
			}
		})
	}
}

func TestRemovePeerFromWGCheckedAppliesRemoval(t *testing.T) {
	backend := &recordingWGDevice{}
	dev := &ClientDevice{PubKey: validTestWGPublicKey()}
	if err := removePeerFromWGChecked(backend, dev); err != nil {
		t.Fatalf("removePeerFromWGChecked() error = %v", err)
	}
	if !strings.Contains(backend.configuration, "remove=true") {
		t.Fatalf("WireGuard peer config does not request removal: %q", backend.configuration)
	}
}

func TestRemovePeerFromWGCheckedReturnsBackendError(t *testing.T) {
	want := errors.New("backend rejected removal")
	backend := &recordingWGDevice{err: want}
	err := removePeerFromWGChecked(backend, &ClientDevice{PubKey: validTestWGPublicKey()})
	if !errors.Is(err, want) {
		t.Fatalf("removePeerFromWGChecked() error = %v, want wrapped %v", err, want)
	}
}

func TestRemovePeerFromWGCheckedRejectsInvalidInputs(t *testing.T) {
	if err := removePeerFromWGChecked(nil, &ClientDevice{PubKey: validTestWGPublicKey()}); err == nil {
		t.Fatal("nil backend was accepted")
	}
	if err := removePeerFromWGChecked(&recordingWGDevice{}, nil); err == nil {
		t.Fatal("nil device was accepted")
	}
	if err := removePeerFromWGChecked(&recordingWGDevice{}, &ClientDevice{}); err == nil {
		t.Fatal("missing public key was accepted")
	}
}
