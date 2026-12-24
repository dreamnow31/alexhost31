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
	"strings"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

func makeEncryptedServerBackup(t *testing.T, password, database []byte) []byte {
	t.Helper()
	backupFile := func(value []byte) (string, string) {
		sum := sha256.Sum256(value)
		return base64.StdEncoding.EncodeToString(value), hex.EncodeToString(sum[:])
	}
	var wgKeys strings.Builder
	for index := 0; index < 4; index++ {
		if index > 0 {
			wgKeys.WriteByte('\n')
		}
		wgKeys.WriteString(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{byte(index + 1)}, 32)))
	}
	wgB64, wgHash := backupFile([]byte(wgKeys.String()))
	policyB64, policyHash := backupFile([]byte("{\"enabled\":true,\"interval_hours\":24,\"retention_count\":14}"))
	dbB64, dbHash := backupFile(database)
	payload, err := json.Marshal(map[string]any{
		"format": "wdtt-server-backup", "version": 4,
		"created_at": "2026-12-23T07:05:46Z", "source_host": "vpn.example.org",
		"password_count": 1, "device_count": 1, "owner_profile_source": "server",
		"passwords_json_b64": dbB64, "passwords_json_sha256": dbHash,
		"wg_keys_dat_b64": wgB64, "wg_keys_dat_sha256": wgHash,
		"backup_policy_json_b64": policyB64, "backup_policy_json_sha256": policyHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	gzipWriter := gzip.NewWriter(&compressed)
	if _, err := gzipWriter.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	salt := bytes.Repeat([]byte{0x31}, 16)
	nonce := bytes.Repeat([]byte{0x72}, 12)
	key := pbkdf2.Key(password, salt, 100_000, 32, sha256.New)
	defer zeroBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext := gcm.Seal(nil, nonce, compressed.Bytes(), nil)
	envelope, err := json.Marshal(transferEnvelope{
		Format: "wdtt-plus-transfer", Version: 1, Kind: "server-backup",
		KDF: "PBKDF2-HMAC-SHA256", Iterations: 100_000,
		Salt: base64.StdEncoding.EncodeToString(salt),
		IV: base64.StdEncoding.EncodeToString(nonce),
		Data: base64.StdEncoding.EncodeToString(ciphertext),
		CreatedAt: 1798009586829, SourceVersion: "Windows",
	})
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestDecryptServerBackupReturnsOnlyVerifiedDatabase(t *testing.T) {
	password := []byte("local-test-password")
	encrypted := makeEncryptedServerBackup(t, password, []byte(fixture))
	if !IsEncryptedServerBackup(encrypted) {
		t.Fatal("encrypted TARVIS server backup was not identified")
	}
	database, err := DecryptServerBackup(encrypted, password)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(database)
	if !bytes.Equal(database, []byte(fixture)) {
		t.Fatal("decrypted database differs from the original database")
	}
	preview, err := BuildPreview(database, Options{SourceID: "tarvis-test", IdentityKey: bytes.Repeat([]byte("k"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Summary.TotalClients != 1 || preview.Summary.BoundDevices != 1 {
		t.Fatalf("unexpected preview summary: %+v", preview.Summary)
	}
}

func TestDecryptServerBackupRejectsWrongPasswordAndTampering(t *testing.T) {
	password := []byte("local-test-password")
	encrypted := makeEncryptedServerBackup(t, password, []byte(fixture))
	if _, err := DecryptServerBackup(encrypted, []byte("wrong-password")); err == nil {
		t.Fatal("wrong password must fail authentication")
	}
	var envelope map[string]any
	if err := json.Unmarshal(encrypted, &envelope); err != nil {
		t.Fatal(err)
	}
	data, _ := base64.StdEncoding.DecodeString(envelope["data"].(string))
	data[len(data)-1] ^= 0x01
	envelope["data"] = base64.StdEncoding.EncodeToString(data)
	tampered, _ := json.Marshal(envelope)
	if _, err := DecryptServerBackup(tampered, password); err == nil {
		t.Fatal("tampered ciphertext must fail authentication")
	}
}

func TestDecryptServerBackupRejectsInvalidEnvelopeParameters(t *testing.T) {
	password := []byte("local-test-password")
	encrypted := makeEncryptedServerBackup(t, password, []byte(fixture))
	cases := []struct {
		name string
		change func(map[string]any)
	}{
		{"wrong format", func(v map[string]any) { v["format"] = "other" }},
		{"wrong kind", func(v map[string]any) { v["kind"] = "admin-settings" }},
		{"wrong KDF", func(v map[string]any) { v["kdf"] = "other" }},
		{"too few iterations", func(v map[string]any) { v["iterations"] = float64(99_999) }},
		{"too many iterations", func(v map[string]any) { v["iterations"] = float64(1_000_001) }},
		{"short salt", func(v map[string]any) { v["salt"] = base64.StdEncoding.EncodeToString([]byte("short")) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var value map[string]any
			if err := json.Unmarshal(encrypted, &value); err != nil {
				t.Fatal(err)
			}
			test.change(value)
			encoded, _ := json.Marshal(value)
			if _, err := DecryptServerBackup(encoded, password); err == nil {
				t.Fatal("invalid envelope must be rejected")
			}
		})
	}
}

func TestDecryptServerBackupRejectsInvalidPayloadAndFileHash(t *testing.T) {
	password := []byte("local-test-password")
	encrypted := makeEncryptedServerBackup(t, password, []byte(fixture))
	var envelope transferEnvelope
	if err := json.Unmarshal(encrypted, &envelope); err != nil {
		t.Fatal(err)
	}
	salt, _ := base64.StdEncoding.DecodeString(envelope.Salt)
	nonce, _ := base64.StdEncoding.DecodeString(envelope.IV)
	key := pbkdf2.Key(password, salt, envelope.Iterations, 32, sha256.New)
	defer zeroBytes(key)
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	ciphertext, _ := base64.StdEncoding.DecodeString(envelope.Data)
	compressed, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(compressed)
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	plain := new(bytes.Buffer)
	if _, err := plain.ReadFrom(reader); err != nil {
		t.Fatal(err)
	}
	_ = reader.Close()
	var payload map[string]any
	if err := json.Unmarshal(plain.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	payload["passwords_json_sha256"] = strings.Repeat("0", 64)
	changedPlain, _ := json.Marshal(payload)
	var changedCompressed bytes.Buffer
	writer := gzip.NewWriter(&changedCompressed)
	_, _ = writer.Write(changedPlain)
	_ = writer.Close()
	changedCipher := gcm.Seal(nil, nonce, changedCompressed.Bytes(), nil)
	envelope.Data = base64.StdEncoding.EncodeToString(changedCipher)
	changedEnvelope, _ := json.Marshal(envelope)
	if _, err := DecryptServerBackup(changedEnvelope, password); err == nil {
		t.Fatal("invalid embedded file hash must be rejected")
	}
}

func TestDecryptServerBackupEnforcesDecompressedSizeLimit(t *testing.T) {
	password := []byte("local-test-password")
	large := bytes.Repeat([]byte("x"), maxTransferPlaintextBytes+1)
	encrypted := makeEncryptedServerBackup(t, password, large)
	if _, err := DecryptServerBackup(encrypted, password); err == nil {
		t.Fatal("oversized decompressed payload must be rejected")
	}
}
