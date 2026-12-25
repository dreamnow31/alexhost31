package accountapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wg-turn-client/regionagent"
)

var ErrRegionAgentUnavailable = errors.New("region agent is unavailable")

type RegionAgentEndpoint struct {
	RegionID string
	BaseURL string
	ServerName string
}

type RegionAgentEndpointStore interface {
	GetRegionAgentEndpoint(regionID string) (RegionAgentEndpoint, error)
}

type RegionAgentCredentials struct {
	ClientCertificatePEM []byte
	ClientPrivateKeyPEM []byte
	RootCAPEM []byte
}

type RegionAgentCredentialsProvider interface {
	Load(regionID string) (RegionAgentCredentials, error)
}

type FileRegionAgentCredentials struct {
	rootDir string
}

func NewFileRegionAgentCredentials(rootDir string) (*FileRegionAgentCredentials, error) {
	if strings.TrimSpace(rootDir) == "" || !filepath.IsAbs(rootDir) || filepath.Clean(rootDir) != rootDir {
		return nil, errors.New("region-agent credentials directory must be absolute and canonical")
	}
	info, err := os.Lstat(rootDir)
	if err != nil {
		return nil, fmt.Errorf("inspect region-agent credentials directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("region-agent credentials directory must be a non-symlink directory with mode 0700 or stricter")
	}
	return &FileRegionAgentCredentials{rootDir: rootDir}, nil
}

func (l *FileRegionAgentCredentials) Load(regionID string) (RegionAgentCredentials, error) {
	if l == nil || l.rootDir == "" || !validRegionAgentID(regionID) {
		return RegionAgentCredentials{}, errors.New("invalid region-agent credential lookup")
	}
	regionDir := filepath.Join(l.rootDir, regionID)
	dirInfo, err := os.Lstat(regionDir)
	if err != nil {
		return RegionAgentCredentials{}, fmt.Errorf("inspect region-agent credential directory: %w", err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || dirInfo.Mode().Perm()&0077 != 0 {
		return RegionAgentCredentials{}, errors.New("region-agent credential directory must be private and not a symlink")
	}
	cert, err := readRegionAgentCredential(filepath.Join(regionDir, "client.crt"), false)
	if err != nil { return RegionAgentCredentials{}, err }
	key, err := readRegionAgentCredential(filepath.Join(regionDir, "client.key"), true)
	if err != nil { return RegionAgentCredentials{}, err }
	ca, err := readRegionAgentCredential(filepath.Join(regionDir, "ca.pem"), false)
	if err != nil { return RegionAgentCredentials{}, err }
	return RegionAgentCredentials{
		ClientCertificatePEM: cert,
		ClientPrivateKeyPEM: key,
		RootCAPEM: ca,
	}, nil
}

func readRegionAgentCredential(path string, private bool) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect region-agent credential file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > 64<<10 {
		return nil, errors.New("region-agent credential must be a bounded regular file, not a symlink")
	}
	if private && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("region-agent client private key must have mode 0600 or stricter")
	}
	if !private && info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("region-agent certificate files must not be group/world writable")
	}
	data, err := os.ReadFile(path)
	if err != nil { return nil, fmt.Errorf("read region-agent credential file: %w", err) }
	return data, nil
}

type regionAgentClient interface {
	Execute(context.Context, regionagent.Request) (regionagent.Response, error)
	CloseIdleConnections()
}

type regionAgentClientFactory func(regionagent.ClientConfig) (regionAgentClient, error)

type RegionAgentRouter struct {
	endpoints RegionAgentEndpointStore
	credentials RegionAgentCredentialsProvider
	timeout time.Duration
	newClient regionAgentClientFactory
}

func NewRegionAgentRouter(endpoints RegionAgentEndpointStore, credentials RegionAgentCredentialsProvider, timeout time.Duration) (*RegionAgentRouter, error) {
	if endpoints == nil || credentials == nil {
		return nil, errors.New("region-agent endpoint store and credentials provider are required")
	}
	if timeout <= 0 { timeout = 5 * time.Second }
	if timeout > 30*time.Second { return nil, errors.New("region-agent timeout exceeds 30 seconds") }
	return &RegionAgentRouter{
		endpoints: endpoints,
		credentials: credentials,
		timeout: timeout,
		newClient: func(config regionagent.ClientConfig) (regionAgentClient, error) {
			return regionagent.NewClient(config)
		},
	}, nil
}

// Execute resolves the operator-enabled region endpoint and its region-scoped
// mTLS identity on every call. Credentials are not cached, so certificate
// rotation takes effect without a process restart.
func (r *RegionAgentRouter) Execute(ctx context.Context, request regionagent.Request) (regionagent.Response, error) {
	if r == nil || r.endpoints == nil || r.credentials == nil || r.newClient == nil || ctx == nil {
		return regionagent.Response{}, errors.New("region-agent router is not configured")
	}
	endpoint, err := r.endpoints.GetRegionAgentEndpoint(request.RegionID)
	if err != nil { return regionagent.Response{}, err }
	if endpoint.RegionID != request.RegionID {
		return regionagent.Response{}, errors.New("region-agent endpoint store returned a different region")
	}
	credentials, err := r.credentials.Load(request.RegionID)
	if err != nil { return regionagent.Response{}, fmt.Errorf("load region-agent mTLS identity: %w", err) }
	client, err := r.newClient(regionagent.ClientConfig{
		BaseURL: endpoint.BaseURL,
		RegionID: endpoint.RegionID,
		ServerName: endpoint.ServerName,
		ClientCertificatePEM: credentials.ClientCertificatePEM,
		ClientPrivateKeyPEM: credentials.ClientPrivateKeyPEM,
		RootCAPEM: credentials.RootCAPEM,
		Timeout: r.timeout,
	})
	if err != nil { return regionagent.Response{}, fmt.Errorf("configure region-agent mTLS client: %w", err) }
	defer client.CloseIdleConnections()
	return client.Execute(ctx, request)
}

func (s *PostgresStore) GetRegionAgentEndpoint(regionID string) (RegionAgentEndpoint, error) {
	if !validRegionAgentID(regionID) {
		return RegionAgentEndpoint{}, errors.New("invalid region ID")
	}
	var enabled, regionEnabled, maintenance bool
	var status string
	var baseURL, serverName sql.NullString
	err := s.db.QueryRow(
		"SELECT agent_enabled, is_enabled, maintenance, status, agent_base_url, agent_tls_server_name FROM regions WHERE id=$1",
		regionID,
	).Scan(&enabled, &regionEnabled, &maintenance, &status, &baseURL, &serverName)
	if errors.Is(err, sql.ErrNoRows) {
		return RegionAgentEndpoint{}, ErrRegionAgentUnavailable
	}
	if err != nil { return RegionAgentEndpoint{}, fmt.Errorf("load region-agent endpoint: %w", err) }
	if !enabled || !regionEnabled || maintenance || status == "offline" || status == "maintenance" ||
		!baseURL.Valid || !serverName.Valid || strings.TrimSpace(baseURL.String) == "" ||
		strings.TrimSpace(serverName.String) == "" {
		return RegionAgentEndpoint{}, ErrRegionAgentUnavailable
	}
	return RegionAgentEndpoint{
		RegionID: regionID,
		BaseURL: strings.TrimSpace(baseURL.String),
		ServerName: strings.TrimSpace(serverName.String),
	}, nil
}

func validRegionAgentID(value string) bool {
	if value == "" || value == "." || value == ".." || len(value) > 64 || strings.TrimSpace(value) != value { return false }
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
			!(r >= '0' && r <= '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}
