package regionagent

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
	"strings"
)

const testSPIFFE = "spiffe://alexhost31/control-plane"

type testExecutor struct {
	request localRequest
	response localResponse
	err error
}

func (e *testExecutor) Execute(_ context.Context, request localRequest) (localResponse, error) {
	e.request = request
	return e.response, e.err
}

type testPKI struct {
	caPEM []byte
	serverCertPEM []byte
	serverKeyPEM []byte
	wrongServerCertPEM []byte
	wrongServerKeyPEM []byte
	clientCertPEM []byte
	clientKeyPEM []byte
	wrongClientCertPEM []byte
	wrongClientKeyPEM []byte
}

func makeTestCertificate(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, template *x509.Certificate, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func makeTestPKI(t *testing.T) testPKI {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { t.Fatal(err) }
	now := time.Now()
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{CommonName: "AlexHost31 test CA"},
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil { t.Fatal(err) }
	ca, err := x509.ParseCertificate(caDER)
	if err != nil { t.Fatal(err) }
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { t.Fatal(err) }
	serverURI, err := url.Parse("spiffe://alexhost31/region/de-1")
	if err != nil { t.Fatal(err) }
	serverCert := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject: pkix.Name{CommonName: "region.test"},
		DNSNames: []string{"region.test"},
		URIs: []*url.URL{serverURI},
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	serverCertPEM := makeTestCertificate(t, ca, caKey, serverCert, serverKey)
	serverKeyDER, err := x509.MarshalPKCS8PrivateKey(serverKey)
	if err != nil { t.Fatal(err) }
	serverKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: serverKeyDER})

	wrongServerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { t.Fatal(err) }
	wrongServerURI, err := url.Parse("spiffe://alexhost31/region/de-2")
	if err != nil { t.Fatal(err) }
	wrongServerTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(5),
		Subject: pkix.Name{CommonName: "region.test"},
		DNSNames: []string{"region.test"},
		URIs: []*url.URL{wrongServerURI},
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	wrongServerCertPEM := makeTestCertificate(t, ca, caKey, wrongServerTemplate, wrongServerKey)
	wrongServerKeyDER, err := x509.MarshalPKCS8PrivateKey(wrongServerKey)
	if err != nil { t.Fatal(err) }
	wrongServerKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: wrongServerKeyDER})

	makeClient := func(serial int64, uri string) ([]byte, []byte) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil { t.Fatal(err) }
		parsedURI, err := url.Parse(uri)
		if err != nil { t.Fatal(err) }
		template := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject: pkix.Name{CommonName: "central-control-plane"},
			URIs: []*url.URL{parsedURI},
			NotBefore: now.Add(-time.Hour),
			NotAfter: now.Add(time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		}
		certPEM := makeTestCertificate(t, ca, caKey, template, key)
		keyDER, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil { t.Fatal(err) }
		return certPEM, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	}
	clientCert, clientKey := makeClient(3, testSPIFFE)
	wrongCert, wrongKey := makeClient(4, "spiffe://alexhost31/untrusted")
	return testPKI{
		caPEM: caPEM,
		serverCertPEM: serverCertPEM,
		serverKeyPEM: serverKeyPEM,
		wrongServerCertPEM: wrongServerCertPEM,
		wrongServerKeyPEM: wrongServerKeyPEM,
		clientCertPEM: clientCert,
		clientKeyPEM: clientKey,
		wrongClientCertPEM: wrongCert,
		wrongClientKeyPEM: wrongKey,
	}
}

func startMTLSTestServer(t *testing.T, pki testPKI, expectedSPIFFE string, executor LocalExecutor) *httptest.Server {
	return startMTLSTestServerWithCertificate(t, pki, expectedSPIFFE, executor, pki.serverCertPEM, pki.serverKeyPEM)
}

func startMTLSTestServerWithCertificate(t *testing.T, pki testPKI, expectedSPIFFE string, executor LocalExecutor, certPEM, keyPEM []byte) *httptest.Server {
	t.Helper()
	handler, err := NewHandler(HandlerConfig{
		RegionID: "de-1",
		ExpectedClientSPIFFE: expectedSPIFFE,
		Executor: executor,
	})
	if err != nil { t.Fatal(err) }
	serverCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil { t.Fatal(err) }
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(pki.caPEM) { t.Fatal("failed to load test CA") }
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		Certificates: []tls.Certificate{serverCert},
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs: clientCAs,
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func testRegionAgentClient(t *testing.T, server *httptest.Server, pki testPKI, certPEM, keyPEM []byte) *Client {
	t.Helper()
	client, err := NewClient(ClientConfig{
		BaseURL: server.URL,
		RegionID: "de-1",
		ServerName: "region.test",
		ClientCertificatePEM: certPEM,
		ClientPrivateKeyPEM: keyPEM,
		RootCAPEM: pki.caPEM,
		Timeout: 3 * time.Second,
	})
	if err != nil { t.Fatal(err) }
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func TestRegionAgentClientUsesMutualTLSAndForwardsBoundRequest(t *testing.T) {
	pki := makeTestPKI(t)
	executor := &testExecutor{response: localResponse{
		Version: ProtocolVersion,
		OK: true,
		OperationID: "op-001",
		State: "prepared",
		ReservedIP: "10.66.66.2",
		PublicKey: "non-secret-public-key",
	}}
	server := startMTLSTestServer(t, pki, testSPIFFE, executor)
	client := testRegionAgentClient(t, server, pki, pki.clientCertPEM, pki.clientKeyPEM)
	response, err := client.Execute(context.Background(), Request{
		Version: ProtocolVersion,
		RegionID: "de-1",
		OperationID: "op-001",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: ActionPrepare,
	})
	if err != nil { t.Fatalf("execute mTLS request: %v", err) }
	if !response.OK || response.RegionID != "de-1" || response.ReservedIP != "10.66.66.2" {
		t.Fatalf("unexpected region-agent response: %+v", response)
	}
	if executor.request.OperationID != "op-001" || executor.request.Action != ActionPrepare ||
		executor.request.AccountID != "account-001" || executor.request.DeviceID != "device-001" {
		t.Fatalf("local executor received wrong request: %+v", executor.request)
	}
}

func TestRegionAgentRejectsClientCertificateWithWrongSPIFFEIdentity(t *testing.T) {
	pki := makeTestPKI(t)
	executor := &testExecutor{response: localResponse{Version: ProtocolVersion, OK: true, OperationID: "op-002"}}
	server := startMTLSTestServer(t, pki, testSPIFFE, executor)
	client := testRegionAgentClient(t, server, pki, pki.wrongClientCertPEM, pki.wrongClientKeyPEM)
	_, err := client.Execute(context.Background(), Request{
		Version: ProtocolVersion,
		RegionID: "de-1",
		OperationID: "op-002",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: ActionStatus,
	})
	agentErr, ok := err.(*HTTPError)
	if !ok || agentErr.StatusCode != 401 || agentErr.Code != "unauthorized_peer" {
		t.Fatalf("wrong SPIFFE identity error=%v, want HTTP 401 unauthorized_peer", err)
	}
	if executor.request.OperationID != "" {
		t.Fatal("unauthorized client certificate reached the local daemon executor")
	}
}

func TestRegionAgentClientRejectsUnsafeConfiguration(t *testing.T) {
	pki := makeTestPKI(t)
	base := ClientConfig{
		BaseURL: "https://region.test",
		RegionID: "de-1",
		ServerName: "region.test",
		ClientCertificatePEM: pki.clientCertPEM,
		ClientPrivateKeyPEM: pki.clientKeyPEM,
		RootCAPEM: pki.caPEM,
	}
	tests := []struct{name string; mutate func(*ClientConfig)}{
		{name: "plain HTTP", mutate: func(c *ClientConfig) { c.BaseURL = "http://region.test" }},
		{name: "URL path", mutate: func(c *ClientConfig) { c.BaseURL = "https://region.test/admin" }},
		{name: "URL credentials", mutate: func(c *ClientConfig) { c.BaseURL = "https://user:pass@region.test" }},
		{name: "missing client cert", mutate: func(c *ClientConfig) { c.ClientCertificatePEM = nil }},
		{name: "missing root CA", mutate: func(c *ClientConfig) { c.RootCAPEM = nil }},
		{name: "mismatched DNS server name", mutate: func(c *ClientConfig) { c.ServerName = "other.test" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := base
			test.mutate(&config)
			if _, err := NewClient(config); err == nil {
				t.Fatal("unsafe region-agent client configuration was accepted")
			}
		})
	}
}


func TestRegionAgentRejectsWrongRegionBeforeLocalExecution(t *testing.T) {
	pki := makeTestPKI(t)
	executor := &testExecutor{response: localResponse{Version: ProtocolVersion, OK: true, OperationID: "op-003"}}
	server := startMTLSTestServer(t, pki, testSPIFFE, executor)
	certificate, err := tls.X509KeyPair(pki.clientCertPEM, pki.clientKeyPEM)
	if err != nil { t.Fatal(err) }
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pki.caPEM) { t.Fatal("failed to load test CA") }
	httpClient := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			ServerName: "region.test",
			RootCAs: roots,
			Certificates: []tls.Certificate{certificate},
		},
	}}
	body, err := json.Marshal(Request{
		Version: ProtocolVersion,
		RegionID: "de-2",
		OperationID: "op-003",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: ActionPrepare,
	})
	if err != nil { t.Fatal(err) }
	request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/provisioning/prepare", bytes.NewReader(body))
	if err != nil { t.Fatal(err) }
	request.Header.Set("Content-Type", "application/json")
	response, err := httpClient.Do(request)
	if err != nil { t.Fatal(err) }
	defer response.Body.Close()
	var decoded Response
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil { t.Fatal(err) }
	if response.StatusCode != http.StatusForbidden || decoded.Code != "wrong_region" {
		t.Fatalf("wrong-region request response status=%d body=%+v", response.StatusCode, decoded)
	}
	if executor.request.OperationID != "" {
		t.Fatal("wrong-region request reached the local daemon executor")
	}
}


func TestRegionAgentClientRejectsServerCertificateForDifferentRegion(t *testing.T) {
	pki := makeTestPKI(t)
	executor := &testExecutor{response: localResponse{Version: ProtocolVersion, OK: true, OperationID: "op-004"}}
	server := startMTLSTestServerWithCertificate(t, pki, testSPIFFE, executor, pki.wrongServerCertPEM, pki.wrongServerKeyPEM)
	client := testRegionAgentClient(t, server, pki, pki.clientCertPEM, pki.clientKeyPEM)
	_, err := client.Execute(context.Background(), Request{
		Version: ProtocolVersion,
		RegionID: "de-1",
		OperationID: "op-004",
		AccountID: "account-001",
		DeviceID: "device-001",
		Action: ActionStatus,
	})
	if err == nil || !strings.Contains(err.Error(), "SPIFFE identity") {
		t.Fatalf("server certificate for another region was accepted: %v", err)
	}
	if executor.request.OperationID != "" {
		t.Fatal("wrong-region server certificate reached the local executor")
	}
}
