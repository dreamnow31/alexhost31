package accountapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// RegionalAccountAgent is the narrow account-level contract used by the
// migration coordinator. Implementations must make every operation idempotent.
var ErrRegionalAccountNotFound = errors.New("regional account not found")

type RegionalAccountAgent interface {
	ProvisionAccount(context.Context, string, string, time.Time) (RegionalAccountStatus, error)
	AccountStatus(context.Context, string, string) (RegionalAccountStatus, error)
	SetAccountActive(context.Context, string, string, bool) error
}

// RegionalAccountStatus intentionally omits the client password. The agent
// returns credentials only to prove provisioning succeeded; the coordinator
// must not persist or log them.
type RegionalAccountStatus struct {
	AccountRef string
	Status     string
	Ports      string
	PublicIP   string
	ExpiresAt  time.Time
}

type RegionalAccountSpeedPolicyAgent interface {
	SetAccountSpeedLimit(context.Context, string, string, string, string, float64) (RegionalAccountSpeedPolicyResult, error)
}

type RegionalAccountAgentHTTPClient struct {
	Resolver   RegionalAgentResolver
	HTTPClient *http.Client
}

var _ RegionalAccountSpeedPolicyAgent = (*RegionalAccountAgentHTTPClient)(nil)

type RegionalAccountSpeedPolicyResult struct {
	AccountRef string
	OperationID string
	State string
	SpeedMbps float64
	AppliedDevices *int
}

type regionalAccountSpeedPolicyRequest struct {
	OperationID string  `json:"operation_id"`
	DeviceID    string  `json:"device_id"`
	SpeedMbps   float64 `json:"speed_mbps"`
}

type regionalAccountSpeedPolicyResponse struct {
	AccountRef string  `json:"account_ref"`
	OperationID string `json:"operation_id"`
	State string `json:"state"`
	SpeedMbps float64 `json:"speed_mbps"`
	AppliedDevices *int `json:"applied_devices,omitempty"`
}

// SetAccountSpeedLimit applies an account-wide speed policy in one region.
// Account and device IDs must come from the authenticated central account
// database; the caller must persist and reuse operationID for retries.
func (c *RegionalAccountAgentHTTPClient) SetAccountSpeedLimit(ctx context.Context, regionID, accountRef, deviceID, operationID string, speedMbps float64) (RegionalAccountSpeedPolicyResult, error) {
	accountRef = strings.ToLower(strings.TrimSpace(accountRef))
	deviceID = strings.ToLower(strings.TrimSpace(deviceID))
	operationID = strings.ToLower(strings.TrimSpace(operationID))
	if !clientConfigUUIDPattern.MatchString(accountRef) ||
		!clientConfigUUIDPattern.MatchString(deviceID) ||
		!clientConfigUUIDPattern.MatchString(operationID) {
		return RegionalAccountSpeedPolicyResult{}, errors.New("invalid account speed policy identity")
	}
	if err := validateRegionalSpeedMbps(speedMbps); err != nil {
		return RegionalAccountSpeedPolicyResult{}, err
	}
	var response regionalAccountSpeedPolicyResponse
	request := regionalAccountSpeedPolicyRequest{OperationID: operationID, DeviceID: deviceID, SpeedMbps: speedMbps}
	if err := c.call(ctx, regionID, http.MethodPost, []string{"v1", "accounts", accountRef, "speed-limit"}, request, &response); err != nil {
		return RegionalAccountSpeedPolicyResult{}, err
	}
	if response.AccountRef != accountRef || response.OperationID != operationID ||
		response.State != "committed" || response.SpeedMbps != speedMbps ||
		(response.AppliedDevices != nil && (*response.AppliedDevices < 0 || *response.AppliedDevices > 100000)) {
		return RegionalAccountSpeedPolicyResult{}, errors.New("regional agent returned mismatched speed policy result")
	}
	return RegionalAccountSpeedPolicyResult{
		AccountRef: response.AccountRef, OperationID: response.OperationID,
		State: response.State, SpeedMbps: response.SpeedMbps,
		AppliedDevices: response.AppliedDevices,
	}, nil
}

func validateRegionalSpeedMbps(speed float64) error {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 || (speed > 0 && speed < 0.1) || speed > 10000 {
		return errors.New("speed limit must be a finite value 0 (unlimited) or between 0.1 and 10000 Mbps")
	}
	scaled := speed * 1000
	if math.Abs(scaled-math.Round(scaled)) > 1e-7 {
		return errors.New("speed limit supports at most three decimal places")
	}
	return nil
}

type regionalAccountRequest struct {
	AccountRef string `json:"account_ref"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
}

type regionalAccountResponse struct {
	AccountRef    string `json:"account_ref"`
	ClientPassword string `json:"client_password"`
	Ports          string `json:"ports"`
	PublicIP       string `json:"public_ip"`
	ExpiresAt      int64  `json:"expires_at"`
	Status         string `json:"status"`
}

func (c *RegionalAccountAgentHTTPClient) ProvisionAccount(ctx context.Context, regionID, accountRef string, expiresAt time.Time) (RegionalAccountStatus, error) {
	if !expiresAt.IsZero() && !expiresAt.After(time.Now()) {
		return RegionalAccountStatus{}, errors.New("account expiry must be in the future")
	}
	var response regionalAccountResponse
	if err := c.call(ctx, regionID, "POST", []string{"v1", "accounts", "provision"}, regionalAccountRequest{AccountRef: accountRef, ExpiresAt: regionalExpiryUnix(expiresAt)}, &response); err != nil {
		return RegionalAccountStatus{}, err
	}
	status, err := validateRegionalAccountResponse(response, accountRef)
	if err != nil { return RegionalAccountStatus{}, err }
	if status.Status != "active" || !regionalExpirySatisfies(status.ExpiresAt, expiresAt) {
		return RegionalAccountStatus{}, errors.New("regional agent did not confirm active provisioned account")
	}
	return status, nil
}

func (c *RegionalAccountAgentHTTPClient) AccountStatus(ctx context.Context, regionID, accountRef string) (RegionalAccountStatus, error) {
	if !clientConfigUUIDPattern.MatchString(accountRef) { return RegionalAccountStatus{}, errors.New("invalid account reference") }
	var response regionalAccountResponse
	if err := c.call(ctx, regionID, "GET", []string{"v1", "accounts", accountRef, "connection"}, nil, &response); err != nil {
		return RegionalAccountStatus{}, err
	}
	status, err := validateRegionalAccountResponse(response, accountRef)
	if err != nil { return RegionalAccountStatus{}, err }
	return status, nil
}

func (c *RegionalAccountAgentHTTPClient) SetAccountActive(ctx context.Context, regionID, accountRef string, active bool) error {
	action := "deactivate"
	if active { action = "activate" }
	var response struct {
		AccountRef string `json:"account_ref"`
		Status string `json:"status"`
	}
	if err := c.call(ctx, regionID, "POST", []string{"v1", "accounts", action}, regionalAccountRequest{AccountRef: accountRef}, &response); err != nil {
		return err
	}
	expected := "disabled"
	if active { expected = "active" }
	if response.AccountRef != accountRef || response.Status != expected {
		return errors.New("regional agent returned mismatched account action result")
	}
	return nil
}

func validateRegionalAccountResponse(response regionalAccountResponse, accountRef string) (RegionalAccountStatus, error) {
	if response.AccountRef != accountRef || strings.TrimSpace(response.ClientPassword) == "" ||
		strings.TrimSpace(response.Ports) == "" || response.ExpiresAt < 0 ||
		(response.Status != "active" && response.Status != "disabled") {
		return RegionalAccountStatus{}, errors.New("regional agent returned incomplete account metadata")
	}
	expiry := time.Time{}
	if response.ExpiresAt > 0 { expiry = time.Unix(response.ExpiresAt, 0).UTC() }
	return RegionalAccountStatus{
		AccountRef: response.AccountRef, Status: response.Status, Ports: response.Ports,
		PublicIP: response.PublicIP, ExpiresAt: expiry,
	}, nil
}

func (c *RegionalAccountAgentHTTPClient) call(ctx context.Context, regionID, method string, path []string, input, output any) error {
	if c == nil || c.Resolver == nil { return errors.New("regional account agent resolver is required") }
	if !regionIDPattern.MatchString(regionID) { return errors.New("invalid region id") }
	if len(path) == 0 { return errors.New("regional endpoint path is required") }
	target, err := c.Resolver.ResolveRegionalAgent(ctx, regionID)
	if err != nil { return errors.New("regional account agent is unavailable") }
	base, err := validateRegionalAgentTarget(target)
	if err != nil { return err }
	endpoint := base.JoinPath(path...)
	client := c.HTTPClient
	if client == nil { client = secureRegionalHTTPClient() }
	var body io.Reader
	if input != nil {
		encoded, marshalErr := json.Marshal(input)
		if marshalErr != nil { return errors.New("could not encode regional account request") }
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), body)
	if err != nil { return errors.New("could not create regional account request") }
	request.Header.Set("Authorization", "Bearer "+target.BearerToken)
	request.Header.Set("Accept", "application/json")
	if input != nil { request.Header.Set("Content-Type", "application/json") }
	response, err := client.Do(request)
	if err != nil { return errors.New("regional account agent request failed") }
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
		if response.StatusCode == http.StatusNotFound { return ErrRegionalAccountNotFound }
		return errors.New("regional account agent rejected the operation")
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil { return errors.New("regional account agent returned invalid metadata") }
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF { return errors.New("regional account agent returned trailing response data") }
	return nil
}


func regionalExpiryUnix(expiry time.Time) int64 {
	if expiry.IsZero() { return 0 }
	return expiry.Unix()
}
