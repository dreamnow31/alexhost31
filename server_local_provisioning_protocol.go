package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	localProvisioningProtocolVersion = 1
	localProvisioningRequestMaxBytes = 16 << 10
)

type localProvisioningAction string

const (
	localProvisioningPrepare localProvisioningAction = "prepare"
	localProvisioningCommit  localProvisioningAction = "commit"
	localProvisioningAbort   localProvisioningAction = "abort"
	localProvisioningStatus  localProvisioningAction = "status"
)

// localProvisioningRequest is intentionally narrower than adminRequest. It
// contains no password, path, command, interface name, IP, or key material.
type localProvisioningRequest struct {
	Version     int                     `json:"version"`
	OperationID string                  `json:"operation_id"`
	AccountID   string                  `json:"account_id"`
	DeviceID    string                  `json:"device_id"`
	Action      localProvisioningAction `json:"action"`
}

type localProvisioningResponse struct {
	Version     int    `json:"version"`
	OK          bool   `json:"ok"`
	OperationID string `json:"operation_id,omitempty"`
	State       string `json:"state,omitempty"`
	ReservedIP  string `json:"reserved_ip,omitempty"`
	PublicKey   string `json:"public_key,omitempty"`
	Code        string `json:"code,omitempty"`
}

// decodeLocalProvisioningRequest strictly decodes one bounded JSON envelope
// and derives the idempotency digest locally. Caller-supplied digest fields
// are rejected as unknown input.
func decodeLocalProvisioningRequest(reader io.Reader) (localProvisioningRequest, string, error) {
	if reader == nil {
		return localProvisioningRequest{}, "", errors.New("provisioning request reader is nil")
	}
	data, err := io.ReadAll(io.LimitReader(reader, localProvisioningRequestMaxBytes+1))
	if err != nil {
		return localProvisioningRequest{}, "", fmt.Errorf("read provisioning request: %w", err)
	}
	if len(data) == 0 || len(data) > localProvisioningRequestMaxBytes {
		return localProvisioningRequest{}, "", errors.New("provisioning request is empty or too large")
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var request localProvisioningRequest
	if err := decoder.Decode(&request); err != nil {
		return localProvisioningRequest{}, "", fmt.Errorf("invalid provisioning request: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return localProvisioningRequest{}, "", errors.New("provisioning request must contain exactly one JSON value")
	}
	if err := validateLocalProvisioningRequest(request); err != nil {
		return localProvisioningRequest{}, "", err
	}
	canonical, err := json.Marshal(request)
	if err != nil {
		return localProvisioningRequest{}, "", fmt.Errorf("canonicalize provisioning request: %w", err)
	}
	digest := sha256.Sum256(canonical)
	return request, hex.EncodeToString(digest[:]), nil
}

func validateLocalProvisioningRequest(request localProvisioningRequest) error {
	if request.Version != localProvisioningProtocolVersion {
		return fmt.Errorf("unsupported provisioning protocol version")
	}
	if request.OperationID == "" || len(request.OperationID) > 160 || strings.TrimSpace(request.OperationID) != request.OperationID {
		return errors.New("invalid provisioning operation ID")
	}
	if request.AccountID == "" || len(request.AccountID) > 128 || strings.TrimSpace(request.AccountID) != request.AccountID {
		return errors.New("invalid provisioning account ID")
	}
	if request.DeviceID == "" || len(request.DeviceID) > 128 || strings.TrimSpace(request.DeviceID) != request.DeviceID {
		return errors.New("invalid provisioning device ID")
	}
	switch request.Action {
	case localProvisioningPrepare, localProvisioningCommit, localProvisioningAbort, localProvisioningStatus:
		return nil
	default:
		return errors.New("unsupported provisioning action")
	}
}
