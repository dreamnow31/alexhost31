package accountapi

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresRegionRegistryIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}

	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open disposable PostgreSQL database: %v", err)
	}
	defer adminDB.Close()
	if err := adminDB.Ping(); err != nil {
		t.Fatalf("connect disposable PostgreSQL database: %v", err)
	}

	schema := fmt.Sprintf("alexhost31_region_test_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	defer func() { _, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE") }()

	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database DSN: %v", err)
	}
	config.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*config)
	defer db.Close()
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		t.Fatalf("connect isolated schema pool: %v", err)
	}

	for _, migration := range []string{
		"001_account_core.sql",
		"002_regions_and_account_moves.sql",
		"003_recurring_billing.sql",
		"004_multiple_tariff_subscriptions.sql",
		"005_region_health.sql",
	} {
		raw, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", migration))
		if err != nil {
			t.Fatalf("read migration %s: %v", migration, err)
		}
		var executableLines []string
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") {
				continue
			}
			executableLines = append(executableLines, line)
		}
		for index, statement := range strings.Split(strings.Join(executableLines, "\n"), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("apply %s statement %d: %v", migration, index+1, err)
			}
		}
	}

	const regionToken = "region-agent-integration-token-0123456789"
	tokenHash := sha256.Sum256([]byte(regionToken))
	if _, err := db.Exec(`INSERT INTO regions
		(id, display_name, country_code, api_base_url, is_enabled, agent_token_hash, capacity_clients)
		VALUES ('de-fra-test', 'Frankfurt Test', 'DE', 'https://region.invalid', TRUE, $1, 10)`, tokenHash[:]); err != nil {
		t.Fatalf("insert region: %v", err)
	}

	store := &PostgresStore{db: db}
	regions, err := store.ListRegions()
	if err != nil {
		t.Fatalf("list regions before heartbeat: %v", err)
	}
	if len(regions) != 1 || regions[0].Status != "offline" || regions[0].Available {
		t.Fatalf("region before heartbeat = %+v, want offline and unavailable", regions)
	}

	if err := store.RecordRegionHeartbeat("de-fra-test", regionToken, RegionHeartbeat{
		LoadPercent: 45, ActiveClients: 4, CapacityClients: 10, AgentVersion: "test-1",
	}); err != nil {
		t.Fatalf("record valid heartbeat: %v", err)
	}
	regions, err = store.ListRegions()
	if err != nil {
		t.Fatalf("list regions after heartbeat: %v", err)
	}
	if len(regions) != 1 || regions[0].Status != "online" || !regions[0].Available ||
		regions[0].LoadPercent != 45 || regions[0].ActiveClients != 4 || regions[0].CapacityClients != 10 {
		t.Fatalf("region after heartbeat = %+v, want online/available with reported load", regions)
	}

	if err := store.RecordRegionHeartbeat("de-fra-test", "wrong-region-agent-token-0123456789", RegionHeartbeat{
		LoadPercent: 10, ActiveClients: 1, CapacityClients: 10,
	}); err != ErrRegionAgentUnauthorized {
		t.Fatalf("wrong region token error = %v, want ErrRegionAgentUnauthorized", err)
	}
	if err := store.RecordRegionHeartbeat("de-fra-test", regionToken, RegionHeartbeat{
		LoadPercent: 101, ActiveClients: 1, CapacityClients: 10,
	}); err == nil {
		t.Fatal("invalid heartbeat load was accepted")
	}

	accountID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	accountToken := "region-account-session-token"
	accountTokenHash := sha256.Sum256([]byte(accountToken))
	if _, err := db.Exec(`INSERT INTO accounts(id, username, username_normalized, password_hash)
		VALUES ($1::uuid, 'region-user', 'region-user', 'not-used')`, accountID); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO account_sessions(token_hash, account_id, expires_at)
		VALUES ($1, $2::uuid, now() + interval '1 hour')`, accountTokenHash[:], accountID); err != nil {
		t.Fatalf("insert account session: %v", err)
	}
	if err := store.ValidateAccountSession(accountToken); err != nil {
		t.Fatalf("validate active account session: %v", err)
	}
	if err := store.ValidateAccountSession("invalid-account-session"); !errors.Is(err, ErrAccountSessionInvalid) {
		t.Fatalf("invalid account session error = %v, want ErrAccountSessionInvalid", err)
	}

	locationsRequest := httptest.NewRequest(http.MethodGet, "/api/v1/account/locations", nil)
	locationsRequest.Header.Set("Authorization", "Bearer "+accountToken)
	locationsResponse := httptest.NewRecorder()
	NewHTTPHandler(store).ServeHTTP(locationsResponse, locationsRequest)
	if locationsResponse.Code != http.StatusOK {
		t.Fatalf("account locations status=%d body=%s, want 200", locationsResponse.Code, locationsResponse.Body.String())
	}
	var locationsPayload struct {
		Locations []struct {
			ID string `json:"id"`
			Status string `json:"status"`
			LoadPercent int `json:"load_percent"`
		} `json:"locations"`
	}
	if err := json.Unmarshal(locationsResponse.Body.Bytes(), &locationsPayload); err != nil {
		t.Fatal(err)
	}
	if len(locationsPayload.Locations) != 1 || locationsPayload.Locations[0].ID != "de-fra-test" ||
		locationsPayload.Locations[0].Status != "available" || locationsPayload.Locations[0].LoadPercent != 45 {
		t.Fatalf("account locations response = %+v, want online Frankfurt test location", locationsPayload)
	}
	if _, err := db.Exec(`INSERT INTO vpn_account_bindings
		(id, account_id, region_id, remote_account_ref, status)
		VALUES ($1::uuid, $2::uuid, 'de-fra-test', 'remote-test-account', 'active')`,
		mustUUID(t), accountID); err != nil {
		t.Fatalf("insert account region binding: %v", err)
	}
	binding, err := store.RegionForToken(accountToken)
	if err != nil {
		t.Fatalf("resolve account region: %v", err)
	}
	if binding.RegionID != "de-fra-test" || binding.RemoteAccountRef != "remote-test-account" {
		t.Fatalf("account region binding = %+v", binding)
	}
	if _, err := store.RegionForToken("invalid-account-session"); err != ErrRegionSessionInvalid {
		t.Fatalf("invalid account session error = %v, want ErrRegionSessionInvalid", err)
	}
}
