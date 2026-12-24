package accountapi

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestPostgresDeviceBillingRecoversAfterTopUpAndDoesNotDoubleCharge(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, token := createDeviceIntegrationAccount(t, store, extraDeviceMonthlyKopecks)

	for i := 0; i < includedDeviceCount; i++ {
		key := fmt.Sprintf("billing-free-device-%02d", i)
		if _, err := store.RegisterDevice(token, key, fmt.Sprintf("Free device %02d", i), "android"); err != nil {
			t.Fatalf("register included device %d: %v", i+1, err)
		}
	}

	paid, err := store.RegisterDevice(token, "billing-paid-device-key-0001", "Paid device", "android")
	if err != nil {
		t.Fatalf("register paid device: %v", err)
	}
	dueAt := time.Now().UTC().Add(-time.Hour)
	if _, err := store.db.Exec(
		"UPDATE account_devices SET billing_period_ends_at=$1,billing_status='active' WHERE id=$2::uuid AND account_id=$3::uuid",
		dueAt, paid.ID, accountID,
	); err != nil {
		t.Fatalf("expire paid device period: %v", err)
	}
	// PostgreSQL stores timestamptz at microsecond precision; compare against
	// the persisted value rather than the original nanosecond Go timestamp.
	if err := store.db.QueryRow(
		"SELECT billing_period_ends_at FROM account_devices WHERE id=$1::uuid", paid.ID,
	).Scan(&dueAt); err != nil {
		t.Fatalf("read persisted expired period: %v", err)
	}

	now := time.Now().UTC()
	first, err := store.ProcessDueBilling(context.Background(), now)
	if err != nil {
		t.Fatalf("process unpaid device period: %v", err)
	}
	if first.DevicePeriodsCharged != 0 || first.DevicesPastDue != 1 {
		t.Fatalf("first billing report = %+v, want one past-due device and no charge", first)
	}

	var status string
	var periodEnd time.Time
	if err := store.db.QueryRow(
		"SELECT billing_status,billing_period_ends_at FROM account_devices WHERE id=$1::uuid",
		paid.ID,
	).Scan(&status, &periodEnd); err != nil {
		t.Fatalf("read past-due device: %v", err)
	}
	if status != "past_due" || !periodEnd.Equal(dueAt) {
		t.Fatalf("after failed renewal status=%q period_end=%s, want past_due and unchanged %s", status, periodEnd, dueAt)
	}

	topUpID, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(
		`INSERT INTO account_ledger(id,account_id,entry_type,amount_kopecks,currency,reference_type,reference_id,description)
		 VALUES($1::uuid,$2::uuid,'top_up',$3,'RUB','test_device_billing_top_up',$4,'Device billing recovery test')`,
		topUpID, accountID, extraDeviceMonthlyKopecks, topUpID,
	); err != nil {
		t.Fatalf("top up account balance: %v", err)
	}

	second, err := store.ProcessDueBilling(context.Background(), now)
	if err != nil {
		t.Fatalf("process renewed device period after top-up: %v", err)
	}
	if second.DevicePeriodsCharged != 1 || second.DevicesPastDue != 0 {
		t.Fatalf("recovery billing report = %+v, want one charged period and no past-due devices", second)
	}

	if err := store.db.QueryRow(
		"SELECT billing_status,billing_period_ends_at FROM account_devices WHERE id=$1::uuid",
		paid.ID,
	).Scan(&status, &periodEnd); err != nil {
		t.Fatalf("read recovered device: %v", err)
	}
	if status != "active" {
		t.Fatalf("recovered device status=%q, want active", status)
	}
	if !periodEnd.After(now) {
		t.Fatalf("recovered billing period ends at %s, want a future date", periodEnd)
	}

	third, err := store.ProcessDueBilling(context.Background(), now)
	if err != nil {
		t.Fatalf("repeat billing pass: %v", err)
	}
	if third.DevicePeriodsCharged != 0 || third.DevicesPastDue != 0 {
		t.Fatalf("repeat billing report = %+v, want no second charge", third)
	}

	var charges int
	var balance int64
	if err := store.db.QueryRow(
		"SELECT count(*) FROM account_ledger WHERE account_id=$1::uuid AND entry_type='extra_device_charge'",
		accountID,
	).Scan(&charges); err != nil {
		t.Fatalf("count device charges: %v", err)
	}
	if err := store.db.QueryRow(
		"SELECT COALESCE(sum(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid",
		accountID,
	).Scan(&balance); err != nil {
		t.Fatalf("read final balance: %v", err)
	}
	if charges != 2 {
		t.Fatalf("device charge entries=%d, want activation plus exactly one renewal", charges)
	}
	if balance != 0 {
		t.Fatalf("final balance=%d kopecks, want 0", balance)
	}
}
