//go:build linux

package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthorizedAdminSocketPeerRequiresUnixSocket(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	if authorizedAdminSocketPeer(left) {
		t.Fatal("non-Unix connection was authorized")
	}
}

func TestAuthorizedAdminSocketPeerChecksEffectiveUID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetUnlinkOnClose(true)

	client, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	if !authorizedAdminSocketPeer(server) {
		t.Fatalf("same-UID Unix socket peer (effective UID %d) was rejected", os.Geteuid())
	}
}
