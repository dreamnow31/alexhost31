package accountapi

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresRegionAgentEndpointRequiresExplicitEnablementAndHealthyRegion(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" { t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests") }
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil { t.Fatal(err) }
	defer adminDB.Close()
	if err := adminDB.Ping(); err != nil { t.Fatal(err) }
	schema := fmt.Sprintf("alexhost31_region_agent_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil { t.Fatal(err) }
	defer func() { _, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE") }()
	config, err := pgx.ParseConfig(dsn)
	if err != nil { t.Fatal(err) }
	config.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*config)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE regions (
		id TEXT PRIMARY KEY,
		is_enabled BOOLEAN NOT NULL DEFAULT TRUE,
		maintenance BOOLEAN NOT NULL DEFAULT FALSE,
		status TEXT NOT NULL DEFAULT 'available'
	)`)
	if err != nil { t.Fatal(err) }
	migration, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", "011_region_agent_mtls_config.sql"))
	if err != nil { t.Fatal(err) }
	for _, statement := range strings.Split(string(migration), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" { continue }
		if _, err := db.Exec(statement); err != nil { t.Fatalf("apply region-agent migration: %v", err) }
	}
	_, err = db.Exec(`INSERT INTO regions(id,agent_enabled,is_enabled,maintenance,status,agent_base_url,agent_tls_server_name) VALUES
		('de-1',TRUE,TRUE,FALSE,'available','https://agent.de-1.internal:56010','agent.de-1.internal'),
		('de-disabled',FALSE,TRUE,FALSE,'available','https://agent-disabled.internal','agent-disabled.internal'),
		('de-maintenance',TRUE,TRUE,TRUE,'available','https://agent-maintenance.internal','agent-maintenance.internal'),
		('de-offline',TRUE,TRUE,FALSE,'offline','https://agent-offline.internal','agent-offline.internal'),
		('de-disabled-region',TRUE,FALSE,FALSE,'available','https://agent-disabled-region.internal','agent-disabled-region.internal')`)
	if err != nil { t.Fatal(err) }

	store := &PostgresStore{db: db}
	endpoint, err := store.GetRegionAgentEndpoint("de-1")
	if err != nil { t.Fatalf("load enabled region agent endpoint: %v", err) }
	if endpoint.RegionID != "de-1" || endpoint.BaseURL != "https://agent.de-1.internal:56010" ||
		endpoint.ServerName != "agent.de-1.internal" {
		t.Fatalf("unexpected region agent endpoint: %+v", endpoint)
	}
	for _, regionID := range []string{"de-disabled", "de-maintenance", "de-offline", "de-disabled-region", "missing"} {
		if _, err := store.GetRegionAgentEndpoint(regionID); err != ErrRegionAgentUnavailable {
			t.Errorf("region %q error=%v, want ErrRegionAgentUnavailable", regionID, err)
		}
	}
	if _, err := store.GetRegionAgentEndpoint("../de-1"); err == nil {
		t.Fatal("path-like region ID was accepted")
	}
}
