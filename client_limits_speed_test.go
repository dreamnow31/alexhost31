package main

import (
	"math"
	"testing"
)

func TestClientSpeedMbpsToKbps(t *testing.T) {
	tests := []struct {
		name string
		mbps float64
		want int64
		wantErr bool
	}{
		{name: "minimum 0.1 Mbps", mbps: 0.1, want: 100},
		{name: "fractional Mbps", mbps: 1.25, want: 1250},
		{name: "three decimal places", mbps: 0.125, want: 125},
		{name: "zero disables limit", mbps: 0, want: 0},
		{name: "maximum supported", mbps: 10000, want: maxClientRateKbps},
		{name: "below minimum", mbps: 0.001, wantErr: true},
		{name: "below minimum boundary", mbps: 0.099, wantErr: true},
		{name: "negative", mbps: -0.1, wantErr: true},
		{name: "too many decimals below minimum", mbps: 0.0001, wantErr: true},
		{name: "too many decimals above minimum", mbps: 0.1001, wantErr: true},
		{name: "four decimal places", mbps: 1.2345, wantErr: true},
		{name: "above maximum", mbps: 10000.001, wantErr: true},
		{name: "NaN", mbps: math.NaN(), wantErr: true},
		{name: "positive infinity", mbps: math.Inf(1), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := clientSpeedMbpsToKbps(test.mbps)
			if (err != nil) != test.wantErr {
				t.Fatalf("clientSpeedMbpsToKbps(%v) error = %v, wantErr %v", test.mbps, err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("clientSpeedMbpsToKbps(%v) = %d, want %d", test.mbps, got, test.want)
			}
		})
	}
}

func TestAdminSetSymmetricMbpsLimitUpdatesLivePerClientBuckets(t *testing.T) {
	entry, runtime, dir := limitsTestDB(t)
	configureAccessRuntime(0, 0)

	result, err := adminSetClientLimits(dir, db, []string{
		"--password", "client", "--speed-mbps", "0.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Password == nil || result.Password.Limits.DownloadKbps != 100 || result.Password.Limits.UploadKbps != 100 {
		t.Fatalf("saved limits = %+v, want 100 Kbps in both directions", result.Password)
	}
	if entry.Limits.DownloadKbps != 100 || entry.Limits.UploadKbps != 100 {
		t.Fatalf("database limits = %+v, want 100 Kbps in both directions", entry.Limits)
	}
	if runtime.download.rate != 12_500 || runtime.upload.rate != 12_500 {
		t.Fatalf("live token bucket rates = down %v up %v bytes/sec, want 12500 each", runtime.download.rate, runtime.upload.rate)
	}

	if _, err := adminSetClientLimits(dir, db, []string{"--password", "client", "--speed-mbps", "0"}); err != nil {
		t.Fatal(err)
	}
	if runtime.download.enabled.Load() || runtime.upload.enabled.Load() {
		t.Fatal("zero Mbps did not disable both directional limits")
	}
}

func TestAdminSetSymmetricMbpsLimitRejectsAmbiguousAndInvalidUpdates(t *testing.T) {
	entry, _, dir := limitsTestDB(t)
	for _, args := range [][]string{
		{"--password", "client", "--speed-mbps", "0.1", "--download-kbps", "100"},
		{"--password", "client", "--speed-mbps", "0.0001"},
		{"--password", "client", "--speed-mbps", "-0.1"},
		{"--password", "client", "--speed-mbps", "10000.001"},
		{"--password", "client", "--speed-mbps", "NaN"},
	} {
		if _, err := adminSetClientLimits(dir, db, args); err == nil {
			t.Fatalf("invalid speed update accepted: %v", args)
		}
	}
	if entry.Limits.DownloadKbps != 0 || entry.Limits.UploadKbps != 0 {
		t.Fatalf("invalid updates changed policy: %+v", entry.Limits)
	}
}
