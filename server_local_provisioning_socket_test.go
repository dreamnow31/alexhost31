package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setupLocalProvisioningSocketTest(t *testing.T) (string, func()) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("local provisioning peer credentials require Linux")
	}
	oldDB, oldDBFile := db, dbFile
	dir := t.TempDir()
	db = &Database{
		MainPassword: "test-owner-password",
		Passwords: make(map[string]*PasswordEntry),
		Devices: make(map[string]*ClientDevice),
	}
	dbFile = filepath.Join(dir, "passwords.json")
	if err := persistDatabaseFile(dbFile, db); err != nil {
		t.Fatalf("persist test database: %v", err)
	}
	return dir, func() {
		db, dbFile = oldDB, oldDBFile
	}
}

func TestLocalProvisioningSocketStatusIsPeerBoundAndReadOnly(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()

	request := validProvisioningRequest()
	dbMutex.Lock()
	operation, err := prepareProvisioningOperationLocked(request, time.Unix(1_800_000_000, 0))
	dbMutex.Unlock()
	if err != nil {
		t.Fatalf("prepare test journal operation: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := startLocalProvisioningSocket(ctx, dir); err != nil {
		t.Fatalf("start provisioning socket: %v", err)
	}
	path := localProvisioningSocketPath(dir)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat provisioning socket: %v", err)
	}
	if info.Mode().Perm() != 0600 || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("unsafe provisioning socket mode/type: %v", info.Mode())
	}

	response, err := callLocalProvisioningSocket(dir, localProvisioningRequest{
		Version: localProvisioningProtocolVersion,
		OperationID: operation.OperationID,
		AccountID: request.AccountID,
		DeviceID: request.DeviceID,
		Action: localProvisioningStatus,
	})
	if err != nil {
		t.Fatalf("query provisioning status: %v", err)
	}
	if !response.OK || response.State != string(ProvisioningOperationPrepared) ||
		response.OperationID != request.OperationID {
		t.Fatalf("unexpected status response: %+v", response)
	}

	mismatch, err := callLocalProvisioningSocket(dir, localProvisioningRequest{
		Version: localProvisioningProtocolVersion,
		OperationID: operation.OperationID,
		AccountID: request.AccountID,
		DeviceID: "different-device",
		Action: localProvisioningStatus,
	})
	if err != nil {
		t.Fatalf("query mismatched provisioning status: %v", err)
	}
	if mismatch.OK || mismatch.Code != "operation_binding_conflict" {
		t.Fatalf("mismatched device binding was not rejected: %+v", mismatch)
	}
}

func TestLocalProvisioningSocketDoesNotPretendToAllocatePeers(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := startLocalProvisioningSocket(ctx, dir); err != nil {
		t.Fatalf("start provisioning socket: %v", err)
	}

	response, err := callLocalProvisioningSocket(dir, localProvisioningRequest{
		Version: localProvisioningProtocolVersion,
		OperationID: "operation-not-yet-implemented",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: localProvisioningPrepare,
	})
	if err != nil {
		t.Fatalf("call gated prepare action: %v", err)
	}
	if response.OK || response.Code != "provisioning_action_not_enabled" {
		t.Fatalf("prepare action was not safely gated: %+v", response)
	}
	if len(db.ProvisioningOperations) != 0 {
		t.Fatalf("gated prepare unexpectedly mutated the journal: %+v", db.ProvisioningOperations)
	}
}

func TestLocalProvisioningSocketRejectsMalformedEnvelope(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := startLocalProvisioningSocket(ctx, dir); err != nil {
		t.Fatalf("start provisioning socket: %v", err)
	}
	conn, err := net.DialTimeout("unix", localProvisioningSocketPath(dir), time.Second)
	if err != nil {
		t.Fatalf("connect to provisioning socket: %v", err)
	}
	unixConn := conn.(*net.UnixConn)
	_, _ = unixConn.Write([]byte(strings.TrimSuffix(validLocalProvisioningJSON(), "}") + `, "main_password":"not-allowed"}`))
	if err := unixConn.CloseWrite(); err != nil {
		t.Fatalf("close request write side: %v", err)
	}
	var response localProvisioningResponse
	if err := json.NewDecoder(unixConn).Decode(&response); err != nil {
		t.Fatalf("decode malformed-request response: %v", err)
	}
	_ = unixConn.Close()
	if response.OK || response.Code != "invalid_request" {
		t.Fatalf("unsafe envelope was not rejected: %+v", response)
	}
}

func TestLocalProvisioningSocketRejectsNonUnixPeer(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleLocalProvisioningSocketConn(server)
	}()
	var response localProvisioningResponse
	if err := json.NewDecoder(client).Decode(&response); err != nil {
		t.Fatalf("decode unauthorized peer response: %v", err)
	}
	if response.OK || response.Code != "unauthorized_peer" {
		t.Fatalf("non-Unix peer was not rejected: %+v", response)
	}
	<-done
}


func TestLocalProvisioningSocketRejectsRelativeConfigDirectory(t *testing.T) {
	if err := startLocalProvisioningSocket(context.Background(), "."); err == nil {
		t.Fatal("relative config directory was accepted")
	}
	_, err := callLocalProvisioningSocket(".", localProvisioningRequest{
		Version: localProvisioningProtocolVersion,
		OperationID: "operation-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: localProvisioningStatus,
	})
	if err == nil {
		t.Fatal("relative config directory was accepted by socket client")
	}
}


func TestLocalProvisioningSocketClosesAndRemovesPathOnShutdown(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	if err := startLocalProvisioningSocket(ctx, dir); err != nil {
		cancel()
		t.Fatalf("start provisioning socket: %v", err)
	}
	path := localProvisioningSocketPath(dir)
	if _, err := os.Stat(path); err != nil {
		cancel()
		t.Fatalf("socket was not created: %v", err)
	}
	cancel()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("provisioning socket path remained after daemon context shutdown")
}
