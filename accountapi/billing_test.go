package accountapi

import "testing"

func TestExtraDeviceFee(t *testing.T) {
	cases := []struct {
		count int
		want  int64
	}{
		{0, 0},
		{5, 0},
		{6, 2000},
		{7, 4000},
		{50, 90000},
		{51, 92000},
		{51, 90000},
		{100, 90000},
		{101, 90000},
	}
	for _, tc := range cases {
		if got := extraDeviceFee(tc.count); got != tc.want {
			t.Errorf("extraDeviceFee(%d)=%d want %d", tc.count, got, tc.want)
		}
	}
}
