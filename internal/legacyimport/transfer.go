package legacyimport

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

const (
	MaxTransferDocumentBytes = 24_000_000
	maxTransferPlaintextBytes = 16_000_000
	maxBackupDatabaseBytes = 5_000_000
	maxBackupWGKeysBytes = 4096
	maxBackupOutboundBytes = 2 << 20
	maxBackupPolicyBytes = 65_536
)

var backupHostLabel = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// transferEnvelope is the authenticated TARVIS transfer wrapper. The metadata
// is not covered by GCM, so every field is validated before it is trusted.
type transferEnvelope struct {
	Format        string `json:"format"`
	Version       int    `json:"version"`
	Kind          string `json:"kind"`
	KDF           string `json:"kdf"`
	Iterations    int    `json:"iterations"`
	Salt          string `json:"salt"`
	IV            string `json:"iv"`
	Data          string `json:"data"`
	CreatedAt     int64  `json:"createdAt"`
	SourceVersion string `json:"sourceVersion"`
}

type serverBackupDocument struct {
	Format                 string `json:"format"`
	Version                int    `json:"version"`
	CreatedAt              string `json:"created_at"`
	SourceHost              string `json:"source_host"`
	PasswordCount          int    `json:"password_count"`
	DeviceCount            int    `json:"device_count"`
	OwnerProfileSource     string `json:"owner_profile_source"`
	PasswordsJSONB64       string `json:"passwords_json_b64"`
	PasswordsJSONSHA256    string `json:"passwords_json_sha256"`
	WGKeysDatB64           string `json:"wg_keys_dat_b64"`
	WGKeysDatSHA256        string `json:"wg_keys_dat_sha256"`
	OutboundProfileEnvB64  string `json:"outbound_profile_env_b64"`
	OutboundProfileEnvHash string `json:"outbound_profile_env_sha256"`
	BackupPolicyJSONB64    string `json:"backup_policy_json_b64"`
	BackupPolicyJSONSHA256 string `json:"backup_policy_json_sha256"`
}

// IsEncryptedServerBackup identifies the encrypted TARVIS server-backup wrapper
// without attempting decryption.
func IsEncryptedServerBackup(data []byte) bool {
	if len(data) == 0 || len(data) > MaxTransferDocumentBytes {
		return false
	}
	var envelope transferEnvelope
	if json.Unmarshal(data, &envelope) != nil {
		return false
	}
	return envelope.Format == "wdtt-plus-transfer" && envelope.Kind == "server-backup"
}

// DecryptServerBackup authenticates and validates a TARVIS .wdtt server backup,
// then returns only the legacy passwords.json bytes. It never returns the
// decrypted wrapper, WireGuard keys, outbound profile, or backup policy.
func DecryptServerBackup(document, password []byte) ([]byte, error) {
	if len(document) == 0 || len(document) > MaxTransferDocumentBytes || len(password) == 0 {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	var envelope transferEnvelope
	if err := json.Unmarshal(document, &envelope); err != nil {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	if envelope.Format != "wdtt-plus-transfer" || envelope.Version != 1 ||
		envelope.Kind != "server-backup" || envelope.KDF != "PBKDF2-HMAC-SHA256" ||
		envelope.Iterations < 100_000 || envelope.Iterations > 1_000_000 ||
		len(envelope.Data) == 0 || len(envelope.Data) > MaxTransferDocumentBytes {
		return nil, errors.New("invalid TARVIS backup or password")
	}

	salt, err := base64.StdEncoding.DecodeString(envelope.Salt)
	if err != nil || len(salt) != 16 || base64.StdEncoding.EncodeToString(salt) != envelope.Salt {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	nonce, err := base64.StdEncoding.DecodeString(envelope.IV)
	if err != nil || len(nonce) != 12 || base64.StdEncoding.EncodeToString(nonce) != envelope.IV {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(envelope.Data)
	if err != nil || len(ciphertext) < 16 || len(ciphertext) > MaxTransferDocumentBytes {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	defer zeroBytes(ciphertext)

	key := pbkdf2.Key(password, salt, envelope.Iterations, 32, sha256.New)
	defer zeroBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	compressed, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	defer zeroBytes(compressed)

	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, errors.New("invalid TARVIS backup or password")
	}
	plain, readErr := io.ReadAll(io.LimitReader(reader, maxTransferPlaintextBytes+1))
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil || len(plain) == 0 || len(plain) > maxTransferPlaintextBytes {
		zeroBytes(plain)
		return nil, errors.New("invalid TARVIS backup or password")
	}
	defer zeroBytes(plain)

	var backup serverBackupDocument
	if err := json.Unmarshal(plain, &backup); err != nil {
		return nil, errors.New("unsupported TARVIS server-backup payload")
	}
	if err := validateServerBackup(&backup); err != nil {
		return nil, err
	}

	database, err := decodeBackupFile(backup.PasswordsJSONB64, backup.PasswordsJSONSHA256, maxBackupDatabaseBytes, true, false)
	if err != nil {
		return nil, errors.New("TARVIS backup database failed integrity validation")
	}
	if err := validateBackupDatabaseCounts(database, backup.PasswordCount, backup.DeviceCount); err != nil {
		zeroBytes(database)
		return nil, errors.New("TARVIS backup database counts do not match its manifest")
	}
	return database, nil
}

func validateServerBackup(backup *serverBackupDocument) error {
	if backup.Format != "wdtt-server-backup" || backup.Version < 2 || backup.Version > 4 ||
		backup.PasswordCount < 0 || backup.PasswordCount > 500 ||
		backup.DeviceCount < 0 || backup.DeviceCount > 2048 ||
		backup.OwnerProfileSource != "" && backup.OwnerProfileSource != "server" {
		return errors.New("unsupported TARVIS server-backup payload")
	}
	if _, err := time.Parse(time.RFC3339, backup.CreatedAt); err != nil {
		return errors.New("TARVIS backup timestamp is invalid")
	}
	if !validBackupHost(backup.SourceHost) {
		return errors.New("TARVIS backup source host is invalid")
	}

	wgKeys, err := decodeBackupFile(backup.WGKeysDatB64, backup.WGKeysDatSHA256, maxBackupWGKeysBytes, true, false)
	if err != nil {
		return errors.New("TARVIS backup WireGuard-key file failed integrity validation")
	}
	defer zeroBytes(wgKeys)
	if err := validateBackupWGKeys(wgKeys); err != nil {
		return errors.New("TARVIS backup WireGuard-key file is invalid")
	}

	if backup.Version >= 3 {
		policy, err := decodeBackupFile(backup.BackupPolicyJSONB64, backup.BackupPolicyJSONSHA256, maxBackupPolicyBytes, true, false)
		if err != nil {
			return errors.New("TARVIS backup policy failed integrity validation")
		}
		defer zeroBytes(policy)
		if !json.Valid(policy) {
			return errors.New("TARVIS backup policy is invalid")
		}
	} else if backup.BackupPolicyJSONB64 != "" {
		policy, err := decodeBackupFile(backup.BackupPolicyJSONB64, backup.BackupPolicyJSONSHA256, maxBackupPolicyBytes, true, false)
		if err != nil || !json.Valid(policy) {
			zeroBytes(policy)
			return errors.New("TARVIS backup policy is invalid")
		}
		zeroBytes(policy)
	}

	if backup.OutboundProfileEnvB64 != "" {
		outbound, err := decodeBackupFile(backup.OutboundProfileEnvB64, backup.OutboundProfileEnvHash, maxBackupOutboundBytes, true, backup.Version == 2)
		if err != nil {
			return errors.New("TARVIS outbound-profile file failed integrity validation")
		}
		defer zeroBytes(outbound)
		if err := validateOutboundProfile(outbound); err != nil {
			return errors.New("TARVIS outbound-profile file is invalid")
		}
	}
	return nil
}

func decodeBackupFile(encoded, expectedHash string, maxBytes int, required, allowMissingHash bool) ([]byte, error) {
	if encoded == "" {
		if required {
			return nil, errors.New("required backup file is missing")
		}
		return nil, nil
	}
	if len(encoded) > 4*((maxBytes+2)/3) {
		return nil, errors.New("backup file exceeds size limit")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > maxBytes || base64.StdEncoding.EncodeToString(data) != encoded {
		zeroBytes(data)
		return nil, errors.New("backup file encoding is invalid")
	}
	if expectedHash == "" && allowMissingHash {
		return data, nil
	}
	if len(expectedHash) != 64 {
		zeroBytes(data)
		return nil, errors.New("backup file hash is missing")
	}
	expected, err := hex.DecodeString(expectedHash)
	if err != nil || len(expected) != sha256.Size {
		zeroBytes(data)
		return nil, errors.New("backup file hash is invalid")
	}
	actual := sha256.Sum256(data)
	if !bytes.Equal(actual[:], expected) {
		zeroBytes(data)
		return nil, errors.New("backup file hash does not match")
	}
	return data, nil
}

func validateBackupDatabaseCounts(data []byte, expectedClients, expectedDevices int) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return errors.New("invalid database JSON")
	}
	var passwords map[string]json.RawMessage
	if err := json.Unmarshal(root["passwords"], &passwords); err != nil || passwords == nil || len(passwords) != expectedClients {
		return errors.New("client count does not match backup manifest")
	}
	deviceIDs := make(map[string]struct{})
	for _, raw := range passwords {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return errors.New("invalid client record")
		}
		var currentID string
		_ = json.Unmarshal(fields["device_id"], &currentID)
		if id := strings.TrimSpace(currentID); id != "" {
			deviceIDs[id] = struct{}{}
		}
		var history []map[string]json.RawMessage
		if rawHistory := fields["bind_history"]; len(rawHistory) > 0 && string(rawHistory) != "null" {
			if err := json.Unmarshal(rawHistory, &history); err != nil {
				return errors.New("invalid client binding history")
			}
			for _, entry := range history {
				var id, status string
				var boundAt int64
				_ = json.Unmarshal(entry["device_id"], &id)
				_ = json.Unmarshal(entry["status"], &status)
				_ = json.Unmarshal(entry["bound_at"], &boundAt)
				id = strings.TrimSpace(id)
				if id != "" && status != "denied_mismatch" && (boundAt > 0 || status == "active" || status == "unbound") {
					deviceIDs[id] = struct{}{}
				}
			}
		}
	}
	if len(deviceIDs) != expectedDevices {
		return errors.New("device count does not match backup manifest")
	}
	return nil
}

func validateBackupWGKeys(data []byte) error {
	lines := strings.Fields(string(data))
	if len(lines) != 4 {
		return errors.New("expected four WireGuard key lines")
	}
	for _, line := range lines {
		key, err := base64.StdEncoding.DecodeString(line)
		if err != nil || len(key) != 32 {
			zeroBytes(key)
			return errors.New("invalid WireGuard key")
		}
		zeroBytes(key)
	}
	return nil
}

func validateOutboundProfile(data []byte) error {
	if bytes.IndexByte(data, 0) >= 0 {
		return errors.New("NUL byte in outbound profile")
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok || len(key) == 0 || len(key) > 64 {
			return errors.New("invalid outbound profile line")
		}
		for index, char := range key {
			valid := char >= 'A' && char <= 'Z'
			if index > 0 {
				valid = valid || char >= '0' && char <= '9' || char == '_'
			}
			if !valid {
				return errors.New("invalid outbound profile key")
			}
		}
	}
	return nil
}

func validBackupHost(host string) bool {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "/\\\x00\r\n\t ") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if !backupHostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func zeroBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

