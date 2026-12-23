package accountapi

import (
	"strings"
	"testing"
	"time"
)

func TestRegistrationEmailRetryDelayIsBoundedExponential(t *testing.T) {
	cases := []struct {
		attempt int
		want time.Duration
	}{
		{0, 15*time.Second},
		{1, 15*time.Second},
		{2, 30*time.Second},
		{3, 60*time.Second},
		{8, 30*time.Minute},
		{9, 30*time.Minute},
		{100, 30*time.Minute},
	}
	for _, tc := range cases {
		if got := registrationEmailRetryDelay(tc.attempt); got != tc.want {
			t.Errorf("registrationEmailRetryDelay(%d)=%s, want %s", tc.attempt, got, tc.want)
		}
	}
}

func TestRegistrationVerificationURLRequiresCleanHTTPSOrigin(t *testing.T) {
	got, err := registrationVerificationURL("https://accounts.example.test", "a+b/c")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "https://accounts.example.test/verify-email#token=") {
		t.Fatalf("unexpected verification URL: %q", got)
	}
	for _, invalid := range []string{
		"http://accounts.example.test",
		"https://user:pass@accounts.example.test",
		"https://accounts.example.test/path",
		"https://accounts.example.test?next=/",
		"https://accounts.example.test/#fragment",
	} {
		if _, err := registrationVerificationURL(invalid, "token"); err == nil {
			t.Errorf("accepted invalid public origin %q", invalid)
		}
	}
	if _, err := registrationVerificationURL("https://accounts.example.test", ""); err == nil {
		t.Fatal("accepted empty token")
	}
}
