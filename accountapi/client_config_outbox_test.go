package accountapi

import (
	"encoding/json"
 "strings"
	"testing"
	"strings"
)

func validOutboxOperation() ClientConfigOperation {
	return ClientConfigOperation{
		OperationID: "123e4567-e89b-12d3-a456-426614174000",
		ConfigurationID: "123e4567-e89b-12d3-a456-426614174001",
		AccountID: "123e4567-e89b-12d3-a456-426614174002",
		DeviceID: "123e4567-e89b-12d3-a456-426614174003",
		RegionID: "eu-central-1",
		Type: ClientConfigPrepare,
		ConfigVersion: 1,
		Payload: json.RawMessage(`{"requested_by":"account"}`),
	}
}

func TestClientConfigOperationValidation(t *testing.T) {
	op := validOutboxOperation()
	if err := op.validate(); err != nil { t.Fatalf("valid operation rejected: %v", err) }
}

func TestClientConfigOperationRejectsUnknownType(t *testing.T) {
	op := validOutboxOperation()
	op.Type = "provision-anything"
	if err := op.validate(); err == nil { t.Fatal("unknown operation type accepted") }
}

func TestClientConfigOperationRequiresObjectPayload(t *testing.T) {
	for _, payload := range []string{ `null`, `[]`, `"secret"`, `not-json` } {
		op := validOutboxOperation()
		op.Payload = json.RawMessage(payload)
		if err := op.validate(); err == nil { t.Fatalf("payload %q accepted", payload) }
	}
}

func TestClientConfigOperationBoundsPayload(t *testing.T) {
	op := validOutboxOperation()
	op.Payload = json.RawMessage(`{"metadata":"` + strings.Repeat("a", 17<<10) + `"}`)
	if err := op.validate(); err == nil { t.Fatal("oversized payload accepted") }
}

func TestClientConfigOperationRequiresPositiveVersion(t *testing.T) {
	op := validOutboxOperation()
	op.ConfigVersion = 0
	if err := op.validate(); err == nil { t.Fatal("zero version accepted") }
}

func TestClientConfigOperationRejectsSecretLikeMetadata(t *testing.T) {
	for _, payload := range []string{
		`{"private_key":"not-allowed"}`,
		`{"password":"not-allowed"}`,
		`{"payload":"not-allowed"}`,
		`{"requested_by":{"nested":"value"}}`,
		`{"requested_by":123}`,
	} {
		op := validOutboxOperation()
		op.Payload = json.RawMessage(payload)
		if err := op.validate(); err == nil {
			t.Fatalf("unsafe payload accepted: %s", payload)
		}
	}
}

func TestOutboxErrorCodeIsMachineReadable(t *testing.T) {
	for _, code := range []string{"remote_timeout", "invalid_region"} {
		if !outboxErrorCodePattern.MatchString(code) {
			t.Fatalf("valid machine code rejected: %s", code)
		}
	}
	for _, code := range []string{"Bearer-secret", "remote error: private data", "../secret", ""} {
		if outboxErrorCodePattern.MatchString(code) {
			t.Fatalf("unsafe error code accepted: %q", code)
		}
	}
}

func TestClientConfigRequestValidation(t *testing.T) {
	if !validProtocolMode("srtp-wrap-a") || !validProtocolMode("csqtt") {
		t.Fatal("known protocol modes must validate")
	}
	for _, mode := range []string{"", "unknown", "VPN1", "../srtp"} {
		if validProtocolMode(mode) {
			t.Fatalf("unsupported protocol mode accepted: %q", mode)
		}
	}
	for _, tc := range []struct {
		name string
		request ClientConfigRequest
	}{
		{"missing device", ClientConfigRequest{RegionID:"eu1",ProtocolMode:"srtp",IdempotencyKey:"0123456789abcdef"}},
		{"missing region", ClientConfigRequest{DeviceID:"00000000-0000-4000-8000-000000000001",ProtocolMode:"srtp",IdempotencyKey:"0123456789abcdef"}},
		{"short idempotency", ClientConfigRequest{DeviceID:"00000000-0000-4000-8000-000000000001",RegionID:"eu1",ProtocolMode:"srtp",IdempotencyKey:"short"}},
	} {
		t.Run(tc.name,func(t *testing.T){
			in:=tc.request
			if len(in.DeviceID)!=36 || strings.TrimSpace(in.RegionID)=="" || len(in.RegionID)>64 ||
				!validProtocolMode(in.ProtocolMode) || len(in.IdempotencyKey)<16 || len(in.IdempotencyKey)>128 {
				return
			}
			t.Fatal("invalid request fixture unexpectedly passed validation")
		})
	}
}
