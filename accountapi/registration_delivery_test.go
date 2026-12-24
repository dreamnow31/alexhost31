package accountapi

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func testRegistrationDeliveryCipher(t *testing.T) *RegistrationDeliveryCipher {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cipher, err := NewRegistrationDeliveryCipher(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func TestRegistrationDeliveryCipherRoundTrip(t *testing.T) {
	cipher := testRegistrationDeliveryCipher(t)
	const id = "registration-123"
	const email = "user@example.com"
	const token = "high-entropy-verification-token"

	sealed, err := cipher.Seal(id, email, token)
	if err != nil {
		t.Fatal(err)
	}
	if string(sealed) == token {
		t.Fatal("ciphertext unexpectedly contains plaintext token")
	}
	opened, err := cipher.Open(id, email, sealed)
	if err != nil {
		t.Fatal(err)
	}
	if opened != token {
		t.Fatalf("Open() = %q, want original token", opened)
	}
}

func TestRegistrationDeliveryCipherBindsAssociatedData(t *testing.T) {
	cipher := testRegistrationDeliveryCipher(t)
	sealed, err := cipher.Seal("registration-123", "user@example.com", "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, email string
	}{
		{"registration-456", "user@example.com"},
		{"registration-123", "other@example.com"},
	} {
		if _, err := cipher.Open(tc.id, tc.email, sealed); err == nil {
			t.Fatalf("Open(%q, %q) unexpectedly accepted ciphertext", tc.id, tc.email)
		}
	}
}

func TestRegistrationDeliveryCipherRejectsTampering(t *testing.T) {
	cipher := testRegistrationDeliveryCipher(t)
	sealed, err := cipher.Seal("registration-123", "user@example.com", "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	sealed[len(sealed)-1] ^= 0x80
	if _, err := cipher.Open("registration-123", "user@example.com", sealed); err == nil {
		t.Fatal("Open() unexpectedly accepted tampered ciphertext")
	}
}

func TestNewRegistrationDeliveryCipherRequires32ByteKey(t *testing.T) {
	if _, err := NewRegistrationDeliveryCipher(""); err == nil {
		t.Fatal("empty key unexpectedly accepted")
	}
	if _, err := NewRegistrationDeliveryCipher(base64.StdEncoding.EncodeToString([]byte("too-short"))); err == nil {
		t.Fatal("short key unexpectedly accepted")
	}
	if _, err := NewRegistrationDeliveryCipher("not-base64"); err == nil {
		t.Fatal("malformed key unexpectedly accepted")
	}
}
