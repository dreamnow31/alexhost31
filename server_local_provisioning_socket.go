package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var ErrLocalProvisioningAccountDeviceNotFound = errors.New("account device is not provisioned in this region")

func localProvisioningSocketPath(configDir string) string {
	if filepath.Clean(configDir) == "/etc/wdtt" {
		return "/run/wdtt/provisioning.sock"
	}
	return filepath.Join(configDir, "provisioning.sock")
}

// startLocalProvisioningSocket exposes only the narrow, daemon-owned policy
// protocol to a same-UID local region agent. It is opt-in and never listens on
// TCP or accepts caller-supplied commands, paths, passwords or key material.
func startLocalProvisioningSocket(ctx context.Context, configDir string) error {
	path := localProvisioningSocketPath(configDir)
	if err := prepareAdminSocketPath(path); err != nil {
		return fmt.Errorf("prepare local provisioning socket path: %w", err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return err
	}
	context.AfterFunc(ctx, func() {
		_ = listener.Close()
		_ = os.Remove(path)
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("[PROVISIONING] socket accept: %v", err)
				}
				return
			}
			go handleLocalProvisioningSocketConn(conn, configDir)
		}
	}()
	log.Printf("[PROVISIONING] Локальный policy socket: %s", path)
	return nil
}

func handleLocalProvisioningSocketConn(conn net.Conn, configDir string) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if !authorizedAdminSocketPeer(conn) {
		_ = json.NewEncoder(conn).Encode(localProvisioningResponse{
			Version: localProvisioningProtocolVersion, State: "error", Code: "unauthorized_peer",
			Message: "local provisioning peer is not authorized",
		})
		return
	}
	request, digest, err := readLocalProvisioningSocketRequest(conn)
	if err != nil {
		_ = json.NewEncoder(conn).Encode(localProvisioningResponse{
			Version: localProvisioningProtocolVersion, State: "error", Code: "invalid_request", Message: err.Error(),
		})
		return
	}
	response, err := executeLocalProvisioningRequest(configDir, request, digest)
	if err != nil {
		code := "operation_failed"
		if errors.Is(err, ErrLocalProvisioningAccountDeviceNotFound) {
			code = "account_device_not_found"
		}
		_ = json.NewEncoder(conn).Encode(localProvisioningResponse{
			Version: localProvisioningProtocolVersion, OperationID: request.OperationID,
			State: "error", Code: code, Message: err.Error(),
		})
		return
	}
	_ = json.NewEncoder(conn).Encode(response)
}

func readLocalProvisioningSocketRequest(reader io.Reader) (localProvisioningRequest, string, error) {
	buffered := bufio.NewReaderSize(reader, localProvisioningRequestMaxBytes+1)
	data, err := buffered.ReadSlice('\n')
	if err != nil {
		if errors.Is(err, bufio.ErrBufferFull) || len(data) > localProvisioningRequestMaxBytes {
			return localProvisioningRequest{}, "", errors.New("provisioning request is too large")
		}
		return localProvisioningRequest{}, "", fmt.Errorf("read provisioning request line: %w", err)
	}
	if len(data) == 0 || len(data) > localProvisioningRequestMaxBytes {
		return localProvisioningRequest{}, "", errors.New("provisioning request is empty or too large")
	}
	return decodeLocalProvisioningRequest(bytes.NewReader(data))
}

func executeLocalProvisioningRequest(configDir string, request localProvisioningRequest, digest string) (localProvisioningResponse, error) {
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db == nil {
		return localProvisioningResponse{}, errors.New("region database is not initialized")
	}
	journal, err := newServerProvisioningJournalLocked()
	if err != nil {
		return localProvisioningResponse{}, err
	}
	now := time.Now()
	switch request.Action {
	case localProvisioningPrepare:
		if !accountDeviceBindingExists(request.AccountID, request.DeviceID) {
			return localProvisioningResponse{}, ErrLocalProvisioningAccountDeviceNotFound
		}
		operation, err := journal.prepare(ProvisioningOperationRequest{
			OperationID: request.OperationID,
			AccountID: request.AccountID,
			DeviceID: request.DeviceID,
			SpeedMbps: cloneFloat64(request.SpeedMbps),
			RequestDigest: digest,
		}, now)
		if err != nil {
			return localProvisioningResponse{}, err
		}
		return provisioningResponse(operation, 0), nil

	case localProvisioningStatus:
		operation, ok := journal.status(request.OperationID)
		if !ok {
			return localProvisioningResponse{}, errors.New("provisioning operation not found")
		}
		if operation.AccountID != request.AccountID || operation.DeviceID != request.DeviceID {
			return localProvisioningResponse{}, errors.New("provisioning operation identity mismatch")
		}
		return provisioningResponse(operation, 0), nil

	case localProvisioningAbort:
		operation, ok := journal.status(request.OperationID)
		if !ok {
			return localProvisioningResponse{}, errors.New("provisioning operation not found")
		}
		if !sameProvisioningRequest(operation, request, digest) {
			return localProvisioningResponse{}, errors.New("provisioning operation request mismatch")
		}
		if operation.State == ProvisioningOperationAborted {
			return provisioningResponse(operation, 0), nil
		}
		if operation.State != ProvisioningOperationPrepared {
			return localProvisioningResponse{}, errors.New("only a prepared operation can be aborted")
		}
		operation, err = journal.transition(request.OperationID, ProvisioningOperationAborted, now)
		if err != nil {
			return localProvisioningResponse{}, err
		}
		return provisioningResponse(operation, 0), nil

	case localProvisioningCommit:
		operation, ok := journal.status(request.OperationID)
		if !ok {
			return localProvisioningResponse{}, errors.New("provisioning operation not found")
		}
		if !sameProvisioningRequest(operation, request, digest) {
			return localProvisioningResponse{}, errors.New("provisioning operation request mismatch")
		}
		if operation.State == ProvisioningOperationCommitted {
			return provisioningResponse(operation, accountVPNEntryCount(operation.AccountID)), nil
		}
		if !accountDeviceBindingExists(operation.AccountID, operation.DeviceID) {
			return localProvisioningResponse{}, ErrLocalProvisioningAccountDeviceNotFound
		}
		if operation.State == ProvisioningOperationPrepared {
			operation, err = journal.transition(request.OperationID, ProvisioningOperationCommitting, now)
			if err != nil {
				return localProvisioningResponse{}, err
			}
		}
		if operation.State != ProvisioningOperationCommitting || operation.SpeedMbps == nil {
			return localProvisioningResponse{}, errors.New("provisioning operation is not ready to commit")
		}
		_, err = adminSetAccountSpeedLimit(configDir, db, []string{
			"--account-id", operation.AccountID,
			"--speed-mbps", strconv.FormatFloat(*operation.SpeedMbps, 'f', -1, 64),
		})
		if err != nil {
			// Leave the durable operation in "committing". The request is
			// idempotent and can be retried now or recovered after restart.
			return localProvisioningResponse{}, err
		}
		operation, err = journal.transition(request.OperationID, ProvisioningOperationCommitted, time.Now())
		if err != nil {
			// The policy update is already persisted. Startup recovery will
			// replay the idempotent update and finish this journal transition.
			return localProvisioningResponse{}, err
		}
		return provisioningResponse(operation, accountVPNEntryCount(operation.AccountID)), nil
	default:
		return localProvisioningResponse{}, errors.New("unsupported local provisioning action")
	}
}

func sameProvisioningRequest(operation ProvisioningOperation, request localProvisioningRequest, digest string) bool {
	return operation.AccountID == request.AccountID &&
		operation.DeviceID == request.DeviceID &&
		strings.EqualFold(operation.RequestDigest, digest)
}

func accountDeviceBindingExists(accountID, deviceID string) bool {
	for _, entry := range db.Passwords {
		if entry != nil && entry.AccountID == accountID && entry.DeviceID == deviceID {
			return true
		}
	}
	return false
}

func accountVPNEntryCount(accountID string) int {
	count := 0
	for _, entry := range db.Passwords {
		if entry != nil && entry.AccountID == accountID {
			count++
		}
	}
	return count
}

func provisioningResponse(operation ProvisioningOperation, appliedDevices int) localProvisioningResponse {
	return localProvisioningResponse{
		Version: localProvisioningProtocolVersion,
		OperationID: operation.OperationID,
		State: string(operation.State),
		SpeedMbps: cloneFloat64(operation.SpeedMbps),
		AppliedDevices: appliedDevices,
	}
}

// recoverLocalProvisioningOperations replays only durable "committing" speed
// policy updates. Reapplying the same account limit is idempotent.
func recoverLocalProvisioningOperations() error {
	dbMutex.Lock()
	defer dbMutex.Unlock()
	if db == nil || len(db.ProvisioningOperations) == 0 {
		return nil
	}
	journal, err := newServerProvisioningJournalLocked()
	if err != nil {
		return err
	}
	operationIDs := make([]string, 0, len(db.ProvisioningOperations))
	for operationID, operation := range db.ProvisioningOperations {
		if operation.State == ProvisioningOperationCommitting {
			operationIDs = append(operationIDs, operationID)
		}
	}
	for _, operationID := range operationIDs {
		operation, ok := journal.status(operationID)
		if !ok || operation.SpeedMbps == nil {
			continue
		}
		if !accountDeviceBindingExists(operation.AccountID, operation.DeviceID) {
			log.Printf("[PROVISIONING] operation %s awaits account device binding", deviceLogRef(operation.DeviceID))
			continue
		}
		if _, err := adminSetAccountSpeedLimit(filepath.Dir(dbFile), db, []string{
			"--account-id", operation.AccountID,
			"--speed-mbps", strconv.FormatFloat(*operation.SpeedMbps, 'f', -1, 64),
		}); err != nil {
			log.Printf("[PROVISIONING] operation %s recovery deferred: %v", operation.OperationID, err)
			continue
		}
		if _, err := journal.transition(operationID, ProvisioningOperationCommitted, time.Now()); err != nil {
			return err
		}
	}
	return nil
}
