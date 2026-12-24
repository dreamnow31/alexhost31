package legacyimport

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	MaxDatabaseBytes = 64 << 20
	maxTrafficDays = 3660
	maxLabelRunes = 80
	maxQuotaBytes = int64(1_000_000_000_000_000)
	maxRateKbps = int64(10_000_000)
	maxCounterBytes = int64(1<<61 - 1)
	maxUnixSeconds = int64(253402300799)
)

var sourceIDPattern = regexp.MustCompile("^[a-z0-9][a-z0-9._-]{1,63}$")

type Options struct {
	SourceID string
	IdentityKey []byte
	AsOf time.Time
}
type Preview struct {
	Version int `json:"version"`
	SourceID string `json:"source_id"`
	GeneratedAt time.Time `json:"generated_at"`
	Summary Summary `json:"summary"`
	Clients []LegacyClient `json:"clients"`
}
type Summary struct {
	TotalClients int `json:"total_clients"`
	ActiveClients int `json:"active_clients"`
	ExpiredClients int `json:"expired_clients"`
	DisabledClients int `json:"disabled_clients"`
	BoundDevices int `json:"bound_devices"`
	DeviceRecords int `json:"device_records"`
}
type LegacyClient struct {
	LegacyClientID string `json:"legacy_client_id"`
	Label string `json:"label,omitempty"`
	AccessStatus string `json:"access_status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	ExpiresAtUnix int64 `json:"expires_at_unix,omitempty"`
	NeverExpires bool `json:"never_expires"`
	HasBoundDevice bool `json:"has_bound_device"`
	DeviceRef string `json:"device_ref,omitempty"`
	DeviceFound bool `json:"device_found"`
	DeviceName string `json:"device_name,omitempty"`
	DeviceModel string `json:"device_model,omitempty"`
	DownBytes int64 `json:"down_bytes"`
	UpBytes int64 `json:"up_bytes"`
	Limits LegacyLimits `json:"limits"`
	Traffic []TrafficDay `json:"traffic,omitempty"`
}
type LegacyLimits struct {
	QuotaMode string `json:"quota_mode,omitempty"`
	QuotaBytes int64 `json:"quota_bytes"`
	DownloadQuotaBytes int64 `json:"download_quota_bytes"`
	UploadQuotaBytes int64 `json:"upload_quota_bytes"`
	UsedBytes int64 `json:"used_bytes"`
	DownloadUsedBytes int64 `json:"download_used_bytes"`
	UploadUsedBytes int64 `json:"upload_used_bytes"`
	DownloadKbps int64 `json:"download_kbps"`
	UploadKbps int64 `json:"upload_kbps"`
	QuotaHeld bool `json:"quota_held"`
}
type TrafficDay struct {
	Date string `json:"date"`
	DownBytes int64 `json:"down_bytes"`
	UpBytes int64 `json:"up_bytes"`
}
type sourceDatabase struct {
	Passwords map[string]json.RawMessage `json:"passwords"`
	Devices map[string]json.RawMessage `json:"devices"`
}
type sourceLimits struct {
	QuotaMode string `json:"quota_mode"`
	DownloadQuotaBytes int64 `json:"download_quota_bytes"`
	UploadQuotaBytes int64 `json:"upload_quota_bytes"`
	DownloadUsedBytes int64 `json:"download_used_bytes"`
	UploadUsedBytes int64 `json:"upload_used_bytes"`
	QuotaHeld bool `json:"quota_held"`
	QuotaBytes int64 `json:"quota_bytes"`
	DownloadKbps int64 `json:"download_kbps"`
	UploadKbps int64 `json:"upload_kbps"`
	UsedBytes int64 `json:"used_bytes"`
}
type sourceClient struct {
	Limits sourceLimits `json:"limits"`
	DeviceID string `json:"device_id"`
	ExpiresAt int64 `json:"expires_at"`
	DownBytes int64 `json:"down_bytes"`
	UpBytes int64 `json:"up_bytes"`
	Traffic []TrafficDay `json:"traffic"`
	Label string `json:"label"`
	IsDeactivated bool `json:"is_deactivated"`
}
type sourceDevice struct {
	Name string `json:"name"`
	Model string `json:"model"`
}

// BuildPreview reads an allowlist only. Passwords, VK hashes, bot credentials,
// IP addresses and WireGuard keys are never copied to the result.
func BuildPreview(data []byte, options Options) (Preview, error) {
	if len(data) == 0 || len(data) > MaxDatabaseBytes {
		return Preview{}, fmt.Errorf("legacy database size must be between 1 and %d bytes", MaxDatabaseBytes)
	}
	if !sourceIDPattern.MatchString(options.SourceID) {
		return Preview{}, errors.New("source ID must be 2-64 lowercase letters, digits, dots, underscores or hyphens")
	}
	if len(options.IdentityKey) < 32 {
		return Preview{}, errors.New("identity key must contain at least 32 bytes")
	}
	asOf := options.AsOf
	if asOf.IsZero() { asOf = time.Now().UTC() } else { asOf = asOf.UTC() }

	var top map[string]json.RawMessage
	if err := decodeSingle(data, &top); err != nil { return Preview{}, fmt.Errorf("decode legacy database: %w", err) }
	for _, required := range []string{"main_password", "passwords", "devices"} {
		raw, ok := top[required]
		if !ok || len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return Preview{}, fmt.Errorf("legacy database is missing required field %s", required)
		}
	}
	var mainPassword string
	if err := json.Unmarshal(top["main_password"], &mainPassword); err != nil {
		return Preview{}, errors.New("legacy main_password field must be a string")
	}
	var source sourceDatabase
	if err := json.Unmarshal(data, &source); err != nil { return Preview{}, fmt.Errorf("decode legacy database fields: %w", err) }
	if source.Passwords == nil || source.Devices == nil {
		return Preview{}, errors.New("legacy passwords and devices fields must be JSON objects")
	}

	for deviceID, raw := range source.Devices {
		if strings.TrimSpace(deviceID) == "" || len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return Preview{}, errors.New("legacy database contains an invalid device record")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return Preview{}, errors.New("legacy database contains a malformed device record")
		}
	}
	passwords := make([]string, 0, len(source.Passwords))
	for password, raw := range source.Passwords {
		if password == "" { return Preview{}, errors.New("legacy database contains an empty client key") }
		if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return Preview{}, errors.New("legacy database contains an empty client record")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return Preview{}, errors.New("legacy database contains a malformed client record")
		}
		passwords = append(passwords, password)
	}
	sort.Strings(passwords)

	result := Preview{Version:1, SourceID:options.SourceID, GeneratedAt:asOf, Clients:make([]LegacyClient,0,len(passwords))}
	boundDevices := make(map[string]struct{})
	for index, password := range passwords {
		var entry sourceClient
		if err := json.Unmarshal(source.Passwords[password], &entry); err != nil {
			return Preview{}, fmt.Errorf("decode legacy client record %d: %w", index+1, err)
		}
		if err := validateClient(entry); err != nil {
			return Preview{}, fmt.Errorf("validate legacy client record %d: %w", index+1, err)
		}
		client := LegacyClient{
			LegacyClientID:keyedID(options.IdentityKey,options.SourceID,"client",password),
			Label:safeLabel(entry.Label), AccessStatus:"active", NeverExpires:entry.ExpiresAt==0,
			HasBoundDevice:strings.TrimSpace(entry.DeviceID)!="", DownBytes:entry.DownBytes, UpBytes:entry.UpBytes,
			Limits:LegacyLimits{
				QuotaMode:entry.Limits.QuotaMode, QuotaBytes:entry.Limits.QuotaBytes,
				DownloadQuotaBytes:entry.Limits.DownloadQuotaBytes, UploadQuotaBytes:entry.Limits.UploadQuotaBytes,
				UsedBytes:entry.Limits.UsedBytes, DownloadUsedBytes:entry.Limits.DownloadUsedBytes,
				UploadUsedBytes:entry.Limits.UploadUsedBytes, DownloadKbps:entry.Limits.DownloadKbps,
				UploadKbps:entry.Limits.UploadKbps, QuotaHeld:entry.Limits.QuotaHeld,
			},
			Traffic:append([]TrafficDay(nil),entry.Traffic...),
		}
		if entry.ExpiresAt > 0 {
			expires := time.Unix(entry.ExpiresAt,0).UTC()
			client.ExpiresAt=&expires
			client.ExpiresAtUnix=entry.ExpiresAt
			if asOf.Unix() >= entry.ExpiresAt { client.AccessStatus="expired" }
		}
		if entry.IsDeactivated { client.AccessStatus="disabled" }
		if client.HasBoundDevice {
			client.DeviceRef=keyedID(options.IdentityKey,options.SourceID,"device",entry.DeviceID)
			boundDevices[client.DeviceRef]=struct{}{}
			raw, found := source.Devices[entry.DeviceID]
			if found && len(raw)>0 && !bytes.Equal(bytes.TrimSpace(raw),[]byte("null")) {
				var device sourceDevice
				if err:=json.Unmarshal(raw,&device); err!=nil {
					return Preview{},fmt.Errorf("decode device metadata for legacy client record %d: %w",index+1,err)
				}
				client.DeviceFound=true
				client.DeviceName=safeLabel(device.Name)
				client.DeviceModel=safeLabel(device.Model)
			}
		}
		switch client.AccessStatus {
		case "active": result.Summary.ActiveClients++
		case "expired": result.Summary.ExpiredClients++
		case "disabled": result.Summary.DisabledClients++
		}
		result.Clients=append(result.Clients,client)
	}
	result.Summary.TotalClients=len(result.Clients)
	result.Summary.BoundDevices=len(boundDevices)
	result.Summary.DeviceRecords=len(source.Devices)
	return result,nil
}

func validateClient(entry sourceClient) error {
	if entry.ExpiresAt<0 || entry.ExpiresAt>maxUnixSeconds { return errors.New("expiry timestamp is outside the supported range") }
	if entry.DownBytes<0 || entry.UpBytes<0 || entry.DownBytes>maxCounterBytes || entry.UpBytes>maxCounterBytes {
		return errors.New("traffic counters are outside the supported range")
	}
	l:=entry.Limits
	if l.QuotaMode!="" && l.QuotaMode!="total" && l.QuotaMode!="split" { return errors.New("unknown quota mode") }
	if l.QuotaBytes<0 || l.QuotaBytes>maxQuotaBytes || l.DownloadQuotaBytes<0 || l.DownloadQuotaBytes>maxQuotaBytes ||
		l.UploadQuotaBytes<0 || l.UploadQuotaBytes>maxQuotaBytes { return errors.New("quota is outside the supported range") }
	if l.UsedBytes<0 || l.UsedBytes>maxCounterBytes || l.DownloadUsedBytes<0 || l.UploadUsedBytes<0 ||
		l.DownloadUsedBytes>l.UsedBytes || l.UploadUsedBytes>l.UsedBytes-l.DownloadUsedBytes {
		return errors.New("usage counters are inconsistent")
	}
	if l.DownloadKbps<0 || l.DownloadKbps>maxRateKbps || l.UploadKbps<0 || l.UploadKbps>maxRateKbps {
		return errors.New("speed limit is outside the supported range")
	}
	if len(entry.Traffic)>maxTrafficDays { return errors.New("traffic history exceeds the supported number of days") }
	for _,day:=range entry.Traffic {
		if _,err:=time.Parse("2006-01-02",day.Date);err!=nil { return errors.New("traffic history contains an invalid date") }
		if day.DownBytes<0 || day.UpBytes<0 || day.DownBytes>maxCounterBytes || day.UpBytes>maxCounterBytes {
			return errors.New("traffic history contains an invalid byte counter")
		}
	}
	return nil
}
func keyedID(key []byte,sourceID,kind,value string) string {
	mac:=hmac.New(sha256.New,key)
	_,_=mac.Write([]byte(sourceID)); _,_=mac.Write([]byte{0})
	_,_=mac.Write([]byte(kind)); _,_=mac.Write([]byte{0}); _,_=mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}
func safeLabel(value string) string {
	var result strings.Builder
	count:=0
	for _,r:=range strings.TrimSpace(value) {
		if unicode.IsControl(r) { continue }
		if count>=maxLabelRunes { break }
		result.WriteRune(r); count++
	}
	return strings.TrimSpace(result.String())
}
func decodeSingle(data []byte,target any) error {
	decoder:=json.NewDecoder(bytes.NewReader(data))
	if err:=decoder.Decode(target);err!=nil{return err}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF {
		if err==nil{return errors.New("trailing JSON document")}
		return err
	}
	return nil
}
