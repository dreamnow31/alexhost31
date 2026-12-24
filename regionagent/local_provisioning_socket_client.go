package regionagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
	"time"
)

const (
	localProvisioningClientProtocolVersion = 1
	localProvisioningClientMaxRequestBytes = 16 << 10
	localProvisioningClientMaxResponseBytes = 16 << 10
)

type LocalProvisioningAction string

const (
	LocalProvisioningPrepare LocalProvisioningAction = "prepare"
	LocalProvisioningCommit  LocalProvisioningAction = "commit"
	LocalProvisioningAbort   LocalProvisioningAction = "abort"
	LocalProvisioningStatus  LocalProvisioningAction = "status"
)

type LocalProvisioningRequest struct {
	Version     int                     `json:"version"`
	OperationID string                  `json:"operation_id"`
	AccountID   string                  `json:"account_id"`
	DeviceID    string                  `json:"device_id"`
	SpeedMbps   *float64                `json:"speed_mbps,omitempty"`
	Action      LocalProvisioningAction `json:"action"`
}

type LocalProvisioningResponse struct {
	Version        int      `json:"version"`
	OperationID    string   `json:"operation_id,omitempty"`
	State          string   `json:"state,omitempty"`
	Code           string   `json:"code,omitempty"`
	Message        string   `json:"message,omitempty"`
	SpeedMbps      *float64 `json:"speed_mbps,omitempty"`
	AppliedDevices int      `json:"applied_devices,omitempty"`
}

// LocalProvisioningSocketClient speaks only the daemon's bounded Unix-socket
// protocol. It does not expose arbitrary admin commands or network transport.
type LocalProvisioningSocketClient struct {
	SocketPath string
	Timeout    time.Duration
}

func (c LocalProvisioningSocketClient) Execute(ctx context.Context, request LocalProvisioningRequest) (LocalProvisioningResponse, error) {
	if ctx == nil {
		return LocalProvisioningResponse{}, errors.New("provisioning context is required")
	}
	if strings.TrimSpace(c.SocketPath) == "" {
		return LocalProvisioningResponse{}, errors.New("provisioning socket path is required")
	}
	if err := validateLocalProvisioningClientRequest(request); err != nil {
		return LocalProvisioningResponse{}, err
	}

	payload, err := json.Marshal(request)
	if err != nil {
		return LocalProvisioningResponse{}, fmt.Errorf("encode local provisioning request: %w", err)
	}
	if len(payload)+1 > localProvisioningClientMaxRequestBytes {
		return LocalProvisioningResponse{}, errors.New("local provisioning request exceeds size limit")
	}

	timeout := c.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	if timeout < time.Second || timeout > 60*time.Second {
		return LocalProvisioningResponse{}, errors.New("local provisioning timeout must be between 1 and 60 seconds")
	}

	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "unix", c.SocketPath)
	if err != nil {
		return LocalProvisioningResponse{}, fmt.Errorf("connect to local provisioning socket: %w", err)
	}
	defer conn.Close()

	deadline := time.Now().Add(timeout)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return LocalProvisioningResponse{}, fmt.Errorf("set local provisioning deadline: %w", err)
	}
	stopCancellation := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stopCancellation()

	if _, err := conn.Write(append(payload, '\n')); err != nil {
		return LocalProvisioningResponse{}, fmt.Errorf("write local provisioning request: %w", err)
	}
	responseBytes, err := readLocalProvisioningClientResponse(conn)
	if err != nil {
		return LocalProvisioningResponse{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(responseBytes))
	decoder.DisallowUnknownFields()
	var response LocalProvisioningResponse
	if err := decoder.Decode(&response); err != nil {
		return LocalProvisioningResponse{}, fmt.Errorf("decode local provisioning response: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return LocalProvisioningResponse{}, errors.New("local provisioning response must contain one JSON object")
	}
	if response.Version != localProvisioningClientProtocolVersion {
		return LocalProvisioningResponse{}, errors.New("unsupported local provisioning response version")
	}
	if response.OperationID != "" && response.OperationID != request.OperationID {
		return LocalProvisioningResponse{}, errors.New("local provisioning response operation ID mismatch")
	}
	if response.State == "error" {
		message := strings.TrimSpace(response.Message)
		if message == "" {
			message = "local provisioning operation failed"
		}
		if response.Code != "" {
			return response, fmt.Errorf("local provisioning %s: %s", response.Code, message)
		}
		return response, errors.New(message)
	}
	if response.State == "" {
		return LocalProvisioningResponse{}, errors.New("local provisioning response omitted operation state")
	}
	return response, nil
}

func validateLocalProvisioningClientRequest(request LocalProvisioningRequest) error {
	if request.Version != localProvisioningClientProtocolVersion {
		return errors.New("unsupported local provisioning request version")
	}
	if request.OperationID == "" || len(request.OperationID) > 160 || strings.TrimSpace(request.OperationID) != request.OperationID {
		return errors.New("invalid local provisioning operation ID")
	}
	if request.AccountID == "" || len(request.AccountID) > 128 || strings.TrimSpace(request.AccountID) != request.AccountID {
		return errors.New("invalid local provisioning account ID")
	}
	if request.DeviceID == "" || len(request.DeviceID) > 128 || strings.TrimSpace(request.DeviceID) != request.DeviceID {
		return errors.New("invalid local provisioning device ID")
	}
	switch request.Action {
	case LocalProvisioningPrepare, LocalProvisioningCommit, LocalProvisioningAbort:
		if request.SpeedMbps == nil {
			return errors.New("speed limit is required for this local provisioning action")
		}
	case LocalProvisioningStatus:
	default:
		return errors.New("unsupported local provisioning action")
	}
	if request.SpeedMbps != nil {
		speed := *request.SpeedMbps
		if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 || speed > 10000 {
			return errors.New("local provisioning speed must be between 0 and 10000 Mbps")
		}
		scaled := speed * 1000
		if math.Abs(scaled-math.Round(scaled)) > 1e-7 {
			return errors.New("local provisioning speed supports at most three decimal places")
		}
	}
	return nil
}

func readLocalProvisioningClientResponse(reader io.Reader) ([]byte, error) {
	buffered := bufio.NewReaderSize(reader, localProvisioningClientMaxResponseBytes+1)
	line, err := buffered.ReadSlice('\n')
	if err != nil {
		if errors.Is(err, bufio.ErrBufferFull) || len(line) > localProvisioningClientMaxResponseBytes {
			return nil, errors.New("local provisioning response exceeds size limit")
		}
		return nil, fmt.Errorf("read local provisioning response: %w", err)
	}
	if len(line) == 0 || len(line) > localProvisioningClientMaxResponseBytes {
		return nil, errors.New("local provisioning response is empty or too large")
	}
	return bytes.TrimSpace(line), nil
}
