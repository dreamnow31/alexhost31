package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"wdtt.local/pathprobe"
)

type workerPolicyLimitError struct {
	maxWorkers int
}

func (e *workerPolicyLimitError) Error() string {
	return fmt.Sprintf("WORKER_POLICY_LIMIT:%d", e.maxWorkers)
}

func workerPolicyLimit(err error) (int, bool) {
	var policyError *workerPolicyLimitError
	if !errors.As(err, &policyError) {
		return 0, false
	}
	return policyError.maxWorkers, true
}

func shouldRetryWorkerPolicy(maxWorkers, requestedWorkers int) bool {
	return requestedWorkers > 0 && maxWorkers >= requestedWorkers
}

func parseConfigResponse(resp string) (string, error) {
	if resp == "NOCONF" {
		return "", nil
	}

	if strings.HasPrefix(resp, "POLICY:max_workers=") {
		value := strings.TrimSpace(strings.TrimPrefix(resp, "POLICY:max_workers="))
		maxWorkers, err := strconv.Atoi(value)
		if err != nil || maxWorkers < 1 || maxWorkers > 128 {
			return "", fmt.Errorf("некорректная политика мощности сервера")
		}
		return "", &workerPolicyLimitError{maxWorkers: maxWorkers}
	}

	if strings.HasPrefix(resp, "DENIED:") {
		reason := strings.TrimPrefix(resp, "DENIED:")
		reportPlatformServerRejection(reason)
		switch reason {
		case "wrong_password":
			return "", fmt.Errorf("FATAL_AUTH: неверный пароль подключения")
		case "expired":
			return "", fmt.Errorf("FATAL_AUTH: срок действия пароля истёк")
		case "device_mismatch":
			return "", fmt.Errorf("FATAL_AUTH: пароль привязан к другому устройству")
		default:
			return "", fmt.Errorf("FATAL_AUTH: доступ запрещён (%s)", reason)
		}
	}
	return resp, nil
}

// RequestServerHealth performs a read-only authenticated probe over the
// existing DTLS/WRAP transport. It never requests or installs a WireGuard peer.
func RequestServerHealth(ctx context.Context, conn net.Conn, deviceID, password string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" || len(deviceID) > 128 || strings.ContainsAny(deviceID, "|\\r\\n") || password == "" {
		return errors.New("invalid health probe identity")
	}
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return fmt.Errorf("установка дедлайна записи health probe: %w", err)
	}
	if _, err := conn.Write([]byte(fmt.Sprintf("HEALTH:%s|%s", deviceID, password))); err != nil {
		_ = conn.SetWriteDeadline(time.Time{})
		return fmt.Errorf("отправка health probe: %w", err)
	}
	_ = conn.SetWriteDeadline(time.Time{})
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return fmt.Errorf("установка дедлайна чтения health probe: %w", err)
	}
	stopRead := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stopRead()
	buffer := make([]byte, 256)
	n, err := conn.Read(buffer)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		return fmt.Errorf("чтение ответа health probe: %w", err)
	}
	response := strings.TrimSpace(string(buffer[:n]))
	switch response {
	case "HEALTH_OK":
		return nil
	case "DENIED:expired":
		return errors.New("FATAL_AUTH: срок действия пароля истёк")
	case "DENIED:deactivated":
		return errors.New("FATAL_AUTH: доступ деактивирован")
	case "DENIED:device_mismatch":
		return errors.New("FATAL_AUTH: пароль привязан к другому устройству")
	case "DENIED:wrong_password":
		return errors.New("FATAL_AUTH: неверный пароль подключения")
	default:
		return fmt.Errorf("неожиданный ответ health probe: %q", response)
	}
}

// RequestConfig запрашивает WireGuard конфиг через DTLS-соединение.
func RequestConfig(
	ctx context.Context,
	conn net.Conn,
	localPort, deviceID, password, deviceInfo, transportSession string,
	worker ...pathprobe.Worker,
) (string, error) {
	payload := fmt.Sprintf("GETCONF:%s|%s|%s", localPort, deviceID, password)
	safeDeviceInfo := strings.ReplaceAll(strings.TrimSpace(deviceInfo), "|", " ")
	safeTransportSession := normalizeTransportSession(transportSession)
	if safeDeviceInfo != "" || safeTransportSession != "" {
		payload += "|" + safeDeviceInfo
	}
	if safeTransportSession != "" {
		payload += "|" + safeTransportSession
		if len(worker) > 0 && worker[0].Valid() {
			payload += "|" + worker[0].String()
		}
	}
	if _, err := conn.Write([]byte(payload)); err != nil {
		return "", fmt.Errorf("отправка GETCONF: %w", err)
	}

	b := make([]byte, 4096)
	if err := conn.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return "", fmt.Errorf("установка дедлайна: %w", err)
	}
	stopRead := context.AfterFunc(ctx, func() {
		_ = conn.SetReadDeadline(time.Now())
	})
	defer stopRead()
	n, err := conn.Read(b)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		return "", fmt.Errorf("чтение ответа конфига: %w", err)
	}

	return parseConfigResponse(string(b[:n]))
}
