package accountapi

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

const deviceIntegrationPassword = "correct-horse-battery-42"

func createDeviceIntegrationAccount(t *testing.T, store *PostgresStore, initialBalance int64) (string, string) {
	t.Helper()

	_, username := uniqueRegistrationIdentity(t)
	if err := store.CreateUser(username, deviceIntegrationPassword); err != nil {
		t.Fatal(err)
	}
	token, err := store.Authenticate(username, deviceIntegrationPassword)
	if err != nil {
		t.Fatal(err)
	}
	accountID, err := store.AccountIDForToken(token)
	if err != nil {
		t.Fatal(err)
	}

	if initialBalance != 0 {
		entryID, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.db.Exec(`
			INSERT INTO account_ledger(
				id, account_id, entry_type, amount_kopecks, currency,
				reference_type, reference_id, description
			) VALUES($1::uuid, $2::uuid, 'top_up', $3, 'RUB', 'test_device_top_up', $4, 'Device integration test balance')
		`, entryID, accountID, initialBalance, entryID)
		if err != nil {
			t.Fatalf("seed account balance: %v", err)
		}
	}

	t.Cleanup(func() {
		_, _ = store.db.Exec("DELETE FROM account_ledger WHERE account_id=$1::uuid", accountID)
		_, _ = store.db.Exec("DELETE FROM accounts WHERE id=$1::uuid", accountID)
	})
	return accountID, token
}

func TestPostgresDeviceRegistrationEnforcesFiftyLimitUnderConcurrency(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, token := createDeviceIntegrationAccount(t, store, 45*extraDeviceMonthlyKopecks)

	const contenders = 51
	start := make(chan struct{})
	results := make(chan error, contenders)
	var wg sync.WaitGroup

	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			key := fmt.Sprintf("device-key-%02d-unique", index)
			_, err := store.RegisterDevice(token, key, fmt.Sprintf("Device %02d", index), "android")
			results <- err
		}(i)
	}

	close(start)
	wg.Wait()
	close(results)

	successes, limitReached := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrDeviceLimitReached):
			limitReached++
		default:
			t.Errorf("unexpected concurrent registration error: %v", err)
		}
	}

	if successes != maximumDeviceCount {
		t.Fatalf("successful registrations=%d, want %d", successes, maximumDeviceCount)
	}
	if limitReached != contenders-maximumDeviceCount {
		t.Fatalf("limit rejections=%d, want %d", limitReached, contenders-maximumDeviceCount)
	}

	var activeDevices, paidCharges int
	var balance int64
	if err := store.db.QueryRow(
		"SELECT count(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL",
		accountID,
	).Scan(&activeDevices); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(
		"SELECT count(*) FROM account_ledger WHERE account_id=$1::uuid AND entry_type='extra_device_charge'",
		accountID,
	).Scan(&paidCharges); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(
		"SELECT COALESCE(sum(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid",
		accountID,
	).Scan(&balance); err != nil {
		t.Fatal(err)
	}

	if activeDevices != maximumDeviceCount {
		t.Fatalf("active devices=%d, want %d", activeDevices, maximumDeviceCount)
	}
	if paidCharges != maximumDeviceCount-includedDeviceCount {
		t.Fatalf("paid device charges=%d, want %d", paidCharges, maximumDeviceCount-includedDeviceCount)
	}
	if balance != 0 {
		t.Fatalf("remaining balance=%d kopecks, want 0", balance)
	}
}

func TestPostgresDeviceRegistrationDoesNotChargeAnExistingDeviceTwice(t *testing.T) {
	store := openRegistrationIntegrationStore(t)
	accountID, token := createDeviceIntegrationAccount(t, store, extraDeviceMonthlyKopecks)

	for i := 0; i < includedDeviceCount; i++ {
		key := fmt.Sprintf("free-device-key-%02d", i)
		if _, err := store.RegisterDevice(token, key, fmt.Sprintf("Free device %02d", i), "android"); err != nil {
			t.Fatalf("register included device %d: %v", i+1, err)
		}
	}

	const paidDeviceKey = "same-paid-device-key-0001"
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := store.RegisterDevice(token, paidDeviceKey, "Paid device", "android"); err != nil {
			t.Fatalf("register paid device attempt %d: %v", attempt+1, err)
		}
	}

	var activeDevices, paidCharges int
	var balance int64
	if err := store.db.QueryRow(
		"SELECT count(*) FROM account_devices WHERE account_id=$1::uuid AND revoked_at IS NULL",
		accountID,
	).Scan(&activeDevices); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(
		"SELECT count(*) FROM account_ledger WHERE account_id=$1::uuid AND entry_type='extra_device_charge'",
		accountID,
	).Scan(&paidCharges); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(
		"SELECT COALESCE(sum(amount_kopecks),0) FROM account_ledger WHERE account_id=$1::uuid",
		accountID,
	).Scan(&balance); err != nil {
		t.Fatal(err)
	}

	if activeDevices != includedDeviceCount+1 {
		t.Fatalf("active devices=%d, want %d", activeDevices, includedDeviceCount+1)
	}
	if paidCharges != 1 {
		t.Fatalf("paid device charges=%d, want exactly 1", paidCharges)
	}
	if balance != 0 {
		t.Fatalf("remaining balance=%d kopecks, want 0", balance)
	}
}
