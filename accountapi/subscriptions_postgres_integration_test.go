package accountapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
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


func TestPostgresAccountLocationEntitlementsIntegration(t *testing.T) {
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

	schema := fmt.Sprintf("alexhost31_locations_%d", time.Now().UnixNano())
	if _, err := testDB.Exec("CREATE SCHEMA " + schema); err != nil { t.Fatalf("create isolated schema: %v", err) }
	defer func() { _, _ = testDB.Exec("DROP SCHEMA " + schema + " CASCADE") }()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil { t.Fatalf("parse test database config: %v", err) }
	cfg.RuntimeParams["search_path"] = schema + ",public"
	testDB := stdlib.OpenDB(*cfg)
	defer testDB.Close()
	if err := testDB.Ping(); err != nil { t.Fatalf("connect with isolated search_path: %v", err) }

	for _, migration := range []string{
		"001_account_core.sql",
		"002_regions_and_account_moves.sql",
		"003_recurring_billing.sql",
		"004_multiple_tariff_subscriptions.sql",
		"005_account_region_entitlements.sql",
	} {
		raw, err := os.ReadFile(filepath.Join("..", "migrations", "postgres", migration))
		if err != nil { t.Fatalf("read %s: %v", migration, err) }
		var executableLines []string
		for _, line := range strings.Split(string(raw), "\\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--") { continue }
			executableLines = append(executableLines, line)
		}
		for _, statement := range strings.Split(strings.Join(executableLines, "\\n"), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" { continue }
			if _, err := testDB.Exec(statement); err != nil {
				t.Fatalf("apply %s statement %q: %v", migration, statement, err)
			}
		}
	}

	accountID := mustUUID(t)
	token := "integration-location-token"
	tokenHash := sha256.Sum256([]byte(token))
	if _, err := testDB.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash)
		VALUES($1::uuid,'location-user','location-user','unused')`, accountID); err != nil { t.Fatal(err) }
	if _, err := testDB.Exec(`INSERT INTO account_sessions(token_hash,account_id,expires_at)
		VALUES($1,$2::uuid,now()+interval '1 hour')`, tokenHash[:], accountID); err != nil { t.Fatal(err) }
	if _, err := testDB.Exec(`INSERT INTO plans(id,name,monthly_price_kopecks,traffic_quota_bytes,is_active)
		VALUES('location-basic','Location Basic',1000,1000000,TRUE)`); err != nil { t.Fatal(err) }
	if _, err := testDB.Exec(`INSERT INTO subscriptions(id,account_id,plan_id,status,starts_at,ends_at,traffic_quota_bytes,billing_price_kopecks,plan_name_snapshot)
		VALUES($1::uuid,$2::uuid,'location-basic','active',now()-interval '1 day',now()+interval '30 days',1000000,1000,'Location Basic')`,
		mustUUID(t), accountID); err != nil { t.Fatal(err) }

	if _, err := testDB.Exec(`INSERT INTO regions(id,display_name,country_code,api_base_url,is_enabled,city,status,load_percent,maintenance)
		VALUES
		('de-fra','Germany — Frankfurt','DE','https://internal-fra.invalid',TRUE,'Frankfurt','available',35,FALSE),
		('nl-ams','Netherlands — Amsterdam','NL','https://internal-ams.invalid',TRUE,'Amsterdam','maintenance',NULL,TRUE)`); err != nil { t.Fatal(err) }
	if _, err := testDB.Exec(`INSERT INTO account_region_entitlements(account_id,region_id,is_enabled)
		VALUES($1::uuid,'de-fra',TRUE),($1::uuid,'nl-ams',FALSE)`, accountID); err != nil { t.Fatal(err) }

	store := &PostgresStore{db: testDB}
	result, err := store.ListLocations(token)
	if err != nil { t.Fatalf("list account locations: %v", err) }
	if len(result.Locations) != 1 {
		t.Fatalf("locations = %+v, want only one explicitly entitled region", result.Locations)
	}
	location := result.Locations[0]
	if location.ID != "de-fra" || location.CountryCode != "DE" || location.City != "Frankfurt" ||
		location.Status != "available" || location.LoadPercent == nil || *location.LoadPercent != 35 {
		t.Fatalf("unexpected public location: %+v", location)
	}
	if result.GeneratedAt.IsZero() { t.Fatal("generated_at must be set") }

	// The API-facing model intentionally contains no node address or credentials.
	encoded, err := json.Marshal(result)
	if err != nil { t.Fatal(err) }
	for _, forbidden := range []string{"internal-fra.invalid", "internal-ams.invalid", "api_base_url", "private_key"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("location response leaked %q: %s", forbidden, encoded)
		}
	}
}

func mustUUID(t *testing.T) string {
	t.Helper()
	id, err := newUUID()
	if err != nil { t.Fatal(err) }
	return id
}


func TestPostgresPendingTariffCancellationIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("ALEXHOST31_TEST_POSTGRES_DSN"))
	if dsn == "" { t.Skip("set ALEXHOST31_TEST_POSTGRES_DSN to run PostgreSQL integration tests") }
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil { t.Fatalf("open test database: %v", err) }
	defer adminDB.Close()
	adminDB.SetMaxOpenConns(1)
	if err := adminDB.Ping(); err != nil { t.Fatalf("connect to test database: %v", err) }
	schema := fmt.Sprintf("alexhost31_cancel_test_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil { t.Fatalf("create isolated schema: %v", err) }
	defer func(){ _, _ = adminDB.Exec("DROP SCHEMA " + schema + " CASCADE") }()
	config, err := pgx.ParseConfig(dsn)
	if err != nil { t.Fatalf("parse test database DSN: %v", err) }
	config.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*config)
	defer db.Close()
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	if err := db.Ping(); err != nil { t.Fatalf("connect isolated test pool: %v", err) }
	for _, migration := range []string{"001_account_core.sql","003_recurring_billing.sql","004_multiple_tariff_subscriptions.sql"} {
		raw, err := os.ReadFile(filepath.Join("..","migrations","postgres",migration))
		if err != nil { t.Fatal(err) }
		var lines []string
		for _, line := range strings.Split(string(raw),"\n") { if !strings.HasPrefix(strings.TrimSpace(line),"--") { lines=append(lines,line) } }
		for _, statement := range strings.Split(strings.Join(lines,"\n"),";") {
			statement=strings.TrimSpace(statement); if statement=="" { continue }
			if _,err:=db.Exec(statement);err!=nil { t.Fatalf("apply %s: %v",migration,err) }
		}
	}
	accountID,err:=newUUID();if err!=nil{t.Fatal(err)}
	token:="cancel-integration-token"
	hash:=sha256.Sum256([]byte(token))
	if _,err=db.Exec(`INSERT INTO accounts(id,username,username_normalized,password_hash) VALUES($1::uuid,'cancel','cancel','unused')`,accountID);err!=nil{t.Fatal(err)}
	if _,err=db.Exec(`INSERT INTO account_sessions(token_hash,account_id,expires_at) VALUES($1,$2::uuid,now()+interval '1 hour')`,hash[:],accountID);err!=nil{t.Fatal(err)}
	if _,err=db.Exec(`INSERT INTO plans(id,name,monthly_price_kopecks,is_active) VALUES('basic','Basic',1250,TRUE)`);err!=nil{t.Fatal(err)}
	if _,err=db.Exec(`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,reference_type,reference_id,description) VALUES($1::uuid,$2::uuid,'top_up',5000,'test_top_up','seed','test')`,mustUUID(t),accountID);err!=nil{t.Fatal(err)}
	store:=&PostgresStore{db:db}
	purchase,err:=store.PurchaseTariff(token,"basic","cancel-purchase-key-1",false)
	if err!=nil{t.Fatalf("purchase prepaid tariff: %v",err)}
	cancelled,err:=store.CancelPendingTariffPurchase(token,purchase.ID)
	if err!=nil{t.Fatalf("cancel pending purchase: %v",err)}
	if cancelled.Status!="cancelled" { t.Fatalf("status=%s, want cancelled",cancelled.Status) }
	replayed,err:=store.CancelPendingTariffPurchase(token,purchase.ID)
	if err!=nil{t.Fatalf("idempotent cancellation replay: %v",err)}
	if replayed.Status!="cancelled" { t.Fatalf("replay status=%s, want cancelled",replayed.Status) }
	var refunds int
	if err:=db.QueryRow(`SELECT COUNT(*) FROM account_ledger WHERE account_id=$1::uuid AND entry_type='refund' AND reference_type='tariff_purchase' AND reference_id=$2`,accountID,purchase.ID).Scan(&refunds);err!=nil{t.Fatal(err)}
	if refunds!=1 { t.Fatalf("refund ledger rows=%d, want exactly 1",refunds) }
	var refundAmount,balance int64
	if err:=db.QueryRow(`SELECT amount_kopecks FROM account_ledger WHERE account_id=$1::uuid AND entry_type='refund' AND reference_id=$2`,accountID,purchase.ID).Scan(&refundAmount);err!=nil{t.Fatal(err)}
	if refundAmount!=1250 { t.Fatalf("refund=%d, want 1250",refundAmount) }
	if err:=db.QueryRow(`SELECT SUM(amount_kopecks) FROM account_ledger WHERE account_id=$1::uuid`,accountID).Scan(&balance);err!=nil{t.Fatal(err)}
	if balance!=5000 { t.Fatalf("balance=%d, want original 5000",balance) }
	if _,err:=store.ActivateTariffPurchase(token,purchase.ID);err!=ErrTariffPurchaseCancelled { t.Fatalf("activation after cancellation=%v, want ErrTariffPurchaseCancelled",err) }

	// Exercise the real HTTP handler against PostgreSQL storage, including
	// authentication, route dispatch, response decoding, and idempotent replay.
	httpPurchase, err := store.PurchaseTariff(token, "basic", "http-cancel-key-0001", false)
	if err != nil { t.Fatalf("purchase for HTTP cancellation: %v", err) }
	handler := NewHTTPHandler(store)
	callCancel := func() (int, TariffPurchase) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/account/tariff-purchases/"+httpPurchase.ID+"/cancel", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		var body TariffPurchase
		if recorder.Code == http.StatusOK {
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil { t.Fatalf("decode HTTP cancellation response: %v", err) }
		}
		return recorder.Code, body
	}
	status, httpCancelled := callCancel()
	if status != http.StatusOK || httpCancelled.ID != httpPurchase.ID || httpCancelled.Status != "cancelled" {
		t.Fatalf("HTTP cancellation status=%d body=%+v, want 200 cancelled purchase", status, httpCancelled)
	}
	replayStatus, httpReplay := callCancel()
	if replayStatus != http.StatusOK || httpReplay.ID != httpPurchase.ID || httpReplay.Status != "cancelled" {
		t.Fatalf("HTTP cancellation replay status=%d body=%+v, want 200 cancelled purchase", replayStatus, httpReplay)
	}
	unauthorized := httptest.NewRecorder()
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/v1/account/tariff-purchases/"+httpPurchase.ID+"/cancel", nil)
	handler.ServeHTTP(unauthorized, unauthReq)
	if unauthorized.Code != http.StatusUnauthorized { t.Fatalf("unauthorized HTTP cancellation status=%d, want 401", unauthorized.Code) }

	activated,err:=store.PurchaseTariff(token,"basic","active-purchase-key-2",true)
	if err!=nil{t.Fatal(err)}
	if _,err:=store.CancelPendingTariffPurchase(token,activated.ID);err!=ErrTariffPurchaseAlreadyActivated { t.Fatalf("cancel activated purchase=%v, want ErrTariffPurchaseAlreadyActivated",err) }

	// Two independent PostgreSQL connections race to cancel the same purchase.
	// The account/purchase row locks and unique ledger reference must permit
	// exactly one refund while making the competing request an idempotent replay.
	racePurchase, err := store.PurchaseTariff(token, "basic", "cancel-race-key-01", false)
	if err != nil { t.Fatalf("purchase for concurrent cancellation: %v", err) }
	start := make(chan struct{})
	results := make(chan error, 2)
	var racers sync.WaitGroup
	for i := 0; i < 2; i++ {
		racers.Add(1)
		go func() {
			defer racers.Done()
			<-start
			_, cancelErr := (&PostgresStore{db: db}).CancelPendingTariffPurchase(token, racePurchase.ID)
			results <- cancelErr
		}()
	}
	close(start)
	racers.Wait()
	close(results)
	for cancelErr := range results {
		if cancelErr != nil { t.Errorf("concurrent cancellation returned error: %v", cancelErr) }
	}
	var raceRefunds int
	if err := db.QueryRow(`SELECT COUNT(*) FROM account_ledger WHERE account_id=$1::uuid AND entry_type='refund' AND reference_type='tariff_purchase' AND reference_id=$2`, accountID, racePurchase.ID).Scan(&raceRefunds); err != nil { t.Fatal(err) }
	if raceRefunds != 1 { t.Fatalf("concurrent cancellation created %d refund rows, want exactly 1", raceRefunds) }

	// Exercise the combined multi-purchase workflow: cancelling a middle item
	// must remove it from the FIFO activation queue without affecting neighbors.
	queueFirst, err := store.PurchaseTariff(token, "basic", "queue-first-0001", false)
	if err != nil { t.Fatalf("purchase first queued tariff: %v", err) }
	time.Sleep(10 * time.Millisecond)
	queueMiddle, err := store.PurchaseTariff(token, "basic", "queue-middle-001", false)
	if err != nil { t.Fatalf("purchase middle queued tariff: %v", err) }
	time.Sleep(10 * time.Millisecond)
	queueLast, err := store.PurchaseTariff(token, "basic", "queue-last-00001", false)
	if err != nil { t.Fatalf("purchase last queued tariff: %v", err) }

	if _, err := store.ActivateTariffPurchase(token, queueLast.ID); err != ErrTariffPurchaseNotNext {
		t.Fatalf("activate last queued tariff before earlier purchases: %v, want ErrTariffPurchaseNotNext", err)
	}
	cancelledMiddle, err := store.CancelPendingTariffPurchase(token, queueMiddle.ID)
	if err != nil { t.Fatalf("cancel middle queued tariff: %v", err) }
	if cancelledMiddle.Status != "cancelled" { t.Fatalf("middle status=%s, want cancelled", cancelledMiddle.Status) }

	listed, err := store.ListAccountTariffs(token)
	if err != nil { t.Fatalf("list tariffs after middle cancellation: %v", err) }
	if len(listed.PendingPurchases) != 2 {
		t.Fatalf("pending purchases after cancellation=%d, want 2", len(listed.PendingPurchases))
	}
	pendingIDs := map[string]bool{}
	for _, item := range listed.PendingPurchases { pendingIDs[item.ID] = true }
	if !pendingIDs[queueFirst.ID] || !pendingIDs[queueLast.ID] || pendingIDs[queueMiddle.ID] {
		t.Fatalf("unexpected pending queue after cancellation: %+v", listed.PendingPurchases)
	}
	var historyHasCancelled bool
	for _, item := range listed.PurchaseHistory {
		if item.ID == queueMiddle.ID && item.Status == "cancelled" { historyHasCancelled = true }
	}
	if !historyHasCancelled { t.Fatal("cancelled middle purchase is missing from purchase history") }

	if _, err := store.ActivateTariffPurchase(token, queueLast.ID); err != ErrTariffPurchaseNotNext {
		t.Fatalf("activate last queued tariff while first remains pending: %v, want ErrTariffPurchaseNotNext", err)
	}
	activatedFirst, err := store.ActivateTariffPurchase(token, queueFirst.ID)
	if err != nil { t.Fatalf("activate first remaining queued tariff: %v", err) }
	if activatedFirst.Status != "activated" { t.Fatalf("first status=%s, want activated", activatedFirst.Status) }
	activatedLast, err := store.ActivateTariffPurchase(token, queueLast.ID)
	if err != nil { t.Fatalf("activate last remaining queued tariff: %v", err) }
	if activatedLast.Status != "activated" { t.Fatalf("last status=%s, want activated", activatedLast.Status) }

	listed, err = store.ListAccountTariffs(token)
	if err != nil { t.Fatalf("list tariffs after remaining activations: %v", err) }
	if len(listed.PendingPurchases) != 0 { t.Fatalf("pending purchases after activating remaining queue=%d, want 0", len(listed.PendingPurchases)) }
	var finalBalance int64
	if err := db.QueryRow(`SELECT SUM(amount_kopecks) FROM account_ledger WHERE account_id=$1::uuid`, accountID).Scan(&finalBalance); err != nil { t.Fatal(err) }
	if finalBalance != 1250 { t.Fatalf("balance after queued cancellation and activations=%d, want 1250", finalBalance) }
}
