package accountapi

import (
	"encoding/json"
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
		ProtocolMode: "srtp-wrap-a",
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
	valid := ClientConfigRequest{
		DeviceID: "00000000-0000-4000-8000-000000000001",
		RegionID: "eu1", ProtocolMode: "srtp-wrap-a",
		IdempotencyKey: "0123456789abcdef",
	}
	if err := valid.validate(); err != nil { t.Fatalf("valid request rejected: %v", err) }
	for _, mutate := range []func(*ClientConfigRequest){
		func(v *ClientConfigRequest) { v.DeviceID = "bad" },
		func(v *ClientConfigRequest) { v.DeviceID = "zzzzzzzz-zzzz-4zzz-8zzz-zzzzzzzzzzzz" },
		func(v *ClientConfigRequest) { v.RegionID = "" },
		func(v *ClientConfigRequest) { v.ProtocolMode = "unknown" },
		func(v *ClientConfigRequest) { v.IdempotencyKey = "short" },
	} {
		in := valid
		mutate(&in)
		if err := in.validate(); err == nil { t.Fatalf("invalid request accepted: %+v", in) }
	}
}

func TestClientConfigOperationRejectsNonUUIDIdentifiers(t *testing.T) {
 for _, mutate := range []func(*ClientConfigOperation){
  func(v *ClientConfigOperation) { v.OperationID = "not-a-uuid" },
  func(v *ClientConfigOperation) { v.ConfigurationID = "not-a-uuid" },
  func(v *ClientConfigOperation) { v.AccountID = "not-a-uuid" },
  func(v *ClientConfigOperation) { v.DeviceID = "not-a-uuid" },
 } {
  op:=validOutboxOperation()
  mutate(&op)
  if err:=op.validate();err==nil { t.Fatalf("invalid identifier accepted: %+v",op) }
 }
}
