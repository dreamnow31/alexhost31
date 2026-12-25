package main

import (
	"bytes"
	"golang.org/x/crypto/curve25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
)

// validateProvisioningRecoveryState is a read-only startup gate. It never
// deletes reservations or changes WireGuard state. If a durable prepared
// operation cannot be reconciled exactly with the protected device database,
// startup fails closed so an operator can investigate without losing keys.
func validateProvisioningRecoveryState(database *Database) error {
	if database == nil {
		return errors.New("provisioning recovery database is not initialized")
	}
	if len(database.ProvisioningOperations) == 0 {
		return nil
	}

	preparedIPs := make(map[string]string)
	preparedDevices := make(map[string]string)
	preparedKeys := make(map[string]string)
	ownerDevices := adminDeviceIDSet(database)

	for mapID, operation := range database.ProvisioningOperations {
		if mapID == "" || mapID != operation.OperationID {
			return fmt.Errorf("provisioning journal key does not match operation ID")
		}
		if operation.CreatedAt <= 0 || operation.UpdatedAt < operation.CreatedAt {
			return fmt.Errorf("provisioning operation %q has invalid timestamps", operation.OperationID)
		}
		request := ProvisioningOperationRequest{
			OperationID: operation.OperationID,
			AccountID: operation.AccountID,
			DeviceID: operation.DeviceID,
			RequestDigest: operation.RequestDigest,
			ReservedIP: operation.ReservedIP,
			DevicePublicKey: operation.DevicePublicKey,
		}
		if err := validateProvisioningOperationRequest(request); err != nil {
			return fmt.Errorf("provisioning operation %q has invalid journal metadata: %w", operation.OperationID, err)
		}

		switch operation.State {
		case ProvisioningOperationAborted:
			continue
		case ProvisioningOperationPrepared:
			// A prepared reservation must be isolated from every active
			// access/owner binding and must have one exact device record.
		default:
			return fmt.Errorf("provisioning operation %q is in unsupported recovery state %q", operation.OperationID, operation.State)
		}

		device := database.Devices[operation.DeviceID]
		if device == nil || device.DeviceID != operation.DeviceID ||
			device.IP != operation.ReservedIP || device.PubKey != operation.DevicePublicKey ||
			device.PrivKey == "" {
			return fmt.Errorf("provisioning operation %q reservation does not match its device record", operation.OperationID)
		}
		if ip := net.ParseIP(device.IP).To4(); ip == nil || ip[0] != 10 || ip[1] != 66 || ip[2] != 66 || ip[3] < 2 || ip[3] > 250 {
			return fmt.Errorf("provisioning operation %q has an address outside the managed pool", operation.OperationID)
		}
		privateKey, err := base64.StdEncoding.DecodeString(device.PrivKey)
		if err != nil || len(privateKey) != 32 {
			return fmt.Errorf("provisioning operation %q has an invalid private key record", operation.OperationID)
		}
		publicKey, err := base64.StdEncoding.DecodeString(device.PubKey)
		if err != nil || len(publicKey) != 32 {
			return fmt.Errorf("provisioning operation %q has an invalid public key record", operation.OperationID)
		}
		derivedPublicKey, err := curve25519.X25519(privateKey, curve25519.Basepoint)
		if err != nil || !bytes.Equal(derivedPublicKey, publicKey) {
			return fmt.Errorf("provisioning operation %q has a mismatched WireGuard key pair", operation.OperationID)
		}
		if _, exists := ownerDevices[operation.DeviceID]; exists {
			return fmt.Errorf("provisioning operation %q conflicts with an owner device binding", operation.OperationID)
		}
		for _, access := range database.Passwords {
			if access != nil && access.DeviceID == operation.DeviceID {
				return fmt.Errorf("provisioning operation %q conflicts with an access binding", operation.OperationID)
			}
		}
		if previous, exists := preparedIPs[operation.ReservedIP]; exists {
			return fmt.Errorf("provisioning operations %q and %q reserve the same address", previous, operation.OperationID)
		}
		if previous, exists := preparedDevices[operation.DeviceID]; exists {
			return fmt.Errorf("provisioning operations %q and %q reserve the same device", previous, operation.OperationID)
		}
		if previous, exists := preparedKeys[operation.DevicePublicKey]; exists {
			return fmt.Errorf("provisioning operations %q and %q reuse the same public key", previous, operation.OperationID)
		}
		for otherID, other := range database.Devices {
			if otherID == operation.DeviceID || other == nil {
				continue
			}
			if other.DeviceID == operation.DeviceID {
				return fmt.Errorf("provisioning operation %q device ID is already assigned to device record %q", operation.OperationID, otherID)
			}
			if other.IP == operation.ReservedIP {
				return fmt.Errorf("provisioning operation %q address is already assigned to device %q", operation.OperationID, otherID)
			}
			if other.PubKey == operation.DevicePublicKey {
				return fmt.Errorf("provisioning operation %q public key is already assigned to device %q", operation.OperationID, otherID)
			}
		}
		preparedIPs[operation.ReservedIP] = operation.OperationID
		preparedDevices[operation.DeviceID] = operation.OperationID
		preparedKeys[operation.DevicePublicKey] = operation.OperationID
	}
	return nil
}
