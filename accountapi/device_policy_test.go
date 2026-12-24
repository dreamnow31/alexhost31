package accountapi

import "testing"

func TestDevicePolicyBoundaries(t *testing.T) {
 if includedDeviceCount != 5 { t.Fatalf("included devices = %d, want 5", includedDeviceCount) }
 if maximumDeviceCount != 100 { t.Fatalf("maximum devices = %d, want 100", maximumDeviceCount) }
 if extraDeviceMonthlyKopecks != 2000 { t.Fatalf("extra device price = %d, want 2000 kopecks", extraDeviceMonthlyKopecks) }

 cases := []struct{ devices int; want int64 }{
  {0, 0}, {5, 0}, {6, 2000}, {50, 90000}, {100, 190000}, {101, 190000},
 }
 for _, tc := range cases {
  if got := extraDeviceFee(tc.devices); got != tc.want {
   t.Errorf("extraDeviceFee(%d) = %d, want %d", tc.devices, got, tc.want)
  }
 }
}
