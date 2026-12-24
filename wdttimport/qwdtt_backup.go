package wdttimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

const (
	qwdttBackupMaxBytes = 8 << 20
	QWDTTBackupMaxRequestBytes = qwdttBackupMaxBytes + (64 << 10)
	qwdttBackupMaxClients = 10000
	qwdttBackupSourceVersion = "qwdtt-passwords-json"
)

type qwdttBackupDocument struct {
	Passwords map[string]json.RawMessage `json:"passwords"`
}

type qwdttBackupPassword struct {
	Label string `json:"label"`
	DeviceID string `json:"device_id"`
	DeviceIDs []string `json:"device_ids"`
	MaxDevices int `json:"max_devices"`
	ExpiresAt int64 `json:"expires_at"`
	DownBytes int64 `json:"down_bytes"`
	UpBytes int64 `json:"up_bytes"`
	VkHash string `json:"vk_hash"`
	Ports string `json:"ports"`
	IsDeactivated bool `json:"is_deactivated"`
}

// ParseQWDTTBackup reads only the passwords map from a qWDTT passwords.json
// backup. The devices map (including WireGuard private keys) is never decoded.
func ParseQWDTTBackup(raw []byte) ([]User, error) {
	if len(raw) == 0 || len(raw) > qwdttBackupMaxBytes {
		return nil, errors.New("qWDTT backup is empty or exceeds the size limit")
	}
	var document qwdttBackupDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, errors.New("qWDTT backup is not valid JSON")
	}
	if document.Passwords == nil {
		return nil, errors.New("qWDTT backup does not contain a passwords object")
	}
	if len(document.Passwords) > qwdttBackupMaxClients {
		return nil, fmt.Errorf("qWDTT backup contains more than %d client records", qwdttBackupMaxClients)
	}
	keys := make([]string, 0, len(document.Passwords))
	for key := range document.Passwords {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	users := make([]User, 0, len(keys))
	for _, key := range keys {
		rawEntry := document.Passwords[key]
		user := User{
			PasswordKey: key,
			SourceSystem: "qwdtt",
			SourceVersion: qwdttBackupSourceVersion,
			MaxDevices: -1,
			ExpiresAt: -1,
			DownBytes: -1,
			UpBytes: -1,
		}
		if len(rawEntry) == 0 || string(rawEntry) == "null" {
			users = append(users, user)
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(rawEntry, &fields); err != nil || fields == nil {
			users = append(users, user)
			continue
		}
		for field := range fields {
			switch field {
			case "label", "device_id", "device_ids", "max_devices", "expires_at", "down_bytes", "up_bytes", "vk_hash", "ports", "is_deactivated":
			default:
				return nil, errors.New("qWDTT client record contains an unsupported field")
			}
		}
		var entry qwdttBackupPassword
		if err := json.Unmarshal(rawEntry, &entry); err != nil {
			users = append(users, user)
			continue
		}
		if value, ok := fields["max_devices"]; ok && !isJSONNull(value) && json.Unmarshal(value, &entry.MaxDevices) == nil {
			user.MaxDevices = entry.MaxDevices
			if user.MaxDevices == 0 {
				user.MaxDevices = 1 // qWDTT legacy semantics: zero means one device.
			}
		}
		if value, ok := fields["expires_at"]; ok && !isJSONNull(value) {
			if json.Unmarshal(value, &entry.ExpiresAt) == nil && entry.ExpiresAt >= 0 {
				user.ExpiresAt = entry.ExpiresAt
				if entry.ExpiresAt == 0 {
					user.ExpiresLabel = "бессрочно"
				}
			}
		}
		if value, ok := fields["down_bytes"]; ok && !isJSONNull(value) {
			if json.Unmarshal(value, &entry.DownBytes) == nil && entry.DownBytes >= 0 {
				user.DownBytes = entry.DownBytes
			}
		}
		if value, ok := fields["up_bytes"]; ok && !isJSONNull(value) {
			if json.Unmarshal(value, &entry.UpBytes) == nil && entry.UpBytes >= 0 {
				user.UpBytes = entry.UpBytes
			}
		}
		activeKnown := true // qWDTT omits is_deactivated when the value is false.
		if value, ok := fields["is_deactivated"]; ok {
			if isJSONNull(value) || json.Unmarshal(value, &entry.IsDeactivated) != nil {
				activeKnown = false
			}
		}
		if value, ok := fields["device_ids"]; ok && string(value) != "null" {
			if json.Unmarshal(value, &entry.DeviceIDs) != nil {
				user.MaxDevices = -1
			}
		}
		user.Comment = entry.Label
		user.DeviceIDs = uniqueIDs(entry.DeviceIDs)
		if len(user.DeviceIDs) == 0 && entry.DeviceID == "multi" {
			user.MaxDevices = -1 // Legacy marker means multiple bindings, but their count is unavailable.
		} else if len(user.DeviceIDs) == 0 && entry.DeviceID != "" {
			user.DeviceIDs = []string{entry.DeviceID}
		}
		user.DevicesBound = len(user.DeviceIDs)
		if activeKnown {
			active := !entry.IsDeactivated
			user.Active = &active
		}
		user.SourceVkHash = entry.VkHash
		user.SourcePorts = entry.Ports
		users = append(users, user)
	}
	return users, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
