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
)

func TestPostgresBillingHistoryPaymentDedupMatchesStatus(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests")
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		t.Fatalf("connect to test database: %v", err)
	}

	schema := fmt.Sprintf("alexhost31_billing_history_test_%d", time.Now().UnixNano())
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	defer func() { _, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE") }()
	if _, err := db.Exec("SET search_path TO " + schema + ", public"); err != nil {
		t.Fatalf("set isolated search_path: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", "001_account_core.sql"))
	if err != nil {
		t.Fatalf("read account schema migration: %v", err)
	}
	var executableLines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		executableLines = append(executableLines, line)
	}
	for _, statement := range strings.Split(strings.Join(executableLines, "\n"), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("apply account schema statement %q: %v", statement, err)
		}
	}

	accountID := mustUUID(t)
	token := "billing-history-integration-token"
	tokenHash := sha256.Sum256([]byte(token))
	if _, err := db.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash)
		VALUES($1::uuid,'billing-history','billing-history','not-used')`, accountID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO account_sessions(token_hash,account_id,expires_at)
		VALUES($1,$2::uuid,now()+interval '1 hour')`, tokenHash[:], accountID); err != nil {
		t.Fatal(err)
	}

	type paymentCase struct {
		name          string
		status        string
		ledgerEntries []string
		wantPayment   bool
	}
	cases := []paymentCase{
		{name: "confirmed payment with top-up ledger", status: "confirmed", ledgerEntries: []string{"top_up"}, wantPayment: false},
		{name: "refunded payment with only original top-up", status: "refunded", ledgerEntries: []string{"top_up"}, wantPayment: true},
		{name: "refunded payment with refund ledger", status: "refunded", ledgerEntries: []string{"top_up", "refund"}, wantPayment: false},
		{name: "confirmed payment without top-up ledger", status: "confirmed", wantPayment: true},
	}

	expected := make(map[string]paymentCase)
	for _, tc := range cases {
		paymentID := mustUUID(t)
		expected[paymentID] = tc
		if _, err := db.Exec(`INSERT INTO payments
			(id,account_id,provider,idempotency_key,amount_kopecks,status,confirmed_at)
			VALUES($1::uuid,$2::uuid,'yoomoney',$3,2500,$4,now())`,
			paymentID, accountID, "key-"+paymentID, tc.status); err != nil {
			t.Fatalf("%s: insert payment: %v", tc.name, err)
		}
		for _, entryType := range tc.ledgerEntries {
			amount := int64(2500)
			if entryType == "refund" {
				amount = -2500
			}
			if _, err := db.Exec(`INSERT INTO account_ledger
				(id,account_id,entry_type,amount_kopecks,reference_type,reference_id,description)
				VALUES($1::uuid,$2::uuid,$3,$4,'payment',$5,$6)`,
				mustUUID(t), accountID, entryType, amount, paymentID, tc.name); err != nil {
				t.Fatalf("%s: insert %s ledger row: %v", tc.name, entryType, err)
			}
		}
	}

	history, err := (&PostgresStore{db: db}).ListBillingHistory(token, 100)
	if err != nil {
		t.Fatalf("list billing history: %v", err)
	}
	paymentVisible := make(map[string]bool)
	for _, item := range history.Items {
		if item.Kind == "payment" {
			paymentVisible[item.ReferenceID] = true
		}
	}
	for paymentID, tc := range expected {
		if got := paymentVisible[paymentID]; got != tc.wantPayment {
			t.Errorf("%s: payment row visible=%v, want %v", tc.name, got, tc.wantPayment)
		}
	}
}
