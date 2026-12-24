package main

import "testing"

func TestLocalProvisioningStatusIsBoundToAccountAndDevice(t *testing.T) {
	entry, _, dir := limitsTestDB(t)
	entry.AccountID = "account-123"
	entry.DeviceID = "device-123"

	prepare := provisioningSpeedRequest(localProvisioningPrepare, 0.1)
	digest := provisioningRequestDigest(t, prepare)
	if _, err := executeLocalProvisioningRequest(dir, prepare, digest); err != nil {
		t.Fatal(err)
	}

	status := prepare
	status.Action = localProvisioningStatus
	status.SpeedMbps = nil

	for _, identity := range []struct {
		name      string
		accountID string
		deviceID  string
	}{
		{name: "different account", accountID: "account-999", deviceID: "device-123"},
		{name: "different device", accountID: "account-123", deviceID: "device-999"},
	} {
		t.Run(identity.name, func(t *testing.T) {
			request := status
			request.AccountID = identity.accountID
			request.DeviceID = identity.deviceID
			if _, err := executeLocalProvisioningRequest(dir, request, provisioningRequestDigest(t, request)); err == nil {
				t.Fatal("status disclosed an operation to a different account or device")
			}
		})
	}

	response, err := executeLocalProvisioningRequest(dir, status, provisioningRequestDigest(t, status))
	if err != nil {
		t.Fatal(err)
	}
	if response.State != string(ProvisioningOperationPrepared) {
		t.Fatalf("authorized status response = %+v", response)
	}
}
