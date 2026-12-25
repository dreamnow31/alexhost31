package regionagent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ClientConfig struct {
	BaseURL string
	RegionID string
	ServerName string
	ClientCertificatePEM []byte
	ClientPrivateKeyPEM []byte
	RootCAPEM []byte
	Timeout time.Duration
}

type Client struct {
	baseURL *url.URL
	regionID string
	http *http.Client
}

type HTTPError struct {
	StatusCode int
	Code string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("region-agent returned HTTP %d (%s)", e.StatusCode, e.Code)
}

func NewClient(config ClientConfig) (*Client, error) {
	if !validIdentifier(config.RegionID, 64) {
		return nil, errors.New("invalid region-agent client region ID")
	}
	baseURL, err := url.Parse(config.BaseURL)
	if err != nil || baseURL.Scheme != "https" || baseURL.Host == "" ||
		baseURL.User != nil || baseURL.RawQuery != "" || baseURL.Fragment != "" ||
		(baseURL.Path != "" && baseURL.Path != "/") {
		return nil, errors.New("region-agent URL must be a bare HTTPS origin")
	}
	if strings.TrimSpace(config.ServerName) == "" {
		return nil, errors.New("region-agent TLS server name is required")
	}
	if net.ParseIP(baseURL.Hostname()) == nil && !strings.EqualFold(baseURL.Hostname(), config.ServerName) {
		return nil, errors.New("region-agent TLS server name must match the configured DNS host")
	}
	certificate, err := tls.X509KeyPair(config.ClientCertificatePEM, config.ClientPrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("load region-agent client certificate: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(config.RootCAPEM) {
		return nil, errors.New("region-agent root CA bundle contains no valid certificates")
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if timeout > 30*time.Second {
		return nil, errors.New("region-agent HTTP timeout exceeds 30 seconds")
	}
	expectedServerSPIFFE := "spiffe://alexhost31/region/" + config.RegionID
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
		ServerName: config.ServerName,
		RootCAs: roots,
		Certificates: []tls.Certificate{certificate},
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
				return errors.New("region-agent server certificate was not verified")
			}
			for _, identity := range state.PeerCertificates[0].URIs {
				if identity != nil && identity.String() == expectedServerSPIFFE {
					return nil
				}
			}
			return errors.New("region-agent server SPIFFE identity does not match configured region")
		},
	}
	transport := &http.Transport{
		Proxy: nil,
		TLSClientConfig: tlsConfig,
		ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: 5 * time.Second,
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout: 30 * time.Second,
		MaxIdleConnsPerHost: 4,
		MaxConnsPerHost: 8,
	}
	client := &http.Client{
		Transport: transport,
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	baseURL.Path = ""
	baseURL.RawPath = ""
	return &Client{baseURL: baseURL, regionID: config.RegionID, http: client}, nil
}

func (c *Client) Execute(ctx context.Context, request Request) (Response, error) {
	if c == nil || c.http == nil || c.baseURL == nil || ctx == nil {
		return Response{}, errors.New("region-agent client is not configured")
	}
	if err := validateRequest(request); err != nil {
		return Response{}, err
	}
	if request.RegionID != c.regionID {
		return Response{}, errors.New("region-agent request targets a different region")
	}
	body, err := json.Marshal(request)
	if err != nil {
		return Response{}, err
	}
	target := *c.baseURL
	target.Path = actionPath(request.Action)
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "application/json")
	httpResponse, err := c.http.Do(httpRequest)
	if err != nil {
		return Response{}, fmt.Errorf("call authenticated region agent: %w", err)
	}
	defer httpResponse.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(httpResponse.Body, MaxResponseBytes+1))
	if err != nil {
		return Response{}, fmt.Errorf("read region-agent response: %w", err)
	}
	response, err := decodeResponse(responseBody)
	if err != nil {
		return Response{}, fmt.Errorf("decode region-agent response: %w", err)
	}
	if response.RegionID != c.regionID || (response.OperationID != "" && response.OperationID != request.OperationID) {
		return Response{}, errors.New("region-agent response binding mismatch")
	}
	if httpResponse.StatusCode != http.StatusOK {
		return response, &HTTPError{StatusCode: httpResponse.StatusCode, Code: response.Code}
	}
	return response, nil
}

func (c *Client) CloseIdleConnections() {
	if c != nil && c.http != nil {
		c.http.CloseIdleConnections()
	}
}
