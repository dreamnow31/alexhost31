package accountapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	schemaVersion = 1
	maxStoreBytes = 16 << 20
	sessionTTL = 30 * 24 * time.Hour
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._@+-]{2,63}$`)

type Summary struct {
	BalanceRub          *float64 `json:"balance_rub,omitempty"`
	SubscriptionStatus  *string  `json:"subscription_status,omitempty"`
	RemainingDays       *int64   `json:"remaining_days,omitempty"`
	TrafficUsedBytes    *int64   `json:"traffic_used_bytes,omitempty"`
	TrafficQuotaBytes   *int64   `json:"traffic_quota_bytes,omitempty"`
	MaxClientMbps       *float64 `json:"max_client_mbps,omitempty"`
	PingMs              *int64   `json:"ping_ms,omitempty"`
	DeviceCount         *int     `json:"device_count,omitempty"`
	PlanName            *string  `json:"plan_name,omitempty"`
}

type accountRecord struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"password_hash"`
	Active       bool      `json:"active"`
	Summary      Summary   `json:"summary"`
	CreatedAt    time.Time `json:"created_at"`
}

type sessionRecord struct {
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type diskState struct {
	Version  int                      `json:"version"`
	Users    map[string]accountRecord `json:"users"`
	Sessions map[string]sessionRecord `json:"sessions"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	state diskState
}

func OpenStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("account database path is required")
	}
	s := &Store{path: path}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create account data directory: %w", err)
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil { return fmt.Errorf("inspect account data directory: %w", err) }
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("account data directory must not be a symlink")
	}
	if dirInfo.Mode().Perm()&0077 != 0 {
		return errors.New("account data directory must have permissions 0700 or stricter")
	}
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.state = emptyState()
		return s.persistLocked()
	}
	if err != nil {
		return fmt.Errorf("inspect account database: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > maxStoreBytes {
		return errors.New("account database must be a non-empty regular file within the size limit")
	}
	if err := os.Chmod(s.path, 0600); err != nil {
		return fmt.Errorf("secure account database file: %w", err)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("read account database: %w", err)
	}
	var state diskState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("decode account database: %w", err)
	}
	if state.Version != schemaVersion || state.Users == nil || state.Sessions == nil {
		return errors.New("unsupported or invalid account database schema")
	}
	for key, user := range state.Users {
		if key != normalizeUsername(user.Username) || user.ID == "" || user.PasswordHash == "" {
			return errors.New("account database contains an invalid user record")
		}
	}
	s.state = state
	return os.Chmod(s.path, 0600)
}

func emptyState() diskState {
	return diskState{Version: schemaVersion, Users: map[string]accountRecord{}, Sessions: map[string]sessionRecord{}}
}

func normalizeUsername(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

func (s *Store) CreateUser(username, password string) error {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) {
		return errors.New("username must be 3-64 characters and contain only letters, digits, dot, underscore, @, + or hyphen")
	}
	if len(password) < 12 || len(password) > 72 {
		return errors.New("password must contain 12-72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return fmt.Errorf("hash account password: %w", err)
	}
	id, err := randomToken(16)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.state.Users[username]; exists {
		return errors.New("username already exists")
	}
	s.state.Users[username] = accountRecord{
		ID: id, Username: username, PasswordHash: string(hash), Active: true, CreatedAt: time.Now().UTC(),
	}
	if err := s.persistLocked(); err != nil {
		delete(s.state.Users, username)
		return err
	}
	return nil
}

func (s *Store) Authenticate(username, password string) (string, error) {
	username = normalizeUsername(username)
	s.mu.Lock()
	user, ok := s.state.Users[username]
	s.mu.Unlock()
	if !ok || !user.Active || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return "", errors.New("invalid credentials")
	}
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	hash := tokenHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	// Re-check account state after password verification before issuing a session.
	current, exists := s.state.Users[username]
	if !exists || !current.Active || current.ID != user.ID {
		return "", errors.New("invalid credentials")
	}
	now := time.Now().UTC()
	for existingHash, session := range s.state.Sessions {
		if now.After(session.ExpiresAt) { delete(s.state.Sessions, existingHash) }
	}
	if len(s.state.Sessions) >= 10000 {
		return "", errors.New("session capacity reached")
	}
	s.state.Sessions[hash] = sessionRecord{UserID: user.ID, ExpiresAt: now.Add(sessionTTL)}
	if err := s.persistLocked(); err != nil {
		delete(s.state.Sessions, hash)
		return "", fmt.Errorf("save account session: %w", err)
	}
	return token, nil
}

func (s *Store) UpdateSummary(username string, summary Summary) error {
	username = normalizeUsername(username)
	if summary.BalanceRub != nil && (math.IsNaN(*summary.BalanceRub) || math.IsInf(*summary.BalanceRub, 0) || *summary.BalanceRub < 0) {
		return errors.New("balance must be a finite non-negative amount")
	}
	if summary.SubscriptionStatus != nil {
		switch *summary.SubscriptionStatus {
		case "trial", "active", "past_due", "expired", "cancelled":
		default:
			return errors.New("subscription status is invalid")
		}
	}
	if summary.RemainingDays != nil && *summary.RemainingDays < 0 { return errors.New("remaining days cannot be negative") }
	if summary.TrafficUsedBytes != nil && *summary.TrafficUsedBytes < 0 { return errors.New("traffic used cannot be negative") }
	if summary.TrafficQuotaBytes != nil && *summary.TrafficQuotaBytes < 0 { return errors.New("traffic quota cannot be negative") }
	if summary.MaxClientMbps != nil && !isValidSpeedLimit(*summary.MaxClientMbps) { return errors.New("speed limit must be 0 (unlimited) or between 0.1 and 10000 Mbps, with at most three decimal places") }
	if summary.PingMs != nil && *summary.PingMs < 0 { return errors.New("ping cannot be negative") }
	if summary.DeviceCount != nil && (*summary.DeviceCount < 0 || *summary.DeviceCount > 50) { return errors.New("device count must be between 0 and 50") }
	if summary.PlanName != nil && len(*summary.PlanName) > 80 { return errors.New("plan name is too long") }
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.state.Users[username]
	if !ok { return errors.New("account not found") }
	previous := user.Summary
	user.Summary = summary
	s.state.Users[username] = user
	if err := s.persistLocked(); err != nil {
		user.Summary = previous
		s.state.Users[username] = user
		return err
	}
	return nil
}

func (s *Store) SummaryForToken(token string) (Summary, error) {
	hash := tokenHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.state.Sessions[hash]
	if !ok || time.Now().UTC().After(session.ExpiresAt) {
		if ok {
			delete(s.state.Sessions, hash)
			_ = s.persistLocked()
		}
		return Summary{}, errors.New("invalid or expired session")
	}
	for _, user := range s.state.Users {
		if user.ID == session.UserID && user.Active {
			return user.Summary, nil
		}
	}
	return Summary{}, errors.New("invalid or expired session")
}

func (s *Store) RevokeToken(token string) error {
	hash := tokenHash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	session, existed := s.state.Sessions[hash]
	delete(s.state.Sessions, hash)
	if err := s.persistLocked(); err != nil {
		if existed { s.state.Sessions[hash] = session }
		return err
	}
	return nil
}

func (s *Store) persistLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxStoreBytes {
		return errors.New("account database size limit exceeded")
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".accounts-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	if err := os.Chmod(s.path, 0600); err != nil {
		return err
	}
	dirHandle, err := os.Open(dir)
	if err != nil { return err }
	defer dirHandle.Close()
	if err := dirHandle.Sync(); err != nil { return err }
	return nil
}

func randomToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate secure token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
