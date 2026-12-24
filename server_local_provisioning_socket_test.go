package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func provisioningSpeedRequest(action localProvisioningAction, speed float64) localProvisioningRequest {
	return localProvisioningRequest{
		Version: localProvisioningProtocolVersion,
		OperationID: "speed-op-1",
		AccountID: "account-123",
		DeviceID: "device-123",
		SpeedMbps: &speed,
		Action: action,
	}
}

func provisioningRequestDigest(t *testing.T, request localProvisioningRequest) string {
	t.Helper()
	data, err := json.Marshal(request)
	if err != nil { t.Fatal(err) }
	_, digest, err := decodeLocalProvisioningRequest(bytes.NewReader(data))
	if err != nil { t.Fatal(err) }
	return digest
}

func TestLocalProvisioningSocketRequestRequiresBoundedJSONLine(t *testing.T) {
	if _, _, err := readLocalProvisioningSocketRequest(strings.NewReader(validLocalProvisioningJSON() + "\n")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readLocalProvisioningSocketRequest(strings.NewReader(validLocalProvisioningJSON())); err == nil {
		t.Fatal("request without newline framing was accepted")
	}
	if _, _, err := readLocalProvisioningSocketRequest(strings.NewReader(strings.Repeat("x", localProvisioningRequestMaxBytes+1))); err == nil {
		t.Fatal("oversized socket request was accepted")
	}
}

func TestLocalProvisioningSpeedPolicyPrepareCommitIsIdempotent(t *testing.T) {
	entry, runtime, dir := limitsTestDB(t)
	entry.AccountID = "account-123"
	entry.DeviceID = "device-123"
	prepare := provisioningSpeedRequest(localProvisioningPrepare, 0.1)
	digest := provisioningRequestDigest(t, prepare)

	response, err := executeLocalProvisioningRequest(dir, prepare, digest)
	if err != nil { t.Fatal(err) }
	if response.State != string(ProvisioningOperationPrepared) || response.SpeedMbps == nil || *response.SpeedMbps != 0.1 {
		t.Fatalf("prepare response = %+v", response)
	}

	commit := prepare
	commit.Action = localProvisioningCommit
	commitDigest := provisioningRequestDigest(t, commit)
	if commitDigest != digest { t.Fatalf("prepare/commit digest differs: %s != %s", digest, commitDigest) }
	response, err = executeLocalProvisioningRequest(dir, commit, commitDigest)
	if err != nil { t.Fatal(err) }
	if response.State != string(ProvisioningOperationCommitted) || response.AppliedDevices != 1 {
		t.Fatalf("commit response = %+v", response)
	}
	if entry.Limits.DownloadKbps != 100 || entry.Limits.UploadKbps != 100 {
		t.Fatalf("persisted account limits = %+v, want 100 Kbps each direction", entry.Limits)
	}
	if runtime.download.rate != 12_500 || runtime.upload.rate != 12_500 {
		t.Fatalf("live token bucket rates = %v/%v, want 12500 bytes/sec", runtime.download.rate, runtime.upload.rate)
	}

	response, err = executeLocalProvisioningRequest(dir, commit, commitDigest)
	if err != nil { t.Fatal(err) }
	if response.State != string(ProvisioningOperationCommitted) {
		t.Fatalf("repeated commit response = %+v", response)
	}
	status := prepare
	status.Action = localProvisioningStatus
	status.SpeedMbps = nil
	response, err = executeLocalProvisioningRequest(dir, status, provisioningRequestDigest(t, status))
	if err != nil { t.Fatal(err) }
	if response.State != string(ProvisioningOperationCommitted) {
		t.Fatalf("status response = %+v", response)
	}
	abort := prepare
	abort.Action = localProvisioningAbort
	if _, err := executeLocalProvisioningRequest(dir, abort, provisioningRequestDigest(t, abort)); err == nil {
		t.Fatal("committed operation was aborted")
	}
}

func TestLocalProvisioningPrepareRejectsUnboundDeviceWithoutJournalEntry(t *testing.T) {
	entry, _, dir := limitsTestDB(t)
	entry.AccountID = "account-123"
	entry.DeviceID = "other-device"
	request := provisioningSpeedRequest(localProvisioningPrepare, 0.1)
	digest := provisioningRequestDigest(t, request)
	if _, err := executeLocalProvisioningRequest(dir, request, digest); !errors.Is(err, ErrLocalProvisioningAccountDeviceNotFound) {
		t.Fatalf("expected unbound device error, got %v", err)
	}
	dbMutex.Lock()
	_, found := provisioningOperationStatusLocked(request.OperationID)
	dbMutex.Unlock()
	if found { t.Fatal("unbound device created a durable operation") }
}

func TestLocalProvisioningCommitKeepsPreparedStateUntilDeviceIsBound(t *testing.T) {
	entry, _, dir := limitsTestDB(t)
	entry.AccountID = "account-123"
	entry.DeviceID = "device-123"
	prepare := provisioningSpeedRequest(localProvisioningPrepare, 0.1)
	digest := provisioningRequestDigest(t, prepare)
	if _, err := executeLocalProvisioningRequest(dir, prepare, digest); err != nil { t.Fatal(err) }
	entry.DeviceID = "other-device"
	commit := prepare
	commit.Action = localProvisioningCommit
	if _, err := executeLocalProvisioningRequest(dir, commit, provisioningRequestDigest(t, commit)); !errors.Is(err, ErrLocalProvisioningAccountDeviceNotFound) {
		t.Fatalf("expected missing device error, got %v", err)
	}
	dbMutex.Lock()
	operation, found := provisioningOperationStatusLocked(prepare.OperationID)
	dbMutex.Unlock()
	if !found || operation.State != ProvisioningOperationPrepared {
		t.Fatalf("missing device advanced journal state: %+v", operation)
	}
	entry.DeviceID = "device-123"
	if response, err := executeLocalProvisioningRequest(dir, commit, digest); err != nil || response.State != string(ProvisioningOperationCommitted) {
		t.Fatalf("retry after device binding: response=%+v err=%v", response, err)
	}
}

func TestLocalProvisioningCommitRecoveryReplaysCommittingPolicy(t *testing.T) {
	entry, runtime, _ := limitsTestDB(t)
	entry.AccountID = "account-123"
	entry.DeviceID = "device-123"
	request := provisioningSpeedRequest(localProvisioningPrepare, 0.1)
	digest := provisioningRequestDigest(t, request)

	dbMutex.Lock()
	if _, err := prepareProvisioningOperationLocked(ProvisioningOperationRequest{
		OperationID: request.OperationID,
		AccountID: request.AccountID,
		DeviceID: request.DeviceID,
		SpeedMbps: cloneFloat64(request.SpeedMbps),
		RequestDigest: digest,
	}, time.Now()); err != nil {
		dbMutex.Unlock()
		t.Fatal(err)
	}
	if _, err := transitionProvisioningOperationLocked(request.OperationID, ProvisioningOperationCommitting, time.Now()); err != nil {
		dbMutex.Unlock()
		t.Fatal(err)
	}
	dbMutex.Unlock()

	if err := recoverLocalProvisioningOperations(); err != nil { t.Fatal(err) }
	dbMutex.Lock()
	operation, ok := provisioningOperationStatusLocked(request.OperationID)
	dbMutex.Unlock()
	if !ok || operation.State != ProvisioningOperationCommitted {
		t.Fatalf("recovered operation = %+v, found=%v", operation, ok)
	}
	if entry.Limits.DownloadKbps != 100 || entry.Limits.UploadKbps != 100 {
		t.Fatalf("recovered account limits = %+v", entry.Limits)
	}
	if runtime.download.rate != 12_500 || runtime.upload.rate != 12_500 {
		t.Fatalf("recovered live rates = %v/%v", runtime.download.rate, runtime.upload.rate)
	}
}

func TestLocalProvisioningSocketIsPrivateAndPeerAuthorized(t *testing.T) {
	if runtime.GOOS != "linux" { t.Skip("Unix peer credentials are Linux-specific") }
	entry, _, dir := limitsTestDB(t)
	entry.AccountID = "account-123"
	entry.DeviceID = "device-123"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := startLocalProvisioningSocket(ctx, dir); err != nil { t.Fatal(err) }
	path := localProvisioningSocketPath(dir)
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0600 { t.Fatalf("socket permissions = %o, want 600", info.Mode().Perm()) }

	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	request := provisioningSpeedRequest(localProvisioningPrepare, 0.1)
	if err := json.NewEncoder(conn).Encode(request); err != nil { t.Fatal(err) }
	var response localProvisioningResponse
	if err := json.NewDecoder(conn).Decode(&response); err != nil { t.Fatal(err) }
	if response.State != string(ProvisioningOperationPrepared) {
		t.Fatalf("local socket response = %+v", response)
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); os.IsNotExist(err) { return }
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("provisioning socket was not removed on shutdown: %s", filepath.Base(path))
	}
}
