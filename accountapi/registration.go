package accountapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const pendingRegistrationTTL = time.Hour

var ErrRegistrationUnavailable = errors.New("registration is unavailable or the verification link is invalid")

// CreatePendingRegistration is a legacy low-level helper that returns the
// plaintext verification token to its caller. Production HTTP registration
// must use CreatePendingRegistrationForDelivery so token delivery is encrypted
// in the transactional outbox. Callers must never persist or log this token.
// Deprecated: use CreatePendingRegistrationForDelivery.
func (s *PostgresStore) CreatePendingRegistration(ctx context.Context, email, username, password string) (string, error) {
	_, token, err := s.createPendingRegistration(ctx, email, username, password, nil)
	return token, err
}

// CreatePendingRegistrationForDelivery creates the pending account and its
// encrypted email task in one transaction. The bearer token never leaves this
// method in plaintext; only the outbox worker can decrypt it.
func (s *PostgresStore) CreatePendingRegistrationForDelivery(ctx context.Context, email, username, password string, deliveryCipher *RegistrationDeliveryCipher) (string, error) {
	if deliveryCipher == nil {
		return "", errors.New("registration delivery encryption is unavailable")
	}
	registrationID, _, err := s.createPendingRegistration(ctx, email, username, password, deliveryCipher)
	return registrationID, err
}

func (s *PostgresStore) createPendingRegistration(ctx context.Context, email, username, password string, deliveryCipher *RegistrationDeliveryCipher) (string, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return "", "", errors.New("a valid email address is required")
	}
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) {
		return "", "", errors.New("username must be 3-64 characters and contain only letters, digits, dot, underscore, @, + or hyphen")
	}
	if len(password) < 12 || len(password) > 72 {
		return "", "", errors.New("password must contain 12-72 bytes")
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", "", fmt.Errorf("hash pending account password: %w", err)
	}
	token, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	tokenHash := sha256.Sum256([]byte(token))
	id, err := newUUID()
	if err != nil {
		return "", "", err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", fmt.Errorf("begin pending registration: %w", err)
	}
	defer tx.Rollback()

	// Serialize attempts for the same address. This avoids races between two
	// concurrent registrations before the unique constraints are evaluated.
	var lockAcquired int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM pg_advisory_xact_lock(hashtextextended($1, 4815162342))`, email).Scan(&lockAcquired); err != nil {
		return "", "", fmt.Errorf("lock registration email: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM pending_account_registrations WHERE expires_at <= now()`); err != nil {
		return "", "", fmt.Errorf("clean expired registrations: %w", err)
	}
	var exists bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM accounts WHERE email_normalized=$1 OR username_normalized=$2
	)`, email, username).Scan(&exists)
	if err != nil {
		return "", "", fmt.Errorf("check existing account: %w", err)
	}
	if exists {
		return "", "", ErrRegistrationUnavailable
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO pending_account_registrations
		(id,email_normalized,username,username_normalized,password_hash,verification_token_hash,expires_at)
		VALUES($1::uuid,$2,$3,$4,$5,$6,$7)
		ON CONFLICT DO NOTHING`,
		id, email, username, username, string(passwordHash), tokenHash[:], time.Now().UTC().Add(pendingRegistrationTTL))
	if err != nil {
		return "", "", fmt.Errorf("save pending registration: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return "", "", fmt.Errorf("check pending registration insert: %w", err)
	}
	if inserted != 1 {
		// Never replace a live pending token or password hash on a repeated
		// request. A dedicated, rate-limited resend flow must rotate tokens.
		return "", "", ErrRegistrationUnavailable
	}
	if deliveryCipher != nil {
		ciphertext, sealErr := deliveryCipher.Seal(id, email, token)
		if sealErr != nil {
			return "", "", fmt.Errorf("encrypt registration delivery token: %w", sealErr)
		}
		outboxID, idErr := newUUID()
		if idErr != nil {
			return "", "", idErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO registration_email_outbox
			(id,registration_id,encrypted_token,key_version,max_attempts)
			VALUES($1::uuid,$2::uuid,$3,1,8)`, outboxID, id, ciphertext); err != nil {
			return "", "", fmt.Errorf("enqueue registration email: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return "", "", fmt.Errorf("commit pending registration: %w", err)
	}
	return id, token, nil
}

// CompletePendingRegistration atomically consumes a live, single-use token
// and creates an active account without issuing a subscription or VPN access.
func (s *PostgresStore) CompletePendingRegistration(ctx context.Context, token string) (string, error) {
	if token == "" || len(token) > 128 {
		return "", ErrRegistrationUnavailable
	}
	hash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin registration verification: %w", err)
	}
	defer tx.Rollback()

	var id, email, username, usernameNormalized, passwordHash string
	err = tx.QueryRowContext(ctx, `SELECT id::text,email_normalized,username,username_normalized,password_hash
		FROM pending_account_registrations
		WHERE verification_token_hash=$1 AND expires_at>now()
		FOR UPDATE`, hash[:]).Scan(&id, &email, &username, &usernameNormalized, &passwordHash)
	if err != nil {
		return "", ErrRegistrationUnavailable
	}
	accountID, err := newUUID()
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO accounts
		(id,username,username_normalized,password_hash,is_active,email_normalized)
		VALUES($1::uuid,$2,$3,$4,TRUE,$5)`,
		accountID, username, usernameNormalized, passwordHash, email)
	if err != nil {
		return "", ErrRegistrationUnavailable
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM pending_account_registrations WHERE id=$1::uuid AND verification_token_hash=$2`, id, hash[:])
	if err != nil {
		return "", fmt.Errorf("consume registration token: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		return "", ErrRegistrationUnavailable
	}
	if err = tx.Commit(); err != nil {
		return "", fmt.Errorf("commit verified registration: %w", err)
	}
	return username, nil
}
