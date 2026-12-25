package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	localProvisioningSocketDeadline = 5 * time.Second
	localProvisioningMaxConnections = 16
	localProvisioningResponseMaxBytes = 4 << 10
)

func localProvisioningSocketPath(configDir string) string {
	if filepath.Clean(configDir) == "/etc/wdtt" {
		return "/run/wdtt/provisioning.sock"
	}
	return filepath.Join(configDir, "provisioning.sock")
}

// startLocalProvisioningSocket exposes the versioned provisioning envelope.
// Status, pending address/key reservation and safe abort are supported. Commit
// remains disabled until profile grants, checked WireGuard activation and
// restart compensation are implemented.
func startLocalProvisioningSocket(ctx context.Context, configDir string) error {
	if ctx == nil || strings.TrimSpace(configDir) == "" || !filepath.IsAbs(configDir) || filepath.Clean(configDir) != configDir {
		return errors.New("local provisioning socket requires context and config directory")
	}
	path := localProvisioningSocketPath(configDir)
	if err := prepareAdminSocketPath(path); err != nil {
		return fmt.Errorf("prepare provisioning socket path: %w", err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("listen on provisioning socket: %w", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return fmt.Errorf("protect provisioning socket: %w", err)
	}

	var closeOnce sync.Once
	closeListener := func() {
		closeOnce.Do(func() {
			_ = listener.Close()
			_ = os.Remove(path)
		})
	}
	context.AfterFunc(ctx, closeListener)

	slots := make(chan struct{}, localProvisioningMaxConnections)
	go func() {
		defer closeListener()
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				if ctx.Err() == nil {
					logLocalProvisioningSocketError("accept_failed")
				}
				return
			}
			select {
			case slots <- struct{}{}:
				go func(connection net.Conn) {
					defer func() {
						<-slots
					}()
					handleLocalProvisioningSocketConn(connection)
				}(conn)
			default:
				_ = conn.SetDeadline(time.Now().Add(localProvisioningSocketDeadline))
				writeLocalProvisioningResponse(conn, localProvisioningResponse{
					Version: localProvisioningProtocolVersion,
					OK: false,
					Code: "busy",
				})
				_ = conn.Close()
			}
		}
	}()
	return nil
}

// callLocalProvisioningSocket is the narrow local client used by a future
// region-agent adapter. It never accepts a remote URL or a caller-supplied path.
func callLocalProvisioningSocket(configDir string, request localProvisioningRequest) (localProvisioningResponse, error) {
	if err := validateLocalProvisioningRequest(request); err != nil {
		return localProvisioningResponse{}, err
	}
	if strings.TrimSpace(configDir) == "" || !filepath.IsAbs(configDir) || filepath.Clean(configDir) != configDir {
		return localProvisioningResponse{}, errors.New("invalid local provisioning config directory")
	}
	path := localProvisioningSocketPath(configDir)
	conn, err := net.DialTimeout("unix", path, localProvisioningSocketDeadline)
	if err != nil {
		return localProvisioningResponse{}, fmt.Errorf("connect to local provisioning socket: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localProvisioningSocketDeadline))
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return localProvisioningResponse{}, fmt.Errorf("write local provisioning request: %w", err)
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return localProvisioningResponse{}, errors.New("local provisioning transport is not a Unix socket")
	}
	if err := unixConn.CloseWrite(); err != nil {
		return localProvisioningResponse{}, fmt.Errorf("finish local provisioning request: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(conn, localProvisioningResponseMaxBytes+1))
	if err != nil {
		return localProvisioningResponse{}, fmt.Errorf("read local provisioning response: %w", err)
	}
	if len(data) == 0 || len(data) > localProvisioningResponseMaxBytes {
		return localProvisioningResponse{}, errors.New("local provisioning response is empty or too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var response localProvisioningResponse
	if err := decoder.Decode(&response); err != nil {
		return localProvisioningResponse{}, fmt.Errorf("decode local provisioning response: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return localProvisioningResponse{}, errors.New("local provisioning response contains trailing data")
	}
	if response.Version != localProvisioningProtocolVersion || (response.OperationID != "" && response.OperationID != request.OperationID) {
		return localProvisioningResponse{}, errors.New("local provisioning response version or operation ID mismatch")
	}
	return response, nil
}

func handleLocalProvisioningSocketConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(localProvisioningSocketDeadline))
	if !authorizedAdminSocketPeer(conn) {
		writeLocalProvisioningResponse(conn, localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			Code: "unauthorized_peer",
		})
		return
	}
	request, digest, err := decodeLocalProvisioningRequest(io.LimitReader(conn, localProvisioningRequestMaxBytes+1))
	if err != nil {
		writeLocalProvisioningResponse(conn, localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			Code: "invalid_request",
		})
		return
	}

	switch request.Action {
	case localProvisioningStatus:
		dbMutex.Lock()
		response := localProvisioningStatusLocked(request)
		dbMutex.Unlock()
		writeLocalProvisioningResponse(conn, response)
	case localProvisioningPrepare:
		dbMutex.Lock()
		response := localProvisioningPrepareLocked(request, digest)
		dbMutex.Unlock()
		writeLocalProvisioningResponse(conn, response)
	case localProvisioningAbort:
		dbMutex.Lock()
		response := localProvisioningAbortLocked(request)
		dbMutex.Unlock()
		writeLocalProvisioningResponse(conn, response)
	case localProvisioningCommit:
		writeLocalProvisioningResponse(conn, localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "provisioning_action_not_enabled",
		})
	default:
		writeLocalProvisioningResponse(conn, localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "unsupported_action",
		})
	}
}

func writeLocalProvisioningResponse(writer io.Writer, response localProvisioningResponse) {
	_ = json.NewEncoder(writer).Encode(response)
}

func logLocalProvisioningSocketError(code string) {
	log.Printf("[PROVISIONING] local socket: %s", code)
}


func localProvisioningStatusLocked(request localProvisioningRequest) localProvisioningResponse {
	operation, found := provisioningOperationStatusLocked(request.OperationID)
	if !found {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "operation_not_found",
		}
	}
	if operation.AccountID != request.AccountID || operation.DeviceID != request.DeviceID {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "operation_binding_conflict",
		}
	}
	response := localProvisioningResponse{
		Version: localProvisioningProtocolVersion,
		OK: true,
		OperationID: operation.OperationID,
		State: string(operation.State),
	}
	if operation.State == ProvisioningOperationPrepared {
		device := db.Devices[operation.DeviceID]
		if device == nil || device.IP != operation.ReservedIP ||
			device.PubKey != operation.DevicePublicKey || device.PrivKey == "" {
			return localProvisioningResponse{
				Version: localProvisioningProtocolVersion,
				OK: false,
				OperationID: operation.OperationID,
				State: string(operation.State),
				Code: "operation_reconciliation_required",
			}
		}
		response.ReservedIP = operation.ReservedIP
		response.PublicKey = operation.DevicePublicKey
	}
	return response
}

func localProvisioningPrepareLocked(request localProvisioningRequest, digest string) localProvisioningResponse {
	if db == nil {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "storage_unavailable",
		}
	}
	if existing, found := provisioningOperationStatusLocked(request.OperationID); found {
		if existing.AccountID != request.AccountID || existing.DeviceID != request.DeviceID ||
			existing.RequestDigest != digest {
			return localProvisioningResponse{
				Version: localProvisioningProtocolVersion,
				OK: false,
				OperationID: request.OperationID,
				Code: "operation_id_conflict",
			}
		}
		if existing.State == ProvisioningOperationPrepared {
			device := db.Devices[request.DeviceID]
			if device == nil || device.IP != existing.ReservedIP ||
				device.PubKey != existing.DevicePublicKey || device.PrivKey == "" {
				return localProvisioningResponse{
					Version: localProvisioningProtocolVersion,
					OK: false,
					OperationID: request.OperationID,
					State: string(existing.State),
					Code: "operation_reconciliation_required",
				}
			}
			return localProvisioningResponse{
				Version: localProvisioningProtocolVersion,
				OK: true,
				OperationID: existing.OperationID,
				State: string(existing.State),
				ReservedIP: existing.ReservedIP,
				PublicKey: existing.DevicePublicKey,
			}
		}
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: true,
			OperationID: existing.OperationID,
			State: string(existing.State),
		}
	}
	if provisioningDeviceInUseLocked(request.DeviceID) {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "device_already_exists",
		}
	}
	if _, exists := db.Devices[request.DeviceID]; exists {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "device_already_exists",
		}
	}
	reservedIP := getNextIP()
	if reservedIP == "" {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "region_capacity_full",
		}
	}
	privateKey, publicKey, err := generateKeyPair()
	if err != nil {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "key_generation_failed",
		}
	}
	if db.Devices == nil {
		db.Devices = make(map[string]*ClientDevice)
	}
	device := &ClientDevice{
		DeviceID: request.DeviceID,
		IP: reservedIP,
		PrivKey: privateKey,
		PubKey: publicKey,
	}
	db.Devices[request.DeviceID] = device
	operation, err := prepareProvisioningOperationLocked(ProvisioningOperationRequest{
		OperationID: request.OperationID,
		AccountID: request.AccountID,
		DeviceID: request.DeviceID,
		RequestDigest: digest,
		ReservedIP: reservedIP,
		DevicePublicKey: publicKey,
	}, time.Now().UTC())
	if err != nil {
		delete(db.Devices, request.DeviceID)
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "storage_unavailable",
		}
	}
	return localProvisioningResponse{
		Version: localProvisioningProtocolVersion,
		OK: true,
		OperationID: operation.OperationID,
		State: string(operation.State),
		ReservedIP: operation.ReservedIP,
		PublicKey: operation.DevicePublicKey,
	}
}

func localProvisioningAbortLocked(request localProvisioningRequest) localProvisioningResponse {
	operation, found := provisioningOperationStatusLocked(request.OperationID)
	if !found {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "operation_not_found",
		}
	}
	if operation.AccountID != request.AccountID || operation.DeviceID != request.DeviceID {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: request.OperationID,
			Code: "operation_binding_conflict",
		}
	}
	if operation.State == ProvisioningOperationAborted {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: true,
			OperationID: operation.OperationID,
			State: string(operation.State),
		}
	}
	if operation.State != ProvisioningOperationPrepared {
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: operation.OperationID,
			State: string(operation.State),
			Code: "operation_state_conflict",
		}
	}
	device := db.Devices[request.DeviceID]
	if device != nil {
		if operation.ReservedIP == "" || operation.DevicePublicKey == "" ||
			device.IP != operation.ReservedIP || device.PubKey != operation.DevicePublicKey {
			return localProvisioningResponse{
				Version: localProvisioningProtocolVersion,
				OK: false,
				OperationID: operation.OperationID,
				State: string(operation.State),
				Code: "operation_reconciliation_required",
			}
		}
		if provisioningDeviceInUseLocked(request.DeviceID) {
			return localProvisioningResponse{
				Version: localProvisioningProtocolVersion,
				OK: false,
				OperationID: operation.OperationID,
				State: string(operation.State),
				Code: "device_in_use",
			}
		}
		delete(db.Devices, request.DeviceID)
	}
	updated, err := transitionProvisioningOperationLocked(
		request.OperationID, ProvisioningOperationAborted, time.Now().UTC(),
	)
	if err != nil {
		if device != nil {
			db.Devices[request.DeviceID] = device
		}
		return localProvisioningResponse{
			Version: localProvisioningProtocolVersion,
			OK: false,
			OperationID: operation.OperationID,
			Code: "storage_unavailable",
		}
	}
	return localProvisioningResponse{
		Version: localProvisioningProtocolVersion,
		OK: true,
		OperationID: updated.OperationID,
		State: string(updated.State),
	}
}

func provisioningDeviceInUseLocked(deviceID string) bool {
	for _, entry := range db.Passwords {
		if entry != nil && entry.DeviceID == deviceID {
			return true
		}
	}
	_, adminDevice := adminDeviceIDSet(db)[deviceID]
	return adminDevice
}
