package regionagent

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func startProvisioningTestSocket(t *testing.T, respond func(LocalProvisioningRequest) LocalProvisioningResponse) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "provisioning.sock")
	listener, err := net.Listen("unix", path)
	if err != nil { t.Fatal(err) }
	if err := os.Chmod(path, 0600); err != nil { t.Fatal(err) }
	if err := os.Chmod(filepath.Dir(path), 0700); err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = listener.Close(); _ = os.Remove(path) })
	go func() {
		conn, err := listener.Accept()
		if err != nil { return }
		defer conn.Close()
		var request LocalProvisioningRequest
		if err := json.NewDecoder(conn).Decode(&request); err != nil { return }
		_ = json.NewEncoder(conn).Encode(respond(request))
	}()
	return path
}

func validLocalProvisioningRequest(action LocalProvisioningAction) LocalProvisioningRequest {
	speed := 0.1
	return LocalProvisioningRequest{
		Version: localProvisioningClientProtocolVersion,
		OperationID: "operation-123",
		AccountID: "account-123",
		DeviceID: "device-123",
		SpeedMbps: &speed,
		Action: action,
	}
}

func TestLocalProvisioningSocketClientRoundTrip(t *testing.T) {
	path := startProvisioningTestSocket(t, func(request LocalProvisioningRequest) LocalProvisioningResponse {
		if request.SpeedMbps == nil || *request.SpeedMbps != 0.1 { t.Errorf("unexpected speed: %+v", request) }
		return LocalProvisioningResponse{Version: 1, OperationID: request.OperationID, State: "prepared", SpeedMbps: request.SpeedMbps}
	})
	client := LocalProvisioningSocketClient{SocketPath: path, Timeout: 3*time.Second}
	got, err := client.Execute(context.Background(), validLocalProvisioningRequest(LocalProvisioningPrepare))
	if err != nil { t.Fatal(err) }
	if got.State != "prepared" || got.OperationID != "operation-123" { t.Fatalf("unexpected response: %+v", got) }
}

func TestLocalProvisioningSocketClientRejectsOperationMismatch(t *testing.T) {
	path := startProvisioningTestSocket(t, func(request LocalProvisioningRequest) LocalProvisioningResponse {
		return LocalProvisioningResponse{Version: 1, OperationID: "another-operation", State: "prepared", SpeedMbps: request.SpeedMbps}
	})
	_, err := (LocalProvisioningSocketClient{SocketPath:path}).Execute(context.Background(), validLocalProvisioningRequest(LocalProvisioningCommit))
	if err == nil || !strings.Contains(err.Error(), "operation ID mismatch") { t.Fatalf("expected operation mismatch, got %v", err) }
}

func TestLocalProvisioningSocketClientRequiresOperationIDOnSuccess(t *testing.T) {
	path := startProvisioningTestSocket(t, func(request LocalProvisioningRequest) LocalProvisioningResponse {
		return LocalProvisioningResponse{Version: 1, State: "prepared", SpeedMbps: request.SpeedMbps}
	})
	_, err := (LocalProvisioningSocketClient{SocketPath: path}).Execute(context.Background(), validLocalProvisioningRequest(LocalProvisioningPrepare))
	if err == nil || !strings.Contains(err.Error(), "operation ID mismatch") {
		t.Fatalf("expected missing operation ID rejection, got %v", err)
	}
}

func TestLocalProvisioningSocketClientRejectsUnexpectedCommitState(t *testing.T) {
	path := startProvisioningTestSocket(t, func(request LocalProvisioningRequest) LocalProvisioningResponse {
		return LocalProvisioningResponse{Version: 1, OperationID: request.OperationID, State: "prepared", SpeedMbps: request.SpeedMbps}
	})
	_, err := (LocalProvisioningSocketClient{SocketPath: path}).Execute(context.Background(), validLocalProvisioningRequest(LocalProvisioningCommit))
	if err == nil || !strings.Contains(err.Error(), "commit did not reach committed state") {
		t.Fatalf("expected commit state rejection, got %v", err)
	}
}

func TestLocalProvisioningSocketClientRejectsMismatchedSpeedResponse(t *testing.T) {
	path := startProvisioningTestSocket(t, func(request LocalProvisioningRequest) LocalProvisioningResponse {
		speed := 0.2
		return LocalProvisioningResponse{Version: 1, OperationID: request.OperationID, State: "prepared", SpeedMbps: &speed}
	})
	_, err := (LocalProvisioningSocketClient{SocketPath: path}).Execute(context.Background(), validLocalProvisioningRequest(LocalProvisioningPrepare))
	if err == nil || !strings.Contains(err.Error(), "speed mismatch") {
		t.Fatalf("expected response speed mismatch, got %v", err)
	}
}

func TestLocalProvisioningSocketClientRejectsNonCanonicalSocketPath(t *testing.T) {
	request := validLocalProvisioningRequest(LocalProvisioningPrepare)
	_, err := (LocalProvisioningSocketClient{SocketPath: filepath.Join(t.TempDir(), "sub") + "/../missing.sock"}).Execute(context.Background(), request)
	if err == nil || !strings.Contains(err.Error(), "canonical absolute") {
		t.Fatalf("expected canonical path validation, got %v", err)
	}
}

func TestLocalProvisioningSocketClientRejectsControlCharacterIdentifiers(t *testing.T) {
	request := validLocalProvisioningRequest(LocalProvisioningPrepare)
	request.AccountID = "account\nid"
	if err := validateLocalProvisioningClientRequest(request); err == nil {
		t.Fatal("account ID containing a control character was accepted")
	}
}

func TestLocalProvisioningSocketClientSurfacesDaemonError(t *testing.T) {
	path := startProvisioningTestSocket(t, func(request LocalProvisioningRequest) LocalProvisioningResponse {
		return LocalProvisioningResponse{Version: 1, OperationID: request.OperationID, State: "error", Code: "identity_mismatch", Message: "operation identity mismatch"}
	})
	_, err := (LocalProvisioningSocketClient{SocketPath:path}).Execute(context.Background(), validLocalProvisioningRequest(LocalProvisioningStatus))
	if err == nil || !strings.Contains(err.Error(), "identity_mismatch") { t.Fatalf("expected daemon error, got %v", err) }
}

func TestLocalProvisioningSocketClientValidatesBeforeDial(t *testing.T) {
	request := validLocalProvisioningRequest(LocalProvisioningPrepare)
	request.SpeedMbps = nil
	_, err := (LocalProvisioningSocketClient{SocketPath:filepath.Join(t.TempDir(),"missing.sock")}).Execute(context.Background(), request)
	if err == nil || !strings.Contains(err.Error(), "speed limit is required") { t.Fatalf("expected validation error, got %v", err) }
}

func TestLocalProvisioningSpeedAllowsUnlimitedAndMinimumButRejectsSmallerNonzeroValues(t *testing.T) {
	for _, speed := range []float64{0, 0.1, 1, 10000} {
		if err := validateLocalProvisioningSpeed(speed); err != nil {
			t.Errorf("validateLocalProvisioningSpeed(%v) unexpectedly failed: %v", speed, err)
		}
	}
	for _, speed := range []float64{0.001, 0.05, 0.099} {
		if err := validateLocalProvisioningSpeed(speed); err == nil {
			t.Errorf("validateLocalProvisioningSpeed(%v) unexpectedly accepted a nonzero value below 0.1 Mbps", speed)
		}
	}
}

func TestLocalProvisioningSocketClientRejectsUnsupportedSpeedPrecision(t *testing.T) {
	request := validLocalProvisioningRequest(LocalProvisioningPrepare)
	speed := 0.1001
	request.SpeedMbps = &speed
	if err := validateLocalProvisioningClientRequest(request); err == nil { t.Fatal("expected precision validation error") }
}

func TestLocalProvisioningSocketClientRejectsOversizedResponse(t *testing.T) {
	oversized := strings.Repeat("x", localProvisioningClientMaxResponseBytes+1) + "\n"
	if _, err := readLocalProvisioningClientResponse(strings.NewReader(oversized)); err == nil { t.Fatal("expected oversized response rejection") }
}

func TestLocalProvisioningSocketClientRejectsSymlinkAncestor(t *testing.T) {
	root := t.TempDir()
	realParent := filepath.Join(root, "real", "private")
	if err := os.MkdirAll(realParent, 0700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(realParent, "provisioning.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socketPath, 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(filepath.Join(root, "real"), alias); err != nil {
		t.Fatal(err)
	}
	clientPath := filepath.Join(alias, "private", "provisioning.sock")
	if err := verifyLocalProvisioningSocketPath(clientPath); err == nil {
		t.Fatal("socket path through symlink ancestor was accepted")
	}
}
