package accountapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RegionalAgentTarget is resolved from trusted server-side region configuration.
// Tokens must come from a secret store/environment, never from an account request.
type RegionalAgentTarget struct {
	BaseURL string
	BearerToken string
}

// RegionalAgentResolver maps a region ID to its configured agent endpoint and secret.
type RegionalAgentResolver interface {
	ResolveRegionalAgent(context.Context, string) (RegionalAgentTarget, error)
}

// RegionalAgentHTTPClient executes the versioned per-device agent contract.
// It fails closed unless the agent advertises the exact protocol as verified.
type RegionalAgentHTTPClient struct {
	Resolver RegionalAgentResolver
	HTTPClient *http.Client
	ContractVersion string
}

type regionalCapabilityResponse struct {
	RegionID string `json:"region_id"`
	AgentVersion string `json:"agent_version"`
	ContractVersion string `json:"contract_version"`
	Protocols []struct {
		Mode string `json:"mode"`
		AdapterVersion string `json:"adapter_version"`
		Verified bool `json:"verified"`
	} `json:"protocols"`
}

type regionalOperationRequest struct {
	OperationID string `json:"operation_id"`
	ConfigurationID string `json:"configuration_id"`
	AccountID string `json:"account_id"`
	DeviceID string `json:"device_id"`
	RegionID string `json:"region_id"`
	ProtocolMode string `json:"protocol_mode"`
	ConfigVersion int64 `json:"config_version"`
	Payload json.RawMessage `json:"metadata"`
}

type regionalOperationResponse struct {
	OperationID string `json:"operation_id"`
	ConfigurationID string `json:"configuration_id"`
	ConfigVersion int64 `json:"config_version"`
	Status string `json:"status"`
	AdapterVersion string `json:"adapter_version"`
}

// ExecuteClientConfigOperation satisfies ClientConfigOperationExecutor.
func (c *RegionalAgentHTTPClient) ExecuteClientConfigOperation(ctx context.Context, op ClientConfigOperation) (string, error) {
	if c == nil || c.Resolver == nil { return "regional_client_not_configured", errors.New("regional agent resolver is required") }
	if err := op.validate(); err != nil { return "invalid_operation", err }
	target, err := c.Resolver.ResolveRegionalAgent(ctx, op.RegionID)
	if err != nil { return "regional_target_unavailable", errors.New("regional agent target unavailable") }
	base, err := validateRegionalAgentTarget(target)
	if err != nil { return "regional_target_invalid", err }
	client := regionalHTTPClient(c.HTTPClient)

	capabilityURL := base.JoinPath("v1", "capabilities")
	var caps regionalCapabilityResponse
	if err := c.doJSON(ctx, client, target.BearerToken, http.MethodGet, capabilityURL, nil, &caps); err != nil {
		return "regional_capability_check_failed", err
	}
	expectedContract := c.ContractVersion
	if expectedContract == "" { expectedContract = "1" }
	if caps.RegionID != op.RegionID || caps.ContractVersion != expectedContract {
		return "regional_contract_mismatch", errors.New("regional agent identity or contract version mismatch")
	}
	verifiedAdapterVersion := ""
	for _, p := range caps.Protocols {
		if p.Mode == op.ProtocolMode && p.Verified && strings.TrimSpace(p.AdapterVersion) != "" {
			verifiedAdapterVersion = p.AdapterVersion
			break
		}
	}
	if verifiedAdapterVersion == "" { return "regional_protocol_not_verified", errors.New("regional agent has no verified adapter for requested protocol") }

	action := string(op.Type)
	if !op.Type.valid() { return "invalid_operation", errors.New("unsupported regional operation") }
	endpoint := base.JoinPath("v1", "configurations", op.ConfigurationID, action)
	request := regionalOperationRequest{
		OperationID: op.OperationID, ConfigurationID: op.ConfigurationID,
		AccountID: op.AccountID, DeviceID: op.DeviceID, RegionID: op.RegionID,
		ProtocolMode: op.ProtocolMode, ConfigVersion: op.ConfigVersion,
		Payload: append(json.RawMessage(nil), op.Payload...),
	}
	body, err := json.Marshal(request)
	if err != nil { return "invalid_operation", errors.New("could not encode regional operation") }
	var response regionalOperationResponse
	if err := c.doJSON(ctx, client, target.BearerToken, http.MethodPost, endpoint, body, &response); err != nil {
		return "regional_operation_rejected", err
	}
	if response.OperationID != op.OperationID || response.ConfigurationID != op.ConfigurationID ||
		response.ConfigVersion != op.ConfigVersion || strings.TrimSpace(response.Status) == "" || response.AdapterVersion != verifiedAdapterVersion {
		return "regional_response_mismatch", errors.New("regional agent returned mismatched operation metadata")
	}
	return "", nil
}

func validateRegionalAgentTarget(target RegionalAgentTarget) (*url.URL, error) {
	if len(target.BearerToken) < 32 || len(target.BearerToken) > 256 {
		return nil, errors.New("regional agent token is invalid")
	}
	u, err := url.Parse(strings.TrimSpace(target.BaseURL))
	if err != nil || u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("regional agent URL must be an HTTPS URL without userinfo, query or fragment")
	}
	return u, nil
}

func secureRegionalHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &http.Client{
		Transport: transport, Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}


// regionalHTTPClient applies transport policy even to injected clients. A
// regional agent must never redirect a bearer-authenticated request to another
// endpoint, and every call must retain a finite upper bound on its duration.
func regionalHTTPClient(client *http.Client) *http.Client {
	if client == nil {
		return secureRegionalHTTPClient()
	}
	safe := *client
	if safe.Timeout <= 0 || safe.Timeout > 12*time.Second {
		safe.Timeout = 12 * time.Second
	}
	transport := safe.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	if standard, ok := transport.(*http.Transport); ok {
		cloned := standard.Clone()
		tlsConfig := &tls.Config{}
		if cloned.TLSClientConfig != nil {
			tlsConfig = cloned.TLSClientConfig.Clone()
		}
		if tlsConfig.MinVersion < tls.VersionTLS12 {
			tlsConfig.MinVersion = tls.VersionTLS12
		}
		cloned.TLSClientConfig = tlsConfig
		safe.Transport = cloned
	}
	safe.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &safe
}

func (c *RegionalAgentHTTPClient) doJSON(ctx context.Context, client *http.Client, token, method string, endpoint *url.URL, body []byte, out any) error {
	var reader io.Reader
	if body != nil { reader = bytes.NewReader(body) }
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), reader)
	if err != nil { return errors.New("could not create regional request") }
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil { req.Header.Set("Content-Type", "application/json") }
	resp, err := client.Do(req)
	if err != nil { return errors.New("regional agent request failed") }
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("regional agent returned HTTP %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, 32<<10)
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil { return errors.New("regional agent returned invalid metadata response") }
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF { return errors.New("regional agent returned trailing response data") }
	return nil
}
