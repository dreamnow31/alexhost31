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

	_ "github.com/jackc/pgx/v5/stdlib"
)

// These tests use an isolated schema in a disposable PostgreSQL database.
// Set ALEXHOST31_TEST_POSTGRES_DSN; never point it at production.
func TestPostgresTariffPurchaseAndActivationIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil { t.Fatalf("open test database: %v", err) }
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil { t.Fatalf("connect to test database: %v", err) }

	schema := fmt.Sprintf("alexhost31_test_%d", time.Now().UnixNano())
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil { t.Fatalf("create isolated schema: %v", err) }
	defer func() { _, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE") }()
	if _, err := db.Exec("SET search_path TO " + schema + ", public"); err != nil { t.Fatalf("set isolated search_path: %v", err) }

	for _, migration := range []string{
		"001_account_core.sql",
		"003_recurring_billing.sql",
		"004_multiple_tariff_subscriptions.sql",
	} {
		raw, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", migration))
		if err != nil { t.Fatalf("read %s: %v", migration, err) }
		// Remove full-line SQL comments before splitting. A comment may
		// contain semicolons, so splitting the raw migration first is unsafe.
		var executableLines []string
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") { continue }
			executableLines = append(executableLines, line)
		}
		for _, statement := range strings.Split(strings.Join(executableLines, "\n"), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" { continue }
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("apply %s statement %q: %v", migration, statement, err)
			}
		}
	}

	accountID, err := newUUID()
	if err != nil { t.Fatal(err) }
	token := "integration-test-account-token"
	tokenHash := sha256.Sum256([]byte(token))
	if _, err := db.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash)
		VALUES($1::uuid,'integration','integration','not-used')`, accountID); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO account_sessions(token_hash,account_id,expires_at)
		VALUES($1,$2::uuid,now()+interval '1 hour')`, tokenHash[:], accountID); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO plans(id,name,monthly_price_kopecks,traffic_quota_bytes,is_active)
		VALUES('basic','Basic',1000,1000000,TRUE),('pro','Pro',2000,2000000,TRUE)`); err != nil { t.Fatal(err) }
	if _, err := db.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,reference_type,reference_id,description)
		VALUES($1::uuid,$2::uuid,'top_up',10000,'test_top_up','seed','integration test')`, mustUUID(t), accountID); err != nil { t.Fatal(err) }

	store := &PostgresStore{db: db}
	immediate, err := store.PurchaseTariff(token, "basic", "immediate-key-0001", true)
	if err != nil { t.Fatalf("immediate purchase: %v", err) }
	replayed, err := store.PurchaseTariff(token, "basic", "immediate-key-0001", true)
	if err != nil { t.Fatalf("idempotent replay: %v", err) }
	if replayed.ID != immediate.ID || replayed.SubscriptionID == nil {
		t.Fatalf("idempotent replay mismatch: first=%+v replay=%+v", immediate, replayed)
	}
	if _, err := store.PurchaseTariff(token, "basic", "immediate-key-0001", false); err != ErrIdempotencyConflict {
		t.Fatalf("changed activation intent error = %v, want ErrIdempotencyConflict", err)
	}

	first, err := store.PurchaseTariff(token, "basic", "prepaid-key-00001", false)
	if err != nil { t.Fatalf("first prepaid purchase: %v", err) }
	second, err := store.PurchaseTariff(token, "pro", "prepaid-key-00002", false)
	if err != nil { t.Fatalf("second prepaid purchase: %v", err) }
	if _, err := store.ActivateTariffPurchase(token, second.ID); err != ErrTariffPurchaseNotNext {
		t.Fatalf("out-of-order activation error = %v, want ErrTariffPurchaseNotNext", err)
	}
	activated, err := store.ActivateTariffPurchase(token, first.ID)
	if err != nil { t.Fatalf("activate first prepaid purchase: %v", err) }
	replayActivation, err := store.ActivateTariffPurchase(token, first.ID)
	if err != nil { t.Fatalf("activation replay: %v", err) }
	if activated.SubscriptionID == nil || replayActivation.SubscriptionID == nil ||
		*activated.SubscriptionID != *replayActivation.SubscriptionID {
		t.Fatalf("activation replay created a different subscription: first=%+v replay=%+v", activated, replayActivation)
	}
	if _, err := store.ActivateTariffPurchase(token, second.ID); err != nil {
		t.Fatalf("activate next prepaid purchase: %v", err)
	}

	var balance int64
	if err := db.QueryRow("SELECT SUM(amount_kopecks) FROM account_ledger WHERE account_id=$1::uuid", accountID).Scan(&balance); err != nil { t.Fatal(err) }
	if balance != 6000 { t.Fatalf("balance = %d kopecks, want 6000 (each purchase must debit once)", balance) }

	var subscriptions int
	if err := db.QueryRow("SELECT COUNT(*) FROM subscriptions WHERE account_id=$1::uuid", accountID).Scan(&subscriptions); err != nil { t.Fatal(err) }
	if subscriptions != 3 { t.Fatalf("subscription count = %d, want 3", subscriptions) }

	if err := store.SetSubscriptionAutoRenew(token, *immediate.SubscriptionID, false); err != nil {
		t.Fatalf("disable auto-renew: %v", err)
	}
	var autoRenew bool
	if err := db.QueryRow("SELECT auto_renew FROM subscriptions WHERE id=$1::uuid", *immediate.SubscriptionID).Scan(&autoRenew); err != nil { t.Fatal(err) }
	if autoRenew { t.Fatal("auto-renew remained enabled") }
}

func mustUUID(t *testing.T) string {
	t.Helper()
	id, err := newUUID()
	if err != nil { t.Fatal(err) }
	return id
}
