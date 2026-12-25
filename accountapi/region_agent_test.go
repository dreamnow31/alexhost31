package accountapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wg-turn-client/regionagent"
)

type testRegionAgentEndpointStore struct {
	endpoint RegionAgentEndpoint
	err error
	gotRegion string
}

func (s *testRegionAgentEndpointStore) GetRegionAgentEndpoint(regionID string) (RegionAgentEndpoint, error) {
	s.gotRegion = regionID
	return s.endpoint, s.err
}

type testRegionAgentCredentialsProvider struct {
	credentials RegionAgentCredentials
	err error
	gotRegion string
	calls int
}

func (p *testRegionAgentCredentialsProvider) Load(regionID string) (RegionAgentCredentials, error) {
	p.calls++
	p.gotRegion = regionID
	return p.credentials, p.err
}

type testRegionAgentClient struct {
	request regionagent.Request
	response regionagent.Response
	err error
	closed bool
}

func (c *testRegionAgentClient) Execute(_ context.Context, request regionagent.Request) (regionagent.Response, error) {
	c.request = request
	return c.response, c.err
}

func (c *testRegionAgentClient) CloseIdleConnections() { c.closed = true }

func TestRegionAgentRouterLoadsRegionScopedIdentityAndExecutes(t *testing.T) {
	endpoints := &testRegionAgentEndpointStore{endpoint: RegionAgentEndpoint{
		RegionID: "de-1",
		BaseURL: "https://agent.de-1.internal:56010",
		ServerName: "agent.de-1.internal",
	}}
	credentials := &testRegionAgentCredentialsProvider{credentials: RegionAgentCredentials{
		ClientCertificatePEM: []byte("client-cert"),
		ClientPrivateKeyPEM: []byte("client-key"),
		RootCAPEM: []byte("root-ca"),
	}}
	router, err := NewRegionAgentRouter(endpoints, credentials, 4*time.Second)
	if err != nil { t.Fatal(err) }
	fakeClient := &testRegionAgentClient{response: regionagent.Response{
		Version: regionagent.ProtocolVersion,
		OK: true,
		RegionID: "de-1",
		OperationID: "op-001",
		State: "prepared",
	}}
	var config regionagent.ClientConfig
	router.newClient = func(got regionagent.ClientConfig) (regionAgentClient, error) {
		config = got
		return fakeClient, nil
	}
	request := regionagent.Request{
		Version: regionagent.ProtocolVersion,
		RegionID: "de-1",
		OperationID: "op-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: regionagent.ActionPrepare,
	}
	response, err := router.Execute(context.Background(), request)
	if err != nil { t.Fatalf("route region-agent request: %v", err) }
	if !response.OK || response.RegionID != "de-1" || response.State != "prepared" {
		t.Fatalf("unexpected region-agent response: %+v", response)
	}
	if endpoints.gotRegion != "de-1" || credentials.gotRegion != "de-1" || credentials.calls != 1 {
		t.Fatalf("wrong region lookup: endpoint=%q credentials=%q calls=%d", endpoints.gotRegion, credentials.gotRegion, credentials.calls)
	}
	if config.RegionID != "de-1" || config.BaseURL != endpoints.endpoint.BaseURL ||
		config.ServerName != endpoints.endpoint.ServerName || config.Timeout != 4*time.Second ||
		string(config.ClientCertificatePEM) != "client-cert" ||
		string(config.ClientPrivateKeyPEM) != "client-key" || string(config.RootCAPEM) != "root-ca" {
		t.Fatalf("mTLS client was configured with wrong region identity: %+v", config)
	}
	if fakeClient.request != request || !fakeClient.closed {
		t.Fatalf("request was not forwarded/closed correctly: request=%+v closed=%v", fakeClient.request, fakeClient.closed)
	}
}

func TestRegionAgentRouterStopsBeforeLoadingCredentialsWhenRegionUnavailable(t *testing.T) {
	endpoints := &testRegionAgentEndpointStore{err: ErrRegionAgentUnavailable}
	credentials := &testRegionAgentCredentialsProvider{}
	router, err := NewRegionAgentRouter(endpoints, credentials, 0)
	if err != nil { t.Fatal(err) }
	_, err = router.Execute(context.Background(), regionagent.Request{
		Version: regionagent.ProtocolVersion,
		RegionID: "de-1",
		OperationID: "op-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: regionagent.ActionPrepare,
	})
	if !errors.Is(err, ErrRegionAgentUnavailable) {
		t.Fatalf("unavailable region error=%v", err)
	}
	if credentials.calls != 0 {
		t.Fatal("credentials were loaded for a disabled region")
	}
}

func TestRegionAgentRouterRejectsMismatchedEndpointRegion(t *testing.T) {
	endpoints := &testRegionAgentEndpointStore{endpoint: RegionAgentEndpoint{RegionID: "de-2"}}
	credentials := &testRegionAgentCredentialsProvider{}
	router, err := NewRegionAgentRouter(endpoints, credentials, time.Second)
	if err != nil { t.Fatal(err) }
	_, err = router.Execute(context.Background(), regionagent.Request{
		Version: regionagent.ProtocolVersion,
		RegionID: "de-1",
		OperationID: "op-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: regionagent.ActionStatus,
	})
	if err == nil {
		t.Fatal("mismatched region endpoint was accepted")
	}
	if credentials.calls != 0 {
		t.Fatal("credentials were loaded for a mismatched endpoint")
	}
}

func TestFileRegionAgentCredentialsRequirePrivateFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil { t.Fatal(err) }
	regionDir := filepath.Join(root, "de-1")
	if err := os.Mkdir(regionDir, 0700); err != nil { t.Fatal(err) }
	for name, mode := range map[string]os.FileMode{
		"client.crt": 0644,
		"client.key": 0600,
		"ca.pem": 0644,
	} {
		if err := os.WriteFile(filepath.Join(regionDir, name), []byte(name+"-pem"), mode); err != nil { t.Fatal(err) }
	}
	loader, err := NewFileRegionAgentCredentials(root)
	if err != nil { t.Fatal(err) }
	credentials, err := loader.Load("de-1")
	if err != nil { t.Fatalf("load region credentials: %v", err) }
	if string(credentials.ClientCertificatePEM) != "client.crt-pem" ||
		string(credentials.ClientPrivateKeyPEM) != "client.key-pem" ||
		string(credentials.RootCAPEM) != "ca.pem-pem" {
		t.Fatalf("unexpected region credentials: %+v", credentials)
	}

	if err := os.Chmod(filepath.Join(regionDir, "client.key"), 0644); err != nil { t.Fatal(err) }
	if _, err := loader.Load("de-1"); err == nil {
		t.Fatal("group/world-readable private key was accepted")
	}
	for _, invalidID := range []string{"../de-1", "..", "."} {
		if _, err := loader.Load(invalidID); err == nil {
			t.Fatalf("path traversal region ID %q was accepted", invalidID)
		}
	}
}

func TestFileRegionAgentCredentialsRejectSymlinkAndInsecureDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil { t.Fatal(err) }
	regionDir := filepath.Join(root, "de-1")
	if err := os.Mkdir(regionDir, 0700); err != nil { t.Fatal(err) }
	for _, name := range []string{"client.crt", "ca.pem"} {
		if err := os.WriteFile(filepath.Join(regionDir, name), []byte(name), 0644); err != nil { t.Fatal(err) }
	}
	target := filepath.Join(regionDir, "real.key")
	if err := os.WriteFile(target, []byte("secret"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, filepath.Join(regionDir, "client.key")); err != nil { t.Fatal(err) }
	loader, err := NewFileRegionAgentCredentials(root)
	if err != nil { t.Fatal(err) }
	if _, err := loader.Load("de-1"); err == nil {
		t.Fatal("symlinked private key was accepted")
	}
	if err := os.Chmod(regionDir, 0755); err != nil { t.Fatal(err) }
	if _, err := loader.Load("de-1"); err == nil {
		t.Fatal("world-accessible region credential directory was accepted")
	}
}

func TestNewFileRegionAgentCredentialsRejectsInsecureRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0755); err != nil { t.Fatal(err) }
	if _, err := NewFileRegionAgentCredentials(root); err == nil {
		t.Fatal("world-accessible credentials root was accepted")
	}
}
