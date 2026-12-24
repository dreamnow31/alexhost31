package accountapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
	"wg-turn-client/wdttimport"
)

// This test is intentionally opt-in. CI runs it only against a disposable
// PostgreSQL service database named alexhost31_test.
func TestPostgresWDTTImportTransactions(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("ALEXHOST31_TEST_POSTGRES_DSN is not configured")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil { t.Fatal(err) }
	var databaseName string
	if err := db.QueryRowContext(ctx, "SELECT current_database()").Scan(&databaseName); err != nil { t.Fatal(err) }
	if !strings.Contains(strings.ToLower(databaseName), "test") {
		t.Fatalf("refusing to run destructive integration test against database %q", databaseName)
	}

	store := &PostgresStore{db: db}
	planID := "wdtt-import-integration"
	adminID, err := newUUID()
	if err != nil { t.Fatal(err) }
	adminEmail := "wdtt-import-integration@example.invalid"
	if _, err := db.ExecContext(ctx, `INSERT INTO plans
		(id,name,monthly_price_kopecks,included_devices,max_devices,extra_device_monthly_kopecks,is_active)
		VALUES ($1,'Integration test',1000,5,50,2000,TRUE)
		ON CONFLICT (id) DO UPDATE SET is_active=TRUE,archived_at=NULL`, planID); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, `INSERT INTO admin_users(id,email,password_hash,role,is_active)
		VALUES ($1::uuid,$2,$3,'super_admin',TRUE)`, adminID, adminEmail, strings.Repeat("x", 60)); err != nil { t.Fatal(err) }
	defer db.ExecContext(context.Background(), "DELETE FROM admin_users WHERE id=$1::uuid", adminID)
	actor := AdminIdentity{ID: adminID, Email: adminEmail, Role: "super_admin"}

	makeUser := func(fingerprint, username string) wdttimport.PreviewUser {
		expires := time.Now().UTC().Add(24*time.Hour)
		return wdttimport.PreviewUser{
			SourceKey: strings.Repeat(fingerprint, 64/len(fingerprint))[:64],
			SourceSystem: "qwdtt", SourceVersion: "1.5.1",
			Username: username, DisplayName: "Integration account",
			Active: true, ActiveKnown: true, ExpiresAt: &expires,
			SourceDeviceLimit: 5, TargetDeviceLimit: 5, Importable: true,
		}
	}
	namespace := "qwdtt+https://integration.example.invalid"
	newKey := func(suffix string) string { return "integration-batch-" + suffix + "-000000000000" }

	// Force the final batch-audit insert to fail. All earlier account,
	// subscription, setup-token and source-record writes must roll back.
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION alexhost31_test_reject_import_audit() RETURNS trigger
		LANGUAGE plpgsql AS $func$ BEGIN RAISE EXCEPTION 'forced integration-test audit failure'; END $func$`); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DROP TRIGGER IF EXISTS alexhost31_test_reject_import_audit ON admin_audit_events"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER alexhost31_test_reject_import_audit
		BEFORE INSERT ON admin_audit_events FOR EACH ROW
		EXECUTE FUNCTION alexhost31_test_reject_import_audit()`); err != nil { t.Fatal(err) }
	rollbackUser := makeUser("b", "qwdtt_rollback_integration")
	_, rollbackErr := store.ImportWDTTAccounts(ctx, namespace, planID, newKey("rollback"), actor, "integration-rollback", []wdttimport.PreviewUser{rollbackUser})
	if rollbackErr == nil || !strings.Contains(rollbackErr.Error(), "record WDTT batch audit event") {
		t.Fatalf("expected forced audit failure, got %v", rollbackErr)
	}
	var rollbackAccounts, rollbackRecords, rollbackBatches int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM accounts WHERE username_normalized=$1", rollbackUser.Username).Scan(&rollbackAccounts); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM wdtt_import_records WHERE source_namespace=$1 AND source_fingerprint=$2", namespace, rollbackUser.SourceKey).Scan(&rollbackRecords); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM wdtt_import_batches WHERE source_namespace=$1 AND idempotency_key=$2", namespace, newKey("rollback")).Scan(&rollbackBatches); err != nil { t.Fatal(err) }
	if rollbackAccounts+rollbackRecords+rollbackBatches != 0 {
		t.Fatalf("transaction was not rolled back: accounts=%d records=%d batches=%d", rollbackAccounts, rollbackRecords, rollbackBatches)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER alexhost31_test_reject_import_audit ON admin_audit_events"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "DROP FUNCTION alexhost31_test_reject_import_audit()"); err != nil { t.Fatal(err) }

	// Successful import is atomic and both batch idempotency and source
	// fingerprint uniqueness reject a second attempt.
	first := makeUser("c", "qwdtt_idempotent_integration")
	key := newKey("success")
	result, err := store.ImportWDTTAccounts(ctx, namespace, planID, key, actor, "integration-success", []wdttimport.PreviewUser{first})
	if err != nil { t.Fatalf("first import failed: %v", err) }
	if result.Imported != 1 || len(result.Accounts) != 1 || result.Accounts[0].SetupToken == "" {
		t.Fatalf("unexpected import result: %+v", result)
	}
	if _, err := store.ImportWDTTAccounts(ctx, namespace, planID, key, actor, "integration-repeat", []wdttimport.PreviewUser{first}); !errors.Is(err, ErrWDTTImportAlreadyCommitted) {
		t.Fatalf("expected idempotency rejection, got %v", err)
	}
	if _, err := store.ImportWDTTAccounts(ctx, namespace, planID, newKey("duplicate"), actor, "integration-duplicate", []wdttimport.PreviewUser{first}); !errors.Is(err, ErrWDTTImportSourceAlreadyImported) {
		t.Fatalf("expected duplicate-source rejection, got %v", err)
	}

	// Setup tokens are stored only as SHA-256 digests, can be reissued once,
	// and are consumed atomically with account activation.
	originalToken := result.Accounts[0].SetupToken
	originalHash := sha256.Sum256([]byte(originalToken))
	var storedHash []byte
	if err := db.QueryRowContext(ctx, "SELECT token_hash FROM account_password_setup_tokens WHERE account_id=(SELECT account_id FROM wdtt_import_records WHERE source_namespace=$1 AND source_fingerprint=$2)", namespace, first.SourceKey).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if string(storedHash) != string(originalHash[:]) {
		t.Fatal("setup token was not stored as its SHA-256 digest")
	}
	var plaintextMatches int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM account_password_setup_tokens WHERE token_hash=$1", []byte(originalToken)).Scan(&plaintextMatches); err != nil {
		t.Fatal(err)
	}
	if plaintextMatches != 0 {
		t.Fatal("plaintext setup token unexpectedly matches a stored token value")
	}

	reissued, err := store.ReissueImportedAccountSetupToken(namespace, first.SourceKey, actor, "integration-token-reissue")
	if err != nil {
		t.Fatalf("setup token reissue failed: %v", err)
	}
	if reissued.SetupToken == "" || reissued.SetupToken == originalToken {
		t.Fatal("reissue did not return a fresh setup token")
	}
	if err := store.CompleteImportedAccountSetup(originalToken, "Integration-password-123"); !errors.Is(err, ErrPasswordSetupTokenInvalid) {
		t.Fatalf("superseded setup token should be rejected, got %v", err)
	}
	if err := store.CompleteImportedAccountSetup(reissued.SetupToken, "Integration-password-123"); err != nil {
		t.Fatalf("latest setup token should activate account: %v", err)
	}
	if err := store.CompleteImportedAccountSetup(reissued.SetupToken, "Another-password-123"); !errors.Is(err, ErrPasswordSetupTokenInvalid) {
		t.Fatalf("consumed setup token replay should be rejected, got %v", err)
	}
	var active bool
	var passwordHash string
	if err := db.QueryRowContext(ctx, "SELECT is_active,password_hash FROM accounts WHERE username_normalized=$1", first.Username).Scan(&active, &passwordHash); err != nil {
		t.Fatal(err)
	}
	if !active || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte("Integration-password-123")) != nil {
		t.Fatal("password setup did not activate account with the requested password")
	}

	// Expired tokens must be rejected even if they have not been consumed.
	expiredUser := makeUser("e", "qwdtt_expired_token_integration")
	expiredImport, err := store.ImportWDTTAccounts(ctx, namespace, planID, newKey("expired-token"), actor, "integration-expired-token", []wdttimport.PreviewUser{expiredUser})
	if err != nil {
		t.Fatalf("expired-token fixture import failed: %v", err)
	}
	expiredHash := sha256.Sum256([]byte(expiredImport.Accounts[0].SetupToken))
	if _, err := db.ExecContext(ctx, "UPDATE account_password_setup_tokens SET expires_at=now()-interval '1 second' WHERE token_hash=$1", expiredHash[:]); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteImportedAccountSetup(expiredImport.Accounts[0].SetupToken, "Integration-password-123"); !errors.Is(err, ErrPasswordSetupTokenInvalid) {
		t.Fatalf("expired setup token should be rejected, got %v", err)
	}

	// Two different batches racing to import the same source fingerprint:
	// advisory locking must permit exactly one commit.
	raceUser := makeUser("d", "qwdtt_concurrent_integration")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, callErr := store.ImportWDTTAccounts(ctx, namespace, planID, newKey(fmt.Sprintf("race%d", i)), actor, fmt.Sprintf("integration-race-%d", i), []wdttimport.PreviewUser{raceUser})
			errs <- callErr
		}(i)
	}
	wg.Wait()
	close(errs)
	successes, duplicates := 0, 0
	for callErr := range errs {
		switch {
		case callErr == nil: successes++
		case errors.Is(callErr, ErrWDTTImportSourceAlreadyImported): duplicates++
		default: t.Errorf("unexpected concurrent import result: %v", callErr)
		}
	}
	if successes != 1 || duplicates != 1 {
		t.Fatalf("expected one concurrent commit and one duplicate rejection, got successes=%d duplicates=%d", successes, duplicates)
	}
}
