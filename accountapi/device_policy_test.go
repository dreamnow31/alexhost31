package accountapi

import (
	"database/sql"
	"testing"
	"time"
)

func TestDevicePolicyBoundaries(t *testing.T) {
 if includedDeviceCount != 5 { t.Fatalf("included devices = %d, want 5", includedDeviceCount) }
 if maximumDeviceCount != 50 { t.Fatalf("maximum devices = %d, want 50", maximumDeviceCount) }
 if extraDeviceMonthlyKopecks != 2000 { t.Fatalf("extra device price = %d, want 2000 kopecks", extraDeviceMonthlyKopecks) }

 cases := []struct{ devices int; want int64 }{
  {0, 0}, {5, 0}, {6, 2000}, {50, 90000}, {51, 90000}, {100, 90000},
 }
 for _, tc := range cases {
  if got := extraDeviceFee(tc.devices); got != tc.want {
   t.Errorf("extraDeviceFee(%d) = %d, want %d", tc.devices, got, tc.want)
  }
 }
}


func TestDeviceBillingEntitlement(t *testing.T) {
	future := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	past := future.Add(-time.Second)
	cases := []struct {
		name string
		status string
		period sql.NullTime
		want bool
	}{
		{name: "included device has no billing period", status: "active", want: true},
		{name: "paid device with future paid period", status: "active", period: sql.NullTime{Time: future.Add(time.Hour), Valid: true}, want: true},
		{name: "paid device period expired", status: "active", period: sql.NullTime{Time: past, Valid: true}, want: false},
		{name: "paid device past due", status: "past_due", period: sql.NullTime{Time: future, Valid: true}, want: false},
		{name: "revoked or unknown state", status: "revoked", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deviceBillingEntitled(tc.status, tc.period, future); got != tc.want {
				t.Fatalf("deviceBillingEntitled()=%v, want %v", got, tc.want)
			}
		})
	}
}
