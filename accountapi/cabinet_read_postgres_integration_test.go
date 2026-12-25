package accountapi

import (
	"crypto/sha256"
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

func openCabinetReadTestSchema(t *testing.T) *sql.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open disposable PostgreSQL database: %v", err)
	}
	if err := adminDB.Ping(); err != nil {
		adminDB.Close()
		t.Fatalf("connect disposable PostgreSQL database: %v", err)
	}
	schema := fmt.Sprintf("alexhost31_cabinet_read_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		adminDB.Close()
		t.Fatalf("create isolated schema: %v", err)
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		adminDB.Close()
		t.Fatalf("parse test database DSN: %v", err)
	}
	config.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*config)
	if err := db.Ping(); err != nil {
		db.Close()
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		adminDB.Close()
		t.Fatalf("connect isolated schema pool: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", "001_account_core.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var executableLines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			executableLines = append(executableLines, line)
		}
	}
	for index, statement := range strings.Split(strings.Join(executableLines, "\n"), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("apply core migration statement %d: %v", index+1, err)
		}
	}
	t.Cleanup(func() {
		_ = db.Close()
		_, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE")
		_ = adminDB.Close()
	})
	return db
}

func TestPostgresAccountCabinetReadAPIsIntegration(t *testing.T) {
	db := openCabinetReadTestSchema(t)
	accountID := mustUUID(t)
	token := "cabinet-read-integration-session-token"
	tokenHash := sha256.Sum256([]byte(token))
	if _, err := db.Exec(`INSERT INTO accounts(id, username, username_normalized, password_hash)
		VALUES($1::uuid, 'cabinet-read', 'cabinet-read', 'not-used')`, accountID); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO account_sessions(token_hash, account_id, expires_at)
		VALUES($1, $2::uuid, now() + interval '1 hour')`, tokenHash[:], accountID); err != nil {
		t.Fatalf("insert account session: %v", err)
	}

	confirmedID := mustUUID(t)
	pendingID := mustUUID(t)
	now := time.Now().UTC()
	if _, err := db.Exec(`INSERT INTO payments(id, account_id, provider, idempotency_key, amount_kopecks, currency, status, created_at)
		VALUES($1::uuid, $3::uuid, 'yoomoney', 'confirmed-cabinet-payment', 25000, 'RUB', 'confirmed', $4),
		      ($2::uuid, $3::uuid, 'yoomoney', 'pending-cabinet-payment', 5000, 'RUB', 'pending', $5)`,
		confirmedID, pendingID, accountID, now.Add(-time.Minute), now.Add(-2*time.Minute)); err != nil {
		t.Fatalf("insert payment intents: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO account_ledger(id, account_id, entry_type, amount_kopecks, currency, reference_type, reference_id, description, created_at)
		VALUES($1::uuid, $2::uuid, 'top_up', 25000, 'RUB', 'payment', $3, 'YooMoney top-up', $4)`,
		mustUUID(t), accountID, confirmedID, now.Add(-time.Minute)); err != nil {
		t.Fatalf("insert confirmed payment ledger entry: %v", err)
	}

	store := &PostgresStore{db: db}
	history, err := store.ListAccountBillingHistory(token)
	if err != nil {
		t.Fatalf("list account billing history: %v", err)
	}
	if len(history.Items) != 2 {
		t.Fatalf("history item count=%d, want 2: %+v", len(history.Items), history.Items)
	}
	if history.Items[0].Kind != "top_up" || history.Items[0].Status != "completed" ||
		history.Items[0].Provider == nil || *history.Items[0].Provider != "yoomoney" {
		t.Fatalf("confirmed payment ledger item = %+v", history.Items[0])
	}
	if history.Items[1].ID != pendingID || history.Items[1].Kind != "payment" || history.Items[1].Status != "pending" {
		t.Fatalf("pending payment item = %+v", history.Items[1])
	}
	if _, err := store.ListAccountBillingHistory("invalid-cabinet-session"); err != ErrBillingHistorySessionInvalid {
		t.Fatalf("invalid session error=%v, want ErrBillingHistorySessionInvalid", err)
	}

	if _, err := db.Exec(`INSERT INTO plans(id, name, monthly_price_kopecks, included_devices, max_devices, extra_device_monthly_kopecks, is_active)
		VALUES('cabinet-basic', 'Cabinet Basic', 9900, 5, 50, 2000, TRUE),
		      ('cabinet-disabled', 'Disabled', 5000, 5, 50, 2000, FALSE)`); err != nil {
		t.Fatalf("insert plan catalog fixtures: %v", err)
	}
	catalog, err := store.ListPublicAccountPlans()
	if err != nil {
		t.Fatalf("list public account plans: %v", err)
	}
	if len(catalog.Plans) != 1 {
		t.Fatalf("catalog plan count=%d, want 1: %+v", len(catalog.Plans), catalog.Plans)
	}
	plan := catalog.Plans[0]
	if plan.ID != "cabinet-basic" || plan.MonthlyPriceKopecks != 9900 ||
		plan.Category != "personal" || plan.BillingInterval != "month" ||
		plan.IncludedDevices != 5 || plan.MaxDevices != 50 || plan.Version != 1 {
		t.Fatalf("unexpected public plan: %+v", plan)
	}
}
