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


func TestPrepareAdminSocketPathRemovesOnlyOwnedSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := prepareAdminSocketPath(path); err != nil {
		t.Fatalf("prepareAdminSocketPath() error = %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("stale socket still exists or could not be inspected: %v", err)
	}
}

func TestPrepareAdminSocketPathRejectsRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareAdminSocketPath(path); err == nil {
		t.Fatal("regular file was accepted as a stale socket")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatalf("regular file was changed: data=%q err=%v", data, err)
	}
}

func TestPrepareAdminSocketPathRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	path := filepath.Join(dir, "admin.sock")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := prepareAdminSocketPath(path); err == nil {
		t.Fatal("symlink was accepted as a stale socket")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("symlink target was changed: data=%q err=%v", data, err)
	}
}


func TestPrepareAdminSocketPathDoesNotReplaceActiveSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := prepareAdminSocketPath(path); err == nil {
		t.Fatal("active admin socket was replaced")
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("active socket path was removed or changed: info=%v err=%v", info, err)
	}
}

func TestPrepareAdminSocketPathRejectsSymlinkParent(t *testing.T) {
	dir := t.TempDir()
	realParent := filepath.Join(dir, "real")
	if err := os.Mkdir(realParent, 0700); err != nil {
		t.Fatal(err)
	}
	linkedParent := filepath.Join(dir, "linked")
	if err := os.Symlink(realParent, linkedParent); err != nil {
		t.Fatal(err)
	}
	if err := prepareAdminSocketPath(filepath.Join(linkedParent, "admin.sock")); err == nil {
		t.Fatal("symlink parent was accepted")
	}
}
