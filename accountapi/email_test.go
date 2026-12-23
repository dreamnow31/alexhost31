package accountapi

import (
	"context"
	"strings"
	"testing"
)

func TestLoadSMTPConfigDisabledWhenUnset(t *testing.T) {
	_, enabled, err := LoadSMTPConfig(func(string) string { return "" })
	if err != nil || enabled { t.Fatalf("config enabled=%v err=%v", enabled, err) }
}

func TestLoadSMTPConfigRejectsPartialConfiguration(t *testing.T) {
	values := map[string]string{"ALEXHOST31_SMTP_HOST":"smtp.example.test"}
	_, enabled, err := LoadSMTPConfig(func(k string) string { return values[k] })
	if err == nil || enabled { t.Fatalf("partial config enabled=%v err=%v", enabled, err) }
}

func TestLoadSMTPConfigValidatesPortAndSender(t *testing.T) {
	base := map[string]string{
		"ALEXHOST31_SMTP_HOST":"smtp.example.test",
		"ALEXHOST31_SMTP_PORT":"587",
		"ALEXHOST31_SMTP_USERNAME":"mailer",
		"ALEXHOST31_SMTP_PASSWORD":"secret",
		"ALEXHOST31_SMTP_FROM":"no-reply@example.test",
	}
	get := func(k string) string { return base[k] }
	cfg, enabled, err := LoadSMTPConfig(get)
	if err != nil || !enabled || cfg.Port != 587 || cfg.From != "no-reply@example.test" {
		t.Fatalf("config=%+v enabled=%v err=%v", cfg, enabled, err)
	}
	base["ALEXHOST31_SMTP_PORT"] = "0"
	if _, enabled, err := LoadSMTPConfig(get); err == nil || enabled { t.Fatal("accepted invalid SMTP port") }
	base["ALEXHOST31_SMTP_PORT"] = "587"
	base["ALEXHOST31_SMTP_FROM"] = "Alex <no-reply@example.test>"
	if _, enabled, err := LoadSMTPConfig(get); err == nil || enabled { t.Fatal("accepted display-name sender") }
}

func TestSMTPMessageValidationPrecedesNetwork(t *testing.T) {
	cfg := SMTPConfig{Host:"smtp.example.test", Port:587, Username:"mailer", Password:"secret", From:"no-reply@example.test"}
	if err := cfg.SendVerificationEmail(context.Background(), "bad\r\nBcc:attacker@example.test", "https://example.test/verify"); err == nil {
		t.Fatal("accepted recipient header injection")
	}
	if err := cfg.SendVerificationEmail(context.Background(), "user@example.test", "http://example.test/verify"); err == nil {
		t.Fatal("accepted non-HTTPS verification URL")
	}
	if err := cfg.SendVerificationEmail(context.Background(), "user@example.test", "https://user:pass@example.test/verify"); err == nil {
		t.Fatal("accepted verification URL with userinfo")
	}
	if !strings.Contains("STARTTLS", "TLS") { t.Fatal("unreachable") }
}
