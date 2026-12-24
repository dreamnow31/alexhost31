package accountapi

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SMTPConfig is deliberately separate from registration state. Registration
// remains unavailable until a complete, validated mail configuration exists.
type SMTPConfig struct {
	Host string
	Port int
	Username string
	Password string
	From string
	FromName string
}

func LoadSMTPConfig(getenv func(string) string) (SMTPConfig, bool, error) {
	keys := []string{
		"ALEXHOST31_SMTP_HOST", "ALEXHOST31_SMTP_PORT",
		"ALEXHOST31_SMTP_USERNAME", "ALEXHOST31_SMTP_PASSWORD",
		"ALEXHOST31_SMTP_FROM",
	}
	values := make([]string, len(keys))
	configured := 0
	for i, key := range keys {
		values[i] = strings.TrimSpace(getenv(key))
		if values[i] != "" { configured++ }
	}
	if configured == 0 { return SMTPConfig{}, false, nil }
	if configured != len(keys) {
		return SMTPConfig{}, false, errors.New("SMTP configuration is incomplete; registration mail remains disabled")
	}
	port, err := strconv.Atoi(values[1])
	if err != nil || port < 1 || port > 65535 {
		return SMTPConfig{}, false, errors.New("ALEXHOST31_SMTP_PORT must be between 1 and 65535")
	}
	if strings.ContainsAny(values[0]+values[2]+values[3], "\r\n") {
		return SMTPConfig{}, false, errors.New("SMTP host and credentials contain invalid line breaks")
	}
	from, err := mail.ParseAddress(values[4])
	if err != nil || from.Address != values[4] || strings.ContainsAny(values[4], "\r\n") {
		return SMTPConfig{}, false, errors.New("ALEXHOST31_SMTP_FROM must be a plain email address")
	}
	cfg := SMTPConfig{
		Host: values[0], Port: port, Username: values[2], Password: values[3],
		From: from.Address, FromName: strings.TrimSpace(getenv("ALEXHOST31_SMTP_FROM_NAME")),
	}
	if strings.ContainsAny(cfg.FromName, "\r\n") {
		return SMTPConfig{}, false, errors.New("ALEXHOST31_SMTP_FROM_NAME contains invalid line breaks")
	}
	if strings.ContainsAny(cfg.Host, " /\\") {
		return SMTPConfig{}, false, errors.New("ALEXHOST31_SMTP_HOST must be a hostname, not a URL")
	}
	return cfg, true, nil
}

// SendVerificationEmail sends only over mandatory SMTP STARTTLS. It never
// falls back to plaintext and never logs credentials, recipients, or tokens.
func (c SMTPConfig) SendVerificationEmail(ctx context.Context, recipient, verificationURL string) error {
	if c.Host == "" || c.Port < 1 || c.Port > 65535 || c.Username == "" || c.Password == "" || c.From == "" {
		return errors.New("SMTP is not fully configured")
	}
	to, err := mail.ParseAddress(recipient)
	if err != nil || to.Address != recipient || strings.ContainsAny(recipient, "\r\n") {
		return errors.New("invalid verification recipient")
	}
	u, err := url.Parse(verificationURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("verification URL must be an absolute HTTPS URL")
	}
	from, err := mail.ParseAddress(c.From)
	if err != nil || from.Address != c.From {
		return errors.New("invalid SMTP sender address")
	}

	address := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil { return fmt.Errorf("connect to SMTP server: %w", err) }
	defer conn.Close()
	deadline := time.Now().Add(15 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) { deadline = d }
	if err := conn.SetDeadline(deadline); err != nil { return fmt.Errorf("set SMTP deadline: %w", err) }

	client, err := smtp.NewClient(conn, c.Host)
	if err != nil { return fmt.Errorf("initialize SMTP session: %w", err) }
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); !ok {
		return errors.New("SMTP server does not support mandatory STARTTLS")
	}
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if err := client.StartTLS(tlsConfig); err != nil { return fmt.Errorf("establish SMTP STARTTLS: %w", err) }
	if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
		return fmt.Errorf("authenticate to SMTP server: %w", err)
	}
	if err := client.Mail(from.Address); err != nil { return fmt.Errorf("set SMTP sender: %w", err) }
	if err := client.Rcpt(to.Address); err != nil { return fmt.Errorf("set SMTP recipient: %w", err) }
	writer, err := client.Data()
	if err != nil { return fmt.Errorf("open SMTP message: %w", err) }
	name := mime.QEncoding.Encode("UTF-8", c.FromName)
	fromHeader := from.Address
	if c.FromName != "" { fromHeader = name + " <" + from.Address + ">" }
	message := "From: " + fromHeader + "\r\n" +
		"To: " + to.Address + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("UTF-8", "Подтверждение регистрации AlexHost31") + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n\r\n" +
		"Для подтверждения адреса электронной почты откройте ссылку:\r\n" +
		verificationURL + "\r\n\r\n" +
		"Если вы не запрашивали регистрацию, просто проигнорируйте это письмо.\r\n"
	if _, err := io.WriteString(writer, message); err != nil {
		_ = writer.Close()
		return fmt.Errorf("write SMTP message: %w", err)
	}
	if err := writer.Close(); err != nil { return fmt.Errorf("send SMTP message: %w", err) }
	if err := client.Quit(); err != nil { return fmt.Errorf("finish SMTP session: %w", err) }
	return nil
}
