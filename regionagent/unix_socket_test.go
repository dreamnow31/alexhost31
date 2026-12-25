package regionagent

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUnixSocketExecutorUsesBoundLocalProtocol(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provisioning.sock")
	listener, err := net.Listen("unix", path)
	if err != nil { t.Fatal(err) }
	defer listener.Close()
	received := make(chan localRequest, 1)
	serverErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil { serverErr <- err; return }
		defer conn.Close()
		var request localRequest
		if err := json.NewDecoder(conn).Decode(&request); err != nil {
			serverErr <- err
			return
		}
		received <- request
		_, err = conn.Write([]byte(`{"version":1,"ok":true,"operation_id":"op-1","state":"prepared","reserved_ip":"10.66.66.2"}` + "\n"))
		serverErr <- err
	}()
	executor, err := NewUnixSocketExecutor(path, time.Second)
	if err != nil { t.Fatal(err) }
	response, err := executor.Execute(context.Background(), localRequest{
		Version: ProtocolVersion,
		OperationID: "op-1",
		AccountID: "account-1",
		DeviceID: "device-1",
		Action: ActionPrepare,
	})
	if err != nil { t.Fatalf("execute local socket request: %v", err) }
	if !response.OK || response.ReservedIP != "10.66.66.2" {
		t.Fatalf("unexpected local response: %+v", response)
	}
	request := <-received
	if request.OperationID != "op-1" || request.Action != ActionPrepare ||
		request.AccountID != "account-1" || request.DeviceID != "device-1" {
		t.Fatalf("unexpected local request: %+v", request)
	}
	if err := <-serverErr; err != nil { t.Fatal(err) }
}

func TestUnixSocketExecutorRejectsUnsafeSocketPath(t *testing.T) {
	if _, err := NewUnixSocketExecutor("relative.sock", time.Second); err == nil {
		t.Fatal("relative socket path was accepted")
	}
	if _, err := NewUnixSocketExecutor(t.TempDir() + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "socket.sock", time.Second); err == nil {
		t.Fatal("non-canonical socket path was accepted")
	}
	if _, err := NewUnixSocketExecutor(filepath.Join(t.TempDir(), "socket.sock"), time.Minute); err == nil {
		t.Fatal("excessive socket timeout was accepted")
	}
	if _, err := os.Stat("relative.sock"); !os.IsNotExist(err) {
		t.Fatalf("test unexpectedly created a relative socket: %v", err)
	}
}
