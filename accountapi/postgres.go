package accountapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

type PostgresStore struct { db *sql.DB }

func OpenPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
	if strings.TrimSpace(dsn) == "" { return nil, errors.New("PostgreSQL connection string is required") }
	db, err := sql.Open("pgx", dsn)
	if err != nil { return nil, fmt.Errorf("open PostgreSQL connection: %w", err) }
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return &PostgresStore{db:db}, nil
}

func (s *PostgresStore) Close() error { return s.db.Close() }

func (s *PostgresStore) CreateUser(username, password string) error {
	username = normalizeUsername(username)
	if !usernamePattern.MatchString(username) {
		return errors.New("username must be 3-64 characters and contain only letters, digits, dot, underscore, @, + or hyphen")
	}
	if len(password) < 12 || len(password) > 72 { return errors.New("password must contain 12-72 bytes") }
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil { return fmt.Errorf("hash account password: %w", err) }
	id, err := newUUID()
	if err != nil { return err }
	_, err = s.db.Exec(
		"INSERT INTO accounts (id, username, username_normalized, password_hash, is_active) VALUES ($1::uuid, $2, $3, $4, TRUE)",
		id, username, username, string(hash),
	)
	if err != nil { return fmt.Errorf("create account: %w", err) }
	return nil
}

func (s *PostgresStore) Authenticate(username, password string) (string, error) {
	username = normalizeUsername(username)
	var id, passwordHash string
	var active bool
	err := s.db.QueryRow(
		"SELECT id::text, password_hash, is_active FROM accounts WHERE username_normalized = $1",
		username,
	).Scan(&id, &passwordHash, &active)
	if err != nil || !active || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		return "", errors.New("invalid credentials")
	}
	token, err := randomToken(32)
	if err != nil { return "", err }
	hash := sha256.Sum256([]byte(token))
	result, err := s.db.Exec(
		"INSERT INTO account_sessions (token_hash, account_id, expires_at) SELECT $1, id, $3 FROM accounts WHERE id = $2::uuid AND is_active = TRUE",
		hash[:], id, time.Now().UTC().Add(sessionTTL),
	)
	if err != nil { return "", fmt.Errorf("create account session: %w", err) }
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 { return "", errors.New("account became unavailable during login") }
	return token, nil
}

func (s *PostgresStore) SummaryForToken(token string) (Summary, error) {
	hash := sha256.Sum256([]byte(token))
	var accountID string
	var expiresAt time.Time
	var revokedAt sql.NullTime
	var active bool
	err := s.db.QueryRow(
		"SELECT a.id::text, s.expires_at, s.revoked_at, a.is_active FROM account_sessions s JOIN accounts a ON a.id = s.account_id WHERE s.token_hash = $1",
		hash[:],
	).Scan(&accountID, &expiresAt, &revokedAt, &active)
	if err != nil || !active || revokedAt.Valid || !time.Now().UTC().Before(expiresAt) {
		return Summary{}, errors.New("invalid or expired session")
	}

	const summarySQL =
		"SELECT " +
		"COALESCE((SELECT SUM(l.amount_kopecks) FROM account_ledger l WHERE l.account_id = a.id), 0)::double precision / 100.0, " +
		"sub.status, " +
		"CASE WHEN sub.ends_at IS NULL THEN NULL ELSE GREATEST(0, FLOOR(EXTRACT(EPOCH FROM (sub.ends_at - now())) / 86400))::bigint END, " +
		"COALESCE(traffic.bytes_used, 0)::bigint, sub.traffic_quota_bytes, NULL::bigint, " +
		"(SELECT COUNT(*)::bigint FROM account_devices d WHERE d.account_id = a.id AND d.revoked_at IS NULL), p.name, " +
		"COALESCE(a.max_client_mbps_override, p.max_client_mbps)::double precision " +
		"FROM accounts a " +
		"LEFT JOIN LATERAL (SELECT s.plan_id, s.status, s.ends_at, s.traffic_quota_bytes FROM subscriptions s " +
		"WHERE s.account_id = a.id AND s.status IN ('trial', 'active', 'past_due') ORDER BY s.starts_at DESC LIMIT 1) sub ON TRUE " +
		"LEFT JOIN plans p ON p.id = sub.plan_id " +
		"LEFT JOIN traffic_usage traffic ON traffic.account_id = a.id AND traffic.period_start = date_trunc('month', CURRENT_DATE)::date " +
		"WHERE a.id = $1::uuid AND a.is_active = TRUE"
	var balance float64
	var status, plan sql.NullString
	var days, used, quota, ping, devices sql.NullInt64
	var speed sql.NullFloat64
	err = s.db.QueryRow(summarySQL, accountID).Scan(&balance, &status, &days, &used, &quota, &ping, &devices, &plan, &speed)
	if err != nil { return Summary{}, fmt.Errorf("load account summary: %w", err) }
	result := Summary{BalanceRub:&balance}
	if status.Valid { result.SubscriptionStatus = &status.String }
	if days.Valid { result.RemainingDays = &days.Int64 }
	if used.Valid { result.TrafficUsedBytes = &used.Int64 }
	if quota.Valid { result.TrafficQuotaBytes = &quota.Int64 }
	if ping.Valid { result.PingMs = &ping.Int64 }
	if devices.Valid { count := int(devices.Int64); result.DeviceCount = &count }
	if plan.Valid { result.PlanName = &plan.String }
	if speed.Valid { result.MaxClientMbps = &speed.Float64 }
	return result, nil
}

func (s *PostgresStore) RevokeToken(token string) error {
	hash := sha256.Sum256([]byte(token))
	_, err := s.db.Exec("UPDATE account_sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL", hash[:])
	if err != nil { return fmt.Errorf("revoke account session: %w", err) }
	return nil
}

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate account id: %w", err) }
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}
