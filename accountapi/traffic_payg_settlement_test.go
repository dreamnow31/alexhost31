package accountapi

import (
	"math"
	"testing"
)

func TestCalculateTrafficPaygChargeUsesDecimalGBAndCarriesFractions(t *testing.T) {
	tests := []struct {
		name      string
		bytes     int64
		price     int64
		remainder int64
		wantCharge int64
		wantRemainder int64
	}{
		{name: "one decimal gigabyte", bytes: 1_000_000_000, price: 1000, wantCharge: 1000},
		{name: "half decimal gigabyte", bytes: 500_000_000, price: 1000, wantCharge: 500},
		{name: "fractional kopeck", bytes: 1, price: 1000, wantRemainder: 1000},
		{name: "fractional remainder completes one kopeck", bytes: 999_999, price: 1000, remainder: 1000, wantCharge: 1},
		{name: "remainder survives price change", bytes: 1, price: 2000, remainder: 1000, wantRemainder: 3000},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			charge, remainder, err := calculateTrafficPaygCharge(test.bytes, test.price, test.remainder)
			if err != nil { t.Fatal(err) }
			if charge != test.wantCharge || remainder != test.wantRemainder {
				t.Fatalf("charge=%d remainder=%d, want charge=%d remainder=%d", charge, remainder, test.wantCharge, test.wantRemainder)
			}
		})
	}
}

func TestCalculateTrafficPaygChargeIsIndependentOfSnapshotSplitting(t *testing.T) {
	oneCharge, oneRemainder, err := calculateTrafficPaygCharge(1_000_000_000, 1375, 0)
	if err != nil { t.Fatal(err) }
	firstCharge, remainder, err := calculateTrafficPaygCharge(333_333_333, 1375, 0)
	if err != nil { t.Fatal(err) }
	secondCharge, remainder, err := calculateTrafficPaygCharge(333_333_333, 1375, remainder)
	if err != nil { t.Fatal(err) }
	thirdCharge, remainder, err := calculateTrafficPaygCharge(333_333_334, 1375, remainder)
	if err != nil { t.Fatal(err) }
	if firstCharge+secondCharge+thirdCharge != oneCharge || remainder != oneRemainder {
		t.Fatalf("split charge=%d remainder=%d, one-shot charge=%d remainder=%d", firstCharge+secondCharge+thirdCharge, remainder, oneCharge, oneRemainder)
	}
}

func TestCalculateTrafficPaygChargeHandlesMaximumCounters(t *testing.T) {
	charge, remainder, err := calculateTrafficPaygCharge(math.MaxInt64, 1_000_000_000, 0)
	if err != nil { t.Fatal(err) }
	if charge != math.MaxInt64 || remainder != 0 {
		t.Fatalf("maximum charge=%d remainder=%d", charge, remainder)
	}
	if _, _, err := calculateTrafficPaygCharge(-1, 1000, 0); err == nil {
		t.Fatal("negative byte count was accepted")
	}
	if _, _, err := calculateTrafficPaygCharge(1, 1_000_000_001, 0); err == nil {
		t.Fatal("price above policy maximum was accepted")
	}
	if _, _, err := calculateTrafficPaygCharge(1, 1000, trafficPaygBytesPerGB); err == nil {
		t.Fatal("invalid fractional remainder was accepted")
	}
}

func TestTrafficPaygChargeAndDebtNeverMakesBalanceNegative(t *testing.T) {
	tests := []struct {
		name string
		balance, outstanding, newCharge int64
		wantCharge, wantDebt int64
	}{
		{name: "full payment", balance: 1500, outstanding: 500, newCharge: 1000, wantCharge: 1500},
		{name: "partial payment", balance: 500, outstanding: 200, newCharge: 1000, wantCharge: 500, wantDebt: 700},
		{name: "no balance", balance: 0, outstanding: 0, newCharge: 1000, wantDebt: 1000},
		{name: "negative balance fails closed", balance: -10, outstanding: 20, newCharge: 30, wantDebt: 50},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			charge, debt, err := trafficPaygChargeAndDebt(test.balance, test.outstanding, test.newCharge)
			if err != nil { t.Fatal(err) }
			if charge != test.wantCharge || debt != test.wantDebt {
				t.Fatalf("charge=%d debt=%d, want charge=%d debt=%d", charge, debt, test.wantCharge, test.wantDebt)
			}
			if charge > test.balance && test.balance > 0 {
				t.Fatalf("charge %d exceeds available balance %d", charge, test.balance)
			}
		})
	}
	if _, _, err := trafficPaygChargeAndDebt(0, math.MaxInt64, 1); err == nil {
		t.Fatal("outstanding debt overflow was accepted")
	}
}

func TestTrafficPaygShouldBeActive(t *testing.T) {
	tests := []struct {
		name string
		accountActive, subscriptionActive, policyEnabled bool
		balance, debt int64
		want bool
	}{
		{name: "active subscription", accountActive: true, subscriptionActive: true, want: true},
		{name: "inactive account", accountActive: false, subscriptionActive: true, policyEnabled: true, balance: 100, want: false},
		{name: "funded PAYG", accountActive: true, policyEnabled: true, balance: 1, want: true},
		{name: "disabled policy", accountActive: true, balance: 100, want: false},
		{name: "empty balance", accountActive: true, policyEnabled: true, want: false},
		{name: "outstanding debt", accountActive: true, policyEnabled: true, balance: 100, debt: 1, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := trafficPaygShouldBeActive(test.accountActive, test.subscriptionActive, test.policyEnabled, test.balance, test.debt)
			if got != test.want { t.Fatalf("got %v, want %v", got, test.want) }
		})
	}
}
