package main

import (
	"context"
	"encoding/base64"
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

func startLocalProvisioningSocketForTest(t *testing.T, dir string) (context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	if err := startLocalProvisioningSocket(ctx, dir); err != nil {
		cancel()
		t.Fatalf("start provisioning socket: %v", err)
	}
	return cancel
}

func localProvisioningTestRequest(action localProvisioningAction) localProvisioningRequest {
	return localProvisioningRequest{
		Version: localProvisioningProtocolVersion,
		OperationID: "operation-local-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: action,
	}
}

func TestLocalProvisioningSocketPrepareReservesAddressAndIsIdempotent(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()
	cancel := startLocalProvisioningSocketForTest(t, dir)
	defer cancel()

	request := localProvisioningTestRequest(localProvisioningPrepare)
	first, err := callLocalProvisioningSocket(dir, request)
	if err != nil {
		t.Fatalf("prepare local provisioning operation: %v", err)
	}
	if !first.OK || first.State != string(ProvisioningOperationPrepared) ||
		first.ReservedIP != "10.66.66.2" || first.PublicKey == "" {
		t.Fatalf("unexpected prepared response: %+v", first)
	}
	publicKey, err := base64.StdEncoding.DecodeString(first.PublicKey)
	if err != nil || len(publicKey) != 32 {
		t.Fatalf("prepared public key is invalid: %v", err)
	}
	if len(db.Passwords) != 0 {
		t.Fatal("prepare unexpectedly created an active password/access record")
	}
	device := db.Devices[request.DeviceID]
	if device == nil || device.IP != first.ReservedIP || device.PubKey != first.PublicKey || device.PrivKey == "" {
		t.Fatalf("prepared device reservation was not persisted: %+v", device)
	}

	retry, err := callLocalProvisioningSocket(dir, request)
	if err != nil {
		t.Fatalf("retry prepare: %v", err)
	}
	if !retry.OK || retry.ReservedIP != first.ReservedIP || retry.PublicKey != first.PublicKey {
		t.Fatalf("idempotent prepare changed reservation: first=%+v retry=%+v", first, retry)
	}

	statusRequest := request
	statusRequest.Action = localProvisioningStatus
	status, err := callLocalProvisioningSocket(dir, statusRequest)
	if err != nil {
		t.Fatalf("read prepared operation status: %v", err)
	}
	if !status.OK || status.State != string(ProvisioningOperationPrepared) ||
		status.ReservedIP != first.ReservedIP || status.PublicKey != first.PublicKey {
		t.Fatalf("status did not return the existing reservation: %+v", status)
	}

	conflict := request
	conflict.AccountID = "another-account"
	conflictResponse, err := callLocalProvisioningSocket(dir, conflict)
	if err != nil {
		t.Fatalf("send conflicting operation ID: %v", err)
	}
	if conflictResponse.OK || conflictResponse.Code != "operation_id_conflict" {
		t.Fatalf("operation ID reuse with a different binding was accepted: %+v", conflictResponse)
	}
}

func TestLocalProvisioningSocketAbortReleasesOnlyPendingReservation(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()
	cancel := startLocalProvisioningSocketForTest(t, dir)
	defer cancel()

	request := localProvisioningTestRequest(localProvisioningPrepare)
	prepared, err := callLocalProvisioningSocket(dir, request)
	if err != nil || !prepared.OK {
		t.Fatalf("prepare before abort: response=%+v err=%v", prepared, err)
	}
	abortRequest := request
	abortRequest.Action = localProvisioningAbort
	aborted, err := callLocalProvisioningSocket(dir, abortRequest)
	if err != nil {
		t.Fatalf("abort prepared operation: %v", err)
	}
	if !aborted.OK || aborted.State != string(ProvisioningOperationAborted) {
		t.Fatalf("unexpected abort response: %+v", aborted)
	}
	if _, exists := db.Devices[request.DeviceID]; exists {
		t.Fatal("abort did not release the pending device/IP reservation")
	}
	if got := getNextIP(); got != prepared.ReservedIP {
		t.Fatalf("released IP was not returned to the allocator: got=%q want=%q", got, prepared.ReservedIP)
	}
	retry, err := callLocalProvisioningSocket(dir, abortRequest)
	if err != nil || !retry.OK || retry.State != string(ProvisioningOperationAborted) {
		t.Fatalf("idempotent abort failed: response=%+v err=%v", retry, err)
	}

	commitRequest := request
	commitRequest.Action = localProvisioningCommit
	commit, err := callLocalProvisioningSocket(dir, commitRequest)
	if err != nil {
		t.Fatalf("call gated commit: %v", err)
	}
	if commit.OK || commit.Code != "provisioning_action_not_enabled" {
		t.Fatalf("commit was enabled before profile-grant/peer verification exists: %+v", commit)
	}
}

func TestLocalProvisioningSocketPrepareRejectsExistingAccessBinding(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()
	cancel := startLocalProvisioningSocketForTest(t, dir)
	defer cancel()

	db.Passwords["existing-client-password"] = &PasswordEntry{DeviceID: "device-001"}
	response, err := callLocalProvisioningSocket(dir, localProvisioningTestRequest(localProvisioningPrepare))
	if err != nil {
		t.Fatalf("prepare device already referenced by access: %v", err)
	}
	if response.OK || response.Code != "device_already_exists" {
		t.Fatalf("prepare accepted a device already bound to an access record: %+v", response)
	}
	if _, exists := db.Devices["device-001"]; exists {
		t.Fatal("prepare created a device record for an existing access binding")
	}
}

func TestLocalProvisioningSocketAbortDoesNotRemoveBoundDevice(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()
	cancel := startLocalProvisioningSocketForTest(t, dir)
	defer cancel()

	request := localProvisioningTestRequest(localProvisioningPrepare)
	prepared, err := callLocalProvisioningSocket(dir, request)
	if err != nil || !prepared.OK {
		t.Fatalf("prepare before bound-device test: response=%+v err=%v", prepared, err)
	}
	db.Passwords["existing-client-password"] = &PasswordEntry{DeviceID: request.DeviceID}
	abortRequest := request
	abortRequest.Action = localProvisioningAbort
	response, err := callLocalProvisioningSocket(dir, abortRequest)
	if err != nil {
		t.Fatalf("abort bound device: %v", err)
	}
	if response.OK || response.Code != "device_in_use" {
		t.Fatalf("abort removed or accepted a device referenced by an access record: %+v", response)
	}
	if db.Devices[request.DeviceID] == nil {
		t.Fatal("bound device was removed by abort")
	}
}

func TestLocalProvisioningSocketPreparePersistenceFailureRollsBackReservation(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()
	cancel := startLocalProvisioningSocketForTest(t, dir)
	defer cancel()

	blockedParent := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blockedParent, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	dbFile = filepath.Join(blockedParent, "passwords.json")
	response, err := callLocalProvisioningSocket(dir, localProvisioningTestRequest(localProvisioningPrepare))
	if err != nil {
		t.Fatalf("call prepare with failing storage: %v", err)
	}
	if response.OK || response.Code != "storage_unavailable" {
		t.Fatalf("storage failure was not surfaced: %+v", response)
	}
	if _, exists := db.Devices["device-001"]; exists {
		t.Fatal("failed persistence left an in-memory device reservation")
	}
	if _, exists := db.ProvisioningOperations["operation-local-001"]; exists {
		t.Fatal("failed persistence left an in-memory operation")
	}
}

func TestLocalProvisioningSocketRejectsMalformedEnvelope(t *testing.T) {
	dir, cleanup := setupLocalProvisioningSocketTest(t)
	defer cleanup()
	cancel := startLocalProvisioningSocketForTest(t, dir)
	defer cancel()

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
	_, err := callLocalProvisioningSocket(".", localProvisioningTestRequest(localProvisioningStatus))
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
