package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"wg-turn-client/internal/pgmigration"
)

func newRegionAgentPostgresTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil { t.Fatal(err) }
	if err := adminDB.Ping(); err != nil { adminDB.Close(); t.Fatal(err) }
	schema := fmt.Sprintf("alexhost31_region_agent_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil { adminDB.Close(); t.Fatal(err) }
	t.Cleanup(func() {
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		_ = adminDB.Close()
	})
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil { t.Fatal(err) }
	cfg.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })

	for _, migration := range []string{
		"001_account_core.sql",
		"002_regions_and_account_moves.sql",
		"003_recurring_billing.sql",
		"004_multiple_tariff_subscriptions.sql",
		"005_account_region_entitlements.sql",
		"006_admin_roles_addons.sql",
		"007_fractional_speed_limits.sql",
		"008_region_agent_speed_policy_outbox.sql",
	} {
		raw, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", migration))
		if err != nil { t.Fatal(err) }
		statements, err := pgmigration.Split(string(raw))
		if err != nil { t.Fatalf("parse %s: %v", migration, err) }
		for i, statement := range statements {
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("apply %s statement %d: %v", migration, i+1, err)
			}
		}
	}
	return db
}

func seedRegionSpeedPolicy(t *testing.T, db *sql.DB) (regionID, accountID, deviceID string) {
	t.Helper()
	regionID = "eu-central"
	accountID = mustUUID(t)
	deviceID = mustUUID(t)
	planID := "region-agent-pro"
	if _, err := db.Exec("INSERT INTO regions(id,display_name,country_code,api_base_url,is_enabled) VALUES($1,'Frankfurt','DE','https://region.example.invalid',TRUE)", regionID); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO accounts(id,username,username_normalized,password_hash,role,is_active) VALUES($1::uuid,'region.client','region.client','unused','client',TRUE)", accountID); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO plans(id,name,monthly_price_kopecks,max_client_mbps,is_active) VALUES($1,'Region Pro',10000,25.5,TRUE)", planID); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at) VALUES($1::uuid,$2::uuid,$3,'active',now()-interval '1 minute',now()+interval '30 days')", mustUUID(t), accountID, planID); err != nil { t.Fatal(err) }
	deviceHash := sha256.Sum256([]byte("region-agent-device-key"))
	if _, err := db.Exec("INSERT INTO account_devices(id,account_id,device_key_hash,display_name,platform) VALUES($1::uuid,$2::uuid,$3,'Android','android')", deviceID, accountID, deviceHash[:]); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO vpn_account_bindings(id,account_id,region_id,remote_account_ref,status) VALUES($1::uuid,$2::uuid,$3,'remote-account-1','active')", mustUUID(t), accountID, regionID); err != nil { t.Fatal(err) }
	return regionID, accountID, deviceID
}

func TestPostgresRegionAgentCredentialRotationAndAuthentication(t *testing.T) {
	db := newRegionAgentPostgresTestDB(t)
	regionID, _, _ := seedRegionSpeedPolicy(t, db)
	store := &PostgresStore{db: db}

	first, err := store.CreateRegionAgentCredential(regionID)
	if err != nil { t.Fatalf("create first region credential: %v", err) }
	if got, err := store.AuthenticateRegionAgent(first); err != nil || got != regionID {
		t.Fatalf("authenticate first token: region=%q err=%v", got, err)
	}
	second, err := store.CreateRegionAgentCredential(regionID)
	if err != nil { t.Fatalf("rotate region credential: %v", err) }
	if _, err := store.AuthenticateRegionAgent(first); !errors.Is(err, ErrRegionAgentUnauthorized) {
		t.Fatalf("old token error = %v, want unauthorized", err)
	}
	if got, err := store.AuthenticateRegionAgent(second); err != nil || got != regionID {
		t.Fatalf("authenticate rotated token: region=%q err=%v", got, err)
	}
	if _, err := db.Exec("UPDATE regions SET is_enabled=FALSE WHERE id=$1", regionID); err != nil { t.Fatal(err) }
	if _, err := store.AuthenticateRegionAgent(second); !errors.Is(err, ErrRegionAgentUnauthorized) {
		t.Fatalf("disabled region token error = %v, want unauthorized", err)
	}
}

func TestPostgresRegionSpeedPolicyOutboxClaimRetryAndPlanTriggers(t *testing.T) {
	db := newRegionAgentPostgresTestDB(t)
	regionID, accountID, deviceID := seedRegionSpeedPolicy(t, db)
	store := &PostgresStore{db: db}

	credential, err := store.CreateRegionAgentCredential(regionID)
	if err != nil { t.Fatal(err) }
	if got, err := store.AuthenticateRegionAgent(credential); err != nil || got != regionID {
		t.Fatalf("authenticate agent: region=%q err=%v", got, err)
	}

	event, err := store.ClaimRegionSpeedPolicy(regionID)
	if err != nil { t.Fatalf("claim initial policy event: %v", err) }
	if event.AccountID != accountID || event.SpeedMbps != 25.5 || event.Revision <= 0 ||
		event.Attempts != 1 || event.LeaseToken == "" || len(event.DeviceIDs) != 1 || event.DeviceIDs[0] != deviceID {
		t.Fatalf("initial speed policy event = %+v", event)
	}
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, event.EventID, event.LeaseToken, true, ""); err != nil {
		t.Fatalf("acknowledge initial policy: %v", err)
	}
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, event.EventID, event.LeaseToken, true, ""); err != nil {
		t.Fatalf("idempotent acknowledgement: %v", err)
	}
	if _, err := store.ClaimRegionSpeedPolicy(regionID); !errors.Is(err, ErrNoRegionSpeedPolicy) {
		t.Fatalf("claim after applied event error = %v, want empty queue", err)
	}

	if _, err := db.Exec("UPDATE accounts SET max_client_mbps_override=0.1 WHERE id=$1::uuid", accountID); err != nil { t.Fatal(err) }
	event, err = store.ClaimRegionSpeedPolicy(regionID)
	if err != nil { t.Fatalf("claim account override event: %v", err) }
	if event.SpeedMbps != 0.1 { t.Fatalf("account override speed = %v, want 0.1", event.SpeedMbps) }
	oldLease := event.LeaseToken
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, event.EventID, oldLease, false, "agent_apply_failed"); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	if _, err := store.ClaimRegionSpeedPolicy(regionID); !errors.Is(err, ErrNoRegionSpeedPolicy) {
		t.Fatalf("immediate retry claim error = %v, want delayed empty queue", err)
	}
	if _, err := db.Exec("UPDATE region_speed_policy_outbox SET next_attempt_at=now() WHERE id=$1::uuid", event.EventID); err != nil { t.Fatal(err) }
	retry, err := store.ClaimRegionSpeedPolicy(regionID)
	if err != nil { t.Fatalf("claim retry: %v", err) }
	if retry.Attempts != 2 || retry.LeaseToken == oldLease {
		t.Fatalf("retry lease/attempt count = %+v", retry)
	}
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, retry.EventID, oldLease, true, ""); !errors.Is(err, ErrRegionSpeedPolicyLeaseLost) {
		t.Fatalf("stale lease acknowledgement error = %v, want lease lost", err)
	}
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, retry.EventID, retry.LeaseToken, true, ""); err != nil {
		t.Fatalf("acknowledge retry: %v", err)
	}

	if _, err := db.Exec("UPDATE accounts SET max_client_mbps_override=NULL WHERE id=$1::uuid", accountID); err != nil { t.Fatal(err) }
	if _, err := store.ClaimRegionSpeedPolicy(regionID); err != nil { t.Fatalf("claim plan fallback event: %v", err) }
	if _, err := db.Exec("UPDATE plans SET max_client_mbps=50.5 WHERE id='region-agent-pro'"); err != nil { t.Fatal(err) }
	planEvent, err := store.ClaimRegionSpeedPolicy(regionID)
	if err != nil { t.Fatalf("claim plan speed update event: %v", err) }
	if planEvent.SpeedMbps != 50.5 { t.Fatalf("plan speed event = %v, want 50.5", planEvent.SpeedMbps) }
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, planEvent.EventID, planEvent.LeaseToken, true, ""); err != nil {
		t.Fatalf("acknowledge plan event: %v", err)
	}

	deviceHash := sha256.Sum256([]byte("second-region-agent-device-key"))
	secondDeviceID := mustUUID(t)
	if _, err := db.Exec("INSERT INTO account_devices(id,account_id,device_key_hash,display_name,platform) VALUES($1::uuid,$2::uuid,$3,'Windows','windows')", secondDeviceID, accountID, deviceHash[:]); err != nil { t.Fatal(err) }
	deviceEvent, err := store.ClaimRegionSpeedPolicy(regionID)
	if err != nil { t.Fatalf("claim new-device policy event: %v", err) }
	if len(deviceEvent.DeviceIDs) != 2 { raw, _ := json.Marshal(deviceEvent.DeviceIDs); t.Fatalf("device list = %s, want two devices", raw) }
	if err := store.AcknowledgeRegionSpeedPolicy(regionID, deviceEvent.EventID, deviceEvent.LeaseToken, true, ""); err != nil {
		t.Fatalf("acknowledge new-device event: %v", err)
	}
}
