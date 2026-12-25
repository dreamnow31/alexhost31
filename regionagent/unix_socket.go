package regionagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"time"
)

type LocalExecutor interface {
	Execute(context.Context, localRequest) (localResponse, error)
}

type UnixSocketExecutor struct {
	path string
	timeout time.Duration
}

func NewUnixSocketExecutor(path string, timeout time.Duration) (*UnixSocketExecutor, error) {
	if strings.TrimSpace(path) == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("region-agent local socket path must be absolute and canonical")
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if timeout > 30*time.Second {
		return nil, errors.New("region-agent local socket timeout exceeds 30 seconds")
	}
	return &UnixSocketExecutor{path: path, timeout: timeout}, nil
}

func (e *UnixSocketExecutor) Execute(ctx context.Context, request localRequest) (localResponse, error) {
	if e == nil || ctx == nil || e.path == "" {
		return localResponse{}, errors.New("region-agent local socket executor is not configured")
	}
	if request.Version != ProtocolVersion || !validIdentifier(request.OperationID, 160) ||
		!validIdentifier(request.AccountID, 128) || !validIdentifier(request.DeviceID, 128) ||
		actionPath(request.Action) == "" {
		return localResponse{}, errors.New("invalid local provisioning request")
	}
	dialer := net.Dialer{Timeout: e.timeout}
	conn, err := dialer.DialContext(ctx, "unix", e.path)
	if err != nil {
		return localResponse{}, fmt.Errorf("connect to daemon provisioning socket: %w", err)
	}
	defer conn.Close()
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()
	deadline := time.Now().Add(e.timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return localResponse{}, err
	}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return localResponse{}, fmt.Errorf("write daemon provisioning request: %w", err)
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return localResponse{}, errors.New("daemon provisioning transport is not Unix")
	}
	if err := unixConn.CloseWrite(); err != nil {
		return localResponse{}, fmt.Errorf("finish daemon provisioning request: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(conn, MaxResponseBytes+1))
	if err != nil {
		return localResponse{}, fmt.Errorf("read daemon provisioning response: %w", err)
	}
	if len(data) == 0 || len(data) > MaxResponseBytes {
		return localResponse{}, errors.New("daemon provisioning response is empty or too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var response localResponse
	if err := decoder.Decode(&response); err != nil {
		return localResponse{}, fmt.Errorf("decode daemon provisioning response: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return localResponse{}, errors.New("daemon provisioning response contains trailing data")
	}
	if response.Version != ProtocolVersion ||
		(response.OperationID != "" && response.OperationID != request.OperationID) {
		return localResponse{}, errors.New("daemon provisioning response binding mismatch")
	}
	return response, nil
}
