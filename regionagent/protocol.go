package regionagent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const (
	ProtocolVersion = 1
	MaxRequestBytes = 16 << 10
	MaxResponseBytes = 4 << 10
)

type Action string

const (
	ActionPrepare Action = "prepare"
	ActionStatus Action = "status"
	ActionCommit Action = "commit"
	ActionAbort Action = "abort"
)

type Request struct {
	Version int `json:"version"`
	RegionID string `json:"region_id"`
	OperationID string `json:"operation_id"`
	AccountID string `json:"account_id"`
	DeviceID string `json:"device_id"`
	Action Action `json:"action"`
}

type Response struct {
	Version int `json:"version"`
	OK bool `json:"ok"`
	RegionID string `json:"region_id"`
	OperationID string `json:"operation_id,omitempty"`
	State string `json:"state,omitempty"`
	ReservedIP string `json:"reserved_ip,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
	Code string `json:"code,omitempty"`
}

type localRequest struct {
	Version int `json:"version"`
	OperationID string `json:"operation_id"`
	AccountID string `json:"account_id"`
	DeviceID string `json:"device_id"`
	Action Action `json:"action"`
}

type localResponse struct {
	Version int `json:"version"`
	OK bool `json:"ok"`
	OperationID string `json:"operation_id,omitempty"`
	State string `json:"state,omitempty"`
	ReservedIP string `json:"reserved_ip,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
	Code string `json:"code,omitempty"`
}

func actionPath(action Action) string {
	switch action {
	case ActionPrepare:
		return "/v1/provisioning/prepare"
	case ActionStatus:
		return "/v1/provisioning/status"
	case ActionCommit:
		return "/v1/provisioning/commit"
	case ActionAbort:
		return "/v1/provisioning/abort"
	default:
		return ""
	}
}

func validIdentifier(value string, max int) bool {
	if value == "" || len(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') &&
			!(r >= 'A' && r <= 'Z') &&
			!(r >= '0' && r <= '9') &&
			r != '-' && r != '_' && r != '.' && r != ':' {
			return false
		}
	}
	return true
}

func validateRequest(request Request) error {
	if request.Version != ProtocolVersion {
		return errors.New("unsupported region-agent protocol version")
	}
	if !validIdentifier(request.RegionID, 64) ||
		!validIdentifier(request.OperationID, 160) ||
		!validIdentifier(request.AccountID, 128) ||
		!validIdentifier(request.DeviceID, 128) {
		return errors.New("invalid region-agent request identifier")
	}
	if actionPath(request.Action) == "" {
		return errors.New("unsupported region-agent action")
	}
	return nil
}

func decodeRequest(reader io.Reader) (Request, error) {
	data, err := io.ReadAll(io.LimitReader(reader, MaxRequestBytes+1))
	if err != nil {
		return Request{}, err
	}
	if len(data) == 0 || len(data) > MaxRequestBytes {
		return Request{}, errors.New("region-agent request is empty or too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var request Request
	if err := decoder.Decode(&request); err != nil {
		return Request{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Request{}, errors.New("region-agent request contains trailing data")
	}
	return request, validateRequest(request)
}

func decodeResponse(data []byte) (Response, error) {
	if len(data) == 0 || len(data) > MaxResponseBytes {
		return Response{}, errors.New("region-agent response is empty or too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var response Response
	if err := decoder.Decode(&response); err != nil {
		return Response{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Response{}, errors.New("region-agent response contains trailing data")
	}
	if response.Version != ProtocolVersion || !validIdentifier(response.RegionID, 64) {
		return Response{}, errors.New("invalid region-agent response envelope")
	}
	return response, nil
}
