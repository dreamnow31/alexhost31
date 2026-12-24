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
	"os"
	"path/filepath"
	"strings"
	"unicode"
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
	if strings.TrimSpace(c.SocketPath) == "" || !filepath.IsAbs(c.SocketPath) || filepath.Clean(c.SocketPath) != c.SocketPath || len(c.SocketPath) > 107 {
		return LocalProvisioningResponse{}, errors.New("provisioning socket path must be a canonical absolute Unix socket path")
	}
	if err := validateLocalProvisioningClientRequest(request); err != nil {
		return LocalProvisioningResponse{}, err
	}
	if err := verifyLocalProvisioningSocketPath(c.SocketPath); err != nil {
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

	frame := append(payload, '\n')
	for len(frame) > 0 {
		written, writeErr := conn.Write(frame)
		if writeErr != nil {
			return LocalProvisioningResponse{}, fmt.Errorf("write local provisioning request: %w", writeErr)
		}
		if written == 0 {
			return LocalProvisioningResponse{}, io.ErrShortWrite
		}
		frame = frame[written:]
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
	switch response.State {
	case "prepared", "committing", "committed", "aborted", "error":
	default:
		return LocalProvisioningResponse{}, errors.New("unsupported local provisioning response state")
	}
	if response.AppliedDevices < 0 || response.AppliedDevices > 10000 {
		return LocalProvisioningResponse{}, errors.New("local provisioning response device count is invalid")
	}
	if response.SpeedMbps != nil {
		if err := validateLocalProvisioningSpeed(*response.SpeedMbps); err != nil {
			return LocalProvisioningResponse{}, fmt.Errorf("invalid local provisioning response speed: %w", err)
		}
		if request.SpeedMbps != nil && *response.SpeedMbps != *request.SpeedMbps {
			return LocalProvisioningResponse{}, errors.New("local provisioning response speed mismatch")
		}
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
	if response.OperationID != request.OperationID {
		return LocalProvisioningResponse{}, errors.New("local provisioning response operation ID mismatch")
	}
	if response.SpeedMbps == nil {
		return LocalProvisioningResponse{}, errors.New("local provisioning response omitted speed policy")
	}
	switch request.Action {
	case LocalProvisioningPrepare:
		if response.State != "prepared" && response.State != "committing" && response.State != "committed" && response.State != "aborted" {
			return LocalProvisioningResponse{}, errors.New("unexpected state returned for prepare")
		}
	case LocalProvisioningCommit:
		if response.State != "committed" {
			return LocalProvisioningResponse{}, errors.New("commit did not reach committed state")
		}
	case LocalProvisioningAbort:
		if response.State != "aborted" {
			return LocalProvisioningResponse{}, errors.New("abort did not reach aborted state")
		}
	case LocalProvisioningStatus:
	}
	return response, nil
}

func verifyLocalProvisioningSocketPath(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect local provisioning socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return errors.New("local provisioning socket must be a mode-0600 Unix socket")
	}
	parentPath := filepath.Dir(path)
	if parentPath == string(os.PathSeparator) {
		return errors.New("local provisioning socket parent directory must be private")
	}
	parts := strings.Split(strings.TrimPrefix(parentPath, string(os.PathSeparator)), string(os.PathSeparator))
	current := string(os.PathSeparator)
	for i, part := range parts {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		parent, err := os.Lstat(current)
		if err != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 {
			return errors.New("local provisioning socket path must not traverse symlink or non-directory components")
		}
		if i == len(parts)-1 && parent.Mode().Perm()&0077 != 0 {
			return errors.New("local provisioning socket parent directory must be private")
		}
	}
	return nil
}

func validateLocalProvisioningClientRequest(request LocalProvisioningRequest) error {
	if request.Version != localProvisioningClientProtocolVersion {
		return errors.New("unsupported local provisioning request version")
	}
	if !validLocalProvisioningClientIdentifier(request.OperationID, 160) {
		return errors.New("invalid local provisioning operation ID")
	}
	if !validLocalProvisioningClientIdentifier(request.AccountID, 128) {
		return errors.New("invalid local provisioning account ID")
	}
	if !validLocalProvisioningClientIdentifier(request.DeviceID, 128) {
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
		if err := validateLocalProvisioningSpeed(*request.SpeedMbps); err != nil {
			return err
		}
	}
	return nil
}

func validLocalProvisioningClientIdentifier(value string, maxLength int) bool {
	if value == "" || len(value) > maxLength || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func validateLocalProvisioningSpeed(speed float64) error {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 || speed > 10000 || (speed > 0 && speed < 0.1) {
		return errors.New("local provisioning speed must be 0 (unlimited) or between 0.1 and 10000 Mbps")
	}
	scaled := speed * 1000
	if math.Abs(scaled-math.Round(scaled)) > 1e-7 {
		return errors.New("local provisioning speed supports at most three decimal places")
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
