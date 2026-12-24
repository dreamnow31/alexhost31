package wdttimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const qwdttSourceVersion = "qwdtt-admin-api"

type QWDTTClient struct {
	baseURL *url.URL
	token string
	http *http.Client
}

type qwdttPasswordList struct {
	Passwords []qwdttPassword `json:"passwords"`
}

type qwdttPassword struct {
	Password string `json:"password"`
	Label string `json:"label"`
	VkHash string `json:"vk_hash"`
	Ports string `json:"ports"`
	MaxDevices int `json:"max_devices"`
	DeviceIDs []string `json:"device_ids"`
	ExpiresAt int64 `json:"expires_at"`
	IsDeactivated bool `json:"is_deactivated"`
	DownBytes int64 `json:"down_bytes"`
	UpBytes int64 `json:"up_bytes"`
	ActiveDevices int `json:"active_devices"`
}

// NewQWDTTClient configures the qWDTT read-only admin API. The admin token is
// sent only in an Authorization header and is never placed in a URL or logged.
func NewQWDTTClient(baseURL, adminToken string, supplied *http.Client) (*QWDTTClient, error) {
	if strings.TrimSpace(adminToken) == "" || len(adminToken) > 1024 {
		return nil, errors.New("qWDTT admin API token is required")
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("qWDTT panel URL must be HTTPS without credentials, query, or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	var hc *http.Client
	if supplied == nil {
		hc = &http.Client{Timeout: 12 * time.Second}
	} else {
		copyClient := *supplied
		if copyClient.Timeout == 0 {
			copyClient.Timeout = 12 * time.Second
		}
		hc = &copyClient
	}
	previous := hc.CheckRedirect
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.User != nil ||
			!strings.EqualFold(req.URL.Host, u.Host) {
			return errors.New("unsafe qWDTT redirect")
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &QWDTTClient{baseURL: u, token: adminToken, http: hc}, nil
}

// FetchUsers calls only GET /admin/passwords. It never creates, edits,
// deactivates, deletes, or provisions qWDTT clients.
func (c *QWDTTClient) FetchUsers(ctx context.Context) ([]User, error) {
	target := *c.baseURL
	target.Path = strings.TrimRight(target.Path, "/") + "/admin/passwords"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errors.New("could not create qWDTT users request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("qWDTT admin API request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("qWDTT admin API returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(body) > maxResponseBytes {
		return nil, errors.New("qWDTT response is unreadable or too large")
	}
	var result qwdttPasswordList
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, errors.New("qWDTT admin API returned invalid JSON")
	}
	if result.Passwords == nil {
		var shape map[string]json.RawMessage
		if json.Unmarshal(body, &shape) != nil {
			return nil, errors.New("qWDTT admin API returned invalid JSON")
		}
		if _, ok := shape["passwords"]; !ok {
			return nil, errors.New("qWDTT response is missing its passwords list")
		}
		result.Passwords = []qwdttPassword{}
	}
	users := make([]User, 0, len(result.Passwords))
	for _, item := range result.Passwords {
		active := !item.IsDeactivated
		maxDevices := item.MaxDevices
		if maxDevices <= 0 {
			maxDevices = 1 // qWDTT legacy semantics: zero means one device.
		}
		expiryLabel := ""
		if item.ExpiresAt == 0 {
			expiryLabel = "бессрочно"
		}
		// The source password is used only as an in-memory HMAC fingerprint
		// input. It is not copied into User.Password or any preview field.
		users = append(users, User{
			PasswordKey: item.Password,
			Comment: item.Label,
			DeviceIDs: item.DeviceIDs,
			DevicesBound: len(uniqueIDs(item.DeviceIDs)),
			MaxDevices: maxDevices,
			Active: &active,
			ExpiresAt: item.ExpiresAt,
			ExpiresLabel: expiryLabel,
			DownBytes: item.DownBytes,
			UpBytes: item.UpBytes,
			SourceVkHash: item.VkHash,
			SourcePorts: item.Ports,
			SourceActiveDevices: item.ActiveDevices,
			SourceSystem: "qwdtt",
			SourceVersion: qwdttSourceVersion,
		})
	}
	return users, nil
}
