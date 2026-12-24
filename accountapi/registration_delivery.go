package accountapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// RegistrationDeliveryCipher protects the bearer token while it waits in a
// durable email outbox. The database must store only the returned ciphertext;
// the encryption key belongs in the deployment secret manager.
type RegistrationDeliveryCipher struct {
	aead cipher.AEAD
}

func NewRegistrationDeliveryCipher(encodedKey string) (*RegistrationDeliveryCipher, error) {
	encodedKey = strings.TrimSpace(encodedKey)
	if encodedKey == "" {
		return nil, errors.New("registration delivery encryption key is not configured")
	}
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("registration delivery encryption key must be base64-encoded 32-byte data")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("initialize registration delivery cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize registration delivery authentication: %w", err)
	}
	return &RegistrationDeliveryCipher{aead: aead}, nil
}

// Seal binds ciphertext to a registration ID and normalized email address.
// Moving a ciphertext to another outbox row or changing its recipient makes
// authentication fail. The caller must not log plaintext or ciphertext.
func (c *RegistrationDeliveryCipher) Seal(registrationID, normalizedEmail, token string) ([]byte, error) {
	if c == nil || c.aead == nil {
		return nil, errors.New("registration delivery cipher is unavailable")
	}
	if strings.TrimSpace(registrationID) == "" || strings.TrimSpace(normalizedEmail) == "" || token == "" || len(token) > 128 {
		return nil, errors.New("invalid registration delivery data")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate registration delivery nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(token), registrationDeliveryAAD(registrationID, normalizedEmail))
	return sealed, nil
}

// Open decrypts one pending delivery. Callers must delete or complete the
// outbox record only after SMTP reports successful message acceptance.
func (c *RegistrationDeliveryCipher) Open(registrationID, normalizedEmail string, ciphertext []byte) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("registration delivery cipher is unavailable")
	}
	if strings.TrimSpace(registrationID) == "" || strings.TrimSpace(normalizedEmail) == "" || len(ciphertext) <= c.aead.NonceSize() {
		return "", errors.New("invalid registration delivery ciphertext")
	}
	nonce, sealed := ciphertext[:c.aead.NonceSize()], ciphertext[c.aead.NonceSize():]
	plaintext, err := c.aead.Open(nil, nonce, sealed, registrationDeliveryAAD(registrationID, normalizedEmail))
	if err != nil {
		return "", errors.New("registration delivery ciphertext authentication failed")
	}
	if len(plaintext) == 0 || len(plaintext) > 128 {
		return "", errors.New("invalid registration delivery token")
	}
	return string(plaintext), nil
}

func registrationDeliveryAAD(registrationID, normalizedEmail string) []byte {
	return []byte("alexhost31-registration-email-v1\x00" + registrationID + "\x00" + normalizedEmail)
}
