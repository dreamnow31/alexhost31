package accountapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func insertYooMoneyIntegrationPayment(t *testing.T, store *PostgresStore, accountID, key string, amount int64) string {
	t.Helper()
	id, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Exec(`
		INSERT INTO payments(id,account_id,provider,idempotency_key,amount_kopecks,currency,status)
		VALUES($1::uuid,$2::uuid,'yoomoney',$3,$4,'RUB','pending')`,
		id, accountID, key, amount)
	if err != nil {
		t.Fatalf("insert pending YooMoney payment: %v", err)
	}
	return id
}

func yooMoneyIntegrationNotification(paymentID, operationID, payload string, amount int64) YooMoneyNotification {
	payloadHash := sha256.Sum256([]byte(payload))
	return YooMoneyNotification{
		NotificationType: "card-incoming",
		OperationID: operationID,
		AmountKopecks: amount,
		WithdrawAmountKopecks: amount,
		Currency: "643",
		Label: "AH31" + strings.ReplaceAll(paymentID, "-", ""),
		PayloadSHA256: payloadHash[:],
	}
}

func cleanupYooMoneyIntegrationData(t *testing.T, store *PostgresStore, accountID string, paymentIDs, operationIDs []string) {
	t.Helper()
	t.Cleanup(func() {
		for _, operationID := range operationIDs {
			_, _ = store.db.Exec("DELETE FROM payment_webhook_events WHERE provider='yoomoney' AND provider_event_id=$1", operationID)
		}
		for _, paymentID := range paymentIDs {
			_, _ = store.db.Exec("DELETE FROM payments WHERE id=$1::uuid", paymentID)
		}
		_, _ = store.db.Exec("DELETE FROM account_audit_events WHERE account_id=$1::uuid", accountID)
	})
}

func TestPostgresYooMoneyDuplicateNotificationsAreIdempotentAndConflictsRejected(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, _ := createDeviceIntegrationAccount(t, store, 0)
	firstID := insertYooMoneyIntegrationPayment(t, store, accountID, "yoomoney-duplicate-0001", 2500)
	secondID := insertYooMoneyIntegrationPayment(t, store, accountID, "yoomoney-duplicate-0002", 2500)
	const operationID = "yoomoney-operation-duplicate-001"
	cleanupYooMoneyIntegrationData(t, store, accountID, []string{firstID, secondID}, []string{operationID})

	notification := yooMoneyIntegrationNotification(firstID, operationID, "signed-payload-for-first-payment", 2500)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var duplicateWG sync.WaitGroup
	for i := 0; i < 2; i++ {
		duplicateWG.Add(1)
		go func() {
			defer duplicateWG.Done()
			<-start
			errs <- store.ConfirmYooMoneyPayment(notification)
		}()
	}
	close(start)
	duplicateWG.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent duplicate notification: %v", err)
		}
	}
	alteredRetry := yooMoneyIntegrationNotification(firstID, operationID, "altered-payload-for-same-payment", 2500)
	if err := store.ConfirmYooMoneyPayment(alteredRetry); !errors.Is(err, ErrPaymentMismatch) {
		t.Fatalf("confirmed payment with altered duplicate payload error=%v, want ErrPaymentMismatch", err)
	}

	var topUps int
	var credited int64
	if err := store.db.QueryRow(`
		SELECT count(*),COALESCE(sum(amount_kopecks),0)
		FROM account_ledger WHERE account_id=$1::uuid AND entry_type='top_up' AND reference_type='payment'`,
		accountID).Scan(&topUps, &credited); err != nil {
		t.Fatal(err)
	}
	if topUps != 1 || credited != 2500 {
		t.Fatalf("duplicate webhook credited %d rows / %d kopecks, want 1 / 2500", topUps, credited)
	}

	conflicting := yooMoneyIntegrationNotification(secondID, operationID, "different-signed-payload-for-second-payment", 2500)
	if err := store.ConfirmYooMoneyPayment(conflicting); !errors.Is(err, ErrPaymentMismatch) {
		t.Fatalf("reused operation ID with different payload error=%v, want ErrPaymentMismatch", err)
	}
	var secondStatus string
	if err := store.db.QueryRow("SELECT status FROM payments WHERE id=$1::uuid", secondID).Scan(&secondStatus); err != nil {
		t.Fatal(err)
	}
	if secondStatus != "pending" {
		t.Fatalf("conflicting payment status=%q, want pending", secondStatus)
	}
	if err := store.db.QueryRow(`
		SELECT count(*) FROM account_ledger
		WHERE account_id=$1::uuid AND entry_type='top_up' AND reference_type='payment'`, accountID).Scan(&topUps); err != nil {
		t.Fatal(err)
	}
	if topUps != 1 {
		t.Fatalf("conflicting event created additional top-up, count=%d", topUps)
	}
}

func TestPostgresConcurrentBillingAndYooMoneyTopUpRecoverExactlyOnce(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, token := createDeviceIntegrationAccount(t, store, extraDeviceMonthlyKopecks)

	for i := 0; i < includedDeviceCount; i++ {
		key := fmt.Sprintf("concurrent-billing-free-%02d", i)
		if _, err := store.RegisterDevice(token, key, fmt.Sprintf("Free device %02d", i), "android"); err != nil {
			t.Fatalf("register included device %d: %v", i+1, err)
		}
	}
	paid, err := store.RegisterDevice(token, "concurrent-billing-paid-device", "Paid device", "android")
	if err != nil {
		t.Fatalf("register paid device: %v", err)
	}
	dueAt := time.Now().UTC().Add(-time.Hour)
	if _, err := store.db.Exec(`
		UPDATE account_devices SET billing_period_ends_at=$1,billing_status='active'
		WHERE id=$2::uuid AND account_id=$3::uuid`, dueAt, paid.ID, accountID); err != nil {
		t.Fatalf("expire paid device period: %v", err)
	}
	if err := store.db.QueryRow("SELECT billing_period_ends_at FROM account_devices WHERE id=$1::uuid", paid.ID).Scan(&dueAt); err != nil {
		t.Fatal(err)
	}

	paymentID := insertYooMoneyIntegrationPayment(t, store, accountID, "yoomoney-concurrent-topup-01", extraDeviceMonthlyKopecks)
	const operationID = "yoomoney-operation-concurrent-001"
	cleanupYooMoneyIntegrationData(t, store, accountID, []string{paymentID}, []string{operationID})
	notification := yooMoneyIntegrationNotification(paymentID, operationID, "concurrent-topup-payload", extraDeviceMonthlyKopecks)

	start := make(chan struct{})
	type outcome struct {
		report BillingReport
		err error
	}
	billingResults := make(chan outcome, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			report, err := store.ProcessDueBilling(context.Background(), time.Now().UTC())
			billingResults <- outcome{report: report, err: err}
		}()
	}
	paymentResult := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		paymentResult <- store.ConfirmYooMoneyPayment(notification)
	}()

	close(start)
	wg.Wait()
	close(billingResults)

	concurrentCharges := 0
	for result := range billingResults {
		if result.err != nil {
			t.Fatalf("concurrent billing pass: %v", result.err)
		}
		concurrentCharges += result.report.DevicePeriodsCharged
	}
	if err := <-paymentResult; err != nil {
		t.Fatalf("concurrent payment confirmation: %v", err)
	}

	// A top-up racing with a billing pass may arrive just after the pass has
	// marked the period past due. A subsequent pass must recover it exactly once.
	recovery, err := store.ProcessDueBilling(context.Background(), time.Now().UTC())
	if err != nil {
		t.Fatalf("billing recovery after concurrent top-up: %v", err)
	}
	concurrentCharges += recovery.DevicePeriodsCharged

	var status string
	var periodEnd time.Time
	if err := store.db.QueryRow(`
		SELECT billing_status,billing_period_ends_at FROM account_devices WHERE id=$1::uuid`, paid.ID).Scan(&status, &periodEnd); err != nil {
		t.Fatal(err)
	}
	if status != "active" || !periodEnd.After(dueAt) {
		t.Fatalf("device after concurrent top-up: status=%q period_end=%s, want active with renewed period after %s", status, periodEnd, dueAt)
	}
	if concurrentCharges != 1 {
		t.Fatalf("renewal charges across concurrent and recovery passes=%d, want exactly 1", concurrentCharges)
	}

	var activationAndRenewal, topUps int
	var balance int64
	if err := store.db.QueryRow(`
		SELECT count(*) FROM account_ledger
		WHERE account_id=$1::uuid AND entry_type='extra_device_charge'`, accountID).Scan(&activationAndRenewal); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`
		SELECT count(*) FROM account_ledger
		WHERE account_id=$1::uuid AND entry_type='top_up' AND reference_type='payment'`, accountID).Scan(&topUps); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT COALESCE(sum(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid", accountID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if activationAndRenewal != 2 || topUps != 1 || balance != 0 {
		t.Fatalf("ledger after concurrent billing: device charges=%d top-ups=%d balance=%d; want 2, 1, 0", activationAndRenewal, topUps, balance)
	}
}
