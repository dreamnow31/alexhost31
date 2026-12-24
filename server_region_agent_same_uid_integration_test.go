package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"wg-turn-client/regionagent"
)

// This integration test runs the real daemon-owned Unix socket and the real
// region-agent HTTP handler under the same effective OS identity. It exercises
// the SO_PEERCRED boundary instead of replacing the socket client with a mock.
func TestRegionAgentSpeedPolicyUsesDaemonSocketWithSameUID(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Unix peer credentials are Linux-specific")
	}

	entry, _, configDir := limitsTestDB(t)
	accountID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	deviceID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	entry.AccountID = accountID
	entry.DeviceID = deviceID

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := startLocalProvisioningSocket(ctx, configDir); err != nil {
		t.Fatalf("start daemon provisioning socket: %v", err)
	}

	const token = "same-uid-region-agent-test-token-0123456789"
	handler, err := regionagent.NewHandler(regionagent.Config{
		RegionID:                    "region-test",
		AuthToken:                   token,
		AccountKey:                  bytes.Repeat([]byte{0x42}, 32),
		ConfigDir:                   configDir,
		AdminBinary:                 "/bin/false",
		LocalProvisioningSocketPath: localProvisioningSocketPath(configDir),
	}, nil)
	if err != nil {
		t.Fatalf("create region-agent handler: %v", err)
	}

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	body := strings.NewReader(`{
		"operation_id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc",
		"device_id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		"speed_mbps":0.1
	}`)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		server.URL+"/v1/accounts/"+accountID+"/speed-limit", body)
	if err != nil {
		t.Fatalf("create speed policy request: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")

	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("call region-agent speed policy endpoint: %v", err)
	}
	defer response.Body.Close()

	var result struct {
		AccountRef     string  `json:"account_ref"`
		OperationID    string  `json:"operation_id"`
		State          string  `json:"state"`
		SpeedMbps      float64 `json:"speed_mbps"`
		AppliedDevices *int    `json:"applied_devices"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode region-agent response: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("region-agent returned %d: %+v", response.StatusCode, result)
	}
	if result.AccountRef != accountID || result.OperationID != "cccccccc-cccc-4ccc-8ccc-cccccccccccc" ||
		result.State != "committed" || result.SpeedMbps != 0.1 {
		t.Fatalf("unexpected committed result: %+v", result)
	}
	if result.AppliedDevices == nil || *result.AppliedDevices != 1 {
		t.Fatalf("applied device count = %v, want 1", result.AppliedDevices)
	}
	if entry.Limits.DownloadKbps != 100 || entry.Limits.UploadKbps != 100 {
		t.Fatalf("daemon did not apply 0.1 Mbps to the bound account: %+v", entry.Limits)
	}
}
