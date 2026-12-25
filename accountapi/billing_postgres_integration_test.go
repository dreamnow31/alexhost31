package accountapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"
)

type billingIntegrationFixture struct {
	accountID      string
	planID         string
	subscriptionID string
	deviceID       string
	periodEnd      time.Time
}

func createBillingIntegrationFixture(t *testing.T, store *PostgresStore, balance int64) billingIntegrationFixture {
	t.Helper()
	accountID, err := newUUID()
	if err != nil { t.Fatal(err) }
	subscriptionID, err := newUUID()
	if err != nil { t.Fatal(err) }
	deviceID, err := newUUID()
	if err != nil { t.Fatal(err) }
	ledgerID, err := newUUID()
	if err != nil { t.Fatal(err) }

	compact := strings.ReplaceAll(accountID, "-", "")
	username := "billing" + compact[:18]
	planID := fmt.Sprintf("billing-%s", compact[:18])
	periodEnd := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	deviceHash := sha256.Sum256([]byte("billing-device-" + compact))

	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM account_ledger WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM account_devices WHERE id=$1::uuid", deviceID)
		_, _ = store.db.Exec("DELETE FROM subscriptions WHERE id=$1::uuid", subscriptionID)
		_, _ = store.db.Exec("DELETE FROM accounts WHERE id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM plans WHERE id=$1", planID)
	})

	if _, err := store.db.Exec(`
		INSERT INTO accounts(id, username, username_normalized, password_hash)
		VALUES($1::uuid, $2, $2, 'integration-test-hash')`, accountID, username); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO plans(id, name, monthly_price_kopecks)
		VALUES($1, 'Billing integration plan', 1000)`, planID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO subscriptions(id, account_id, plan_id, status, starts_at, ends_at)
		VALUES($1::uuid, $2::uuid, $3, 'active', now() - interval '2 months', $4)`,
		subscriptionID, accountID, planID, periodEnd); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO account_devices(
			id, account_id, device_key_hash, display_name, platform,
			billing_period_ends_at, billing_status
		) VALUES($1::uuid, $2::uuid, $3, 'Billing integration device', 'android', $4, 'active')`,
		deviceID, accountID, deviceHash[:], periodEnd); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO account_ledger(
			id, account_id, entry_type, amount_kopecks, currency,
			reference_type, reference_id, description
		) VALUES($1::uuid, $2::uuid, 'top_up', $3, 'RUB', 'billing_test', $4, 'Integration test balance')`,
		ledgerID, accountID, balance, accountID); err != nil {
		t.Fatal(err)
	}
	return billingIntegrationFixture{
		accountID: accountID, planID: planID, subscriptionID: subscriptionID,
		deviceID: deviceID, periodEnd: periodEnd,
	}
}

func TestPostgresBillingIntegrationChargesDuePeriodsOnce(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createBillingIntegrationFixture(t, store, 5000)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	now := time.Now().UTC()
	report, err := store.ProcessDueBilling(ctx, now)
	if err != nil { t.Fatal(err) }
	if report.AccountsProcessed != 1 || report.SubscriptionPeriodsCharged != 1 ||
		report.DevicePeriodsCharged != 1 || report.SubscriptionPeriodsPastDue != 0 || report.DevicesPastDue != 0 {
		t.Fatalf("unexpected billing report: %+v", report)
	}

	var balance int64
	if err := store.db.QueryRow("SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid", fixture.accountID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 2000 { t.Fatalf("remaining balance=%d kopecks, want 2000", balance) }

	var subscriptionStatus, deviceStatus string
	var subscriptionEnd, deviceEnd time.Time
	if err := store.db.QueryRow("SELECT status, ends_at FROM subscriptions WHERE id=$1::uuid", fixture.subscriptionID).Scan(&subscriptionStatus, &subscriptionEnd); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT billing_status, billing_period_ends_at FROM account_devices WHERE id=$1::uuid", fixture.deviceID).Scan(&deviceStatus, &deviceEnd); err != nil {
		t.Fatal(err)
	}
	if subscriptionStatus != "active" || !subscriptionEnd.After(now) {
		t.Fatalf("subscription not renewed: status=%q ends_at=%s", subscriptionStatus, subscriptionEnd)
	}
	if deviceStatus != "active" || !deviceEnd.After(now) {
		t.Fatalf("device not renewed: status=%q ends_at=%s", deviceStatus, deviceEnd)
	}

	retryReport, err := store.ProcessDueBilling(ctx, now.Add(time.Minute))
	if err != nil { t.Fatal(err) }
	if retryReport.AccountsProcessed != 0 || retryReport.SubscriptionPeriodsCharged != 0 || retryReport.DevicePeriodsCharged != 0 {
		t.Fatalf("second pass charged a period twice: %+v", retryReport)
	}
	var chargeCount int
	if err := store.db.QueryRow(`
		SELECT count(*) FROM account_ledger
		WHERE account_id=$1::uuid AND entry_type IN ('subscription_charge','extra_device_charge')`, fixture.accountID).Scan(&chargeCount); err != nil {
		t.Fatal(err)
	}
	if chargeCount != 2 { t.Fatalf("charge entries=%d, want exactly 2", chargeCount) }
}

func TestPostgresBillingIntegrationMarksUnfundedPeriodsPastDueWithoutCharging(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	fixture := createBillingIntegrationFixture(t, store, 500)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	report, err := store.ProcessDueBilling(ctx, time.Now().UTC())
	if err != nil { t.Fatal(err) }
	if report.AccountsProcessed != 1 || report.SubscriptionPeriodsPastDue != 1 || report.DevicesPastDue != 1 ||
		report.SubscriptionPeriodsCharged != 0 || report.DevicePeriodsCharged != 0 {
		t.Fatalf("unexpected past-due report: %+v", report)
	}

	var subscriptionStatus, deviceStatus string
	var subscriptionEnd, deviceEnd time.Time
	if err := store.db.QueryRow("SELECT status, ends_at FROM subscriptions WHERE id=$1::uuid", fixture.subscriptionID).Scan(&subscriptionStatus, &subscriptionEnd); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow("SELECT billing_status, billing_period_ends_at FROM account_devices WHERE id=$1::uuid", fixture.deviceID).Scan(&deviceStatus, &deviceEnd); err != nil {
		t.Fatal(err)
	}
	if subscriptionStatus != "past_due" || !subscriptionEnd.Equal(fixture.periodEnd) {
		t.Fatalf("unfunded subscription changed unexpectedly: status=%q ends_at=%s", subscriptionStatus, subscriptionEnd)
	}
	if deviceStatus != "past_due" || !deviceEnd.Equal(fixture.periodEnd) {
		t.Fatalf("unfunded device changed unexpectedly: status=%q ends_at=%s", deviceStatus, deviceEnd)
	}
	var balance int64
	if err := store.db.QueryRow("SELECT COALESCE(SUM(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid", fixture.accountID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 500 { t.Fatalf("balance=%d kopecks, want unchanged 500", balance) }
	var chargeCount int
	if err := store.db.QueryRow(`
		SELECT count(*) FROM account_ledger
		WHERE account_id=$1::uuid AND entry_type IN ('subscription_charge','extra_device_charge')`, fixture.accountID).Scan(&chargeCount); err != nil {
		t.Fatal(err)
	}
	if chargeCount != 0 { t.Fatalf("unfunded charge entries=%d, want 0", chargeCount) }
}
