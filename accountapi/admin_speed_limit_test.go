package accountapi

import (
	"math"
	"testing"
)

func TestIsValidSpeedLimit(t *testing.T) {
	tests := []struct {
		name  string
		value float64
		want  bool
	}{
		{name: "minimum configurable value", value: 0.1, want: true},
		{name: "fractional Mbps", value: 1.25, want: true},
		{name: "three decimal places", value: 0.125, want: true},
		{name: "maximum supported value", value: 10_000, want: true},
		{name: "legacy zero remains valid", value: 0, want: true},
		{name: "below minimum", value: 0.001, want: false},
		{name: "below minimum boundary", value: 0.099, want: false},
		{name: "too many decimal places", value: 0.1001, want: false},
		{name: "negative value", value: -0.1, want: false},
		{name: "above supported maximum", value: 10_000.001, want: false},
		{name: "NaN", value: math.NaN(), want: false},
		{name: "positive infinity", value: math.Inf(1), want: false},
		{name: "negative infinity", value: math.Inf(-1), want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isValidSpeedLimit(test.value); got != test.want {
				t.Fatalf("isValidSpeedLimit(%v) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}
