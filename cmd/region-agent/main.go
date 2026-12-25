package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wg-turn-client/regionagent"
)

func main() {
	listen := flag.String("listen", "", "private IP:port for the mTLS listener (required)")
	regionID := flag.String("region-id", "", "immutable region identifier (required)")
	socketPath := flag.String("socket", "/run/wdtt/provisioning.sock", "local daemon provisioning Unix socket")
	serverCertPath := flag.String("tls-cert", "", "region-agent TLS certificate PEM (required)")
	serverKeyPath := flag.String("tls-key", "", "region-agent TLS private key PEM (required)")
	clientCAPath := flag.String("client-ca", "", "CA bundle used to verify central API client certificates (required)")
	clientSPIFFE := flag.String("client-spiffe-id", "spiffe://alexhost31/control-plane", "exact central API SPIFFE URI")
	flag.Parse()

	if err := run(*listen, *regionID, *socketPath, *serverCertPath, *serverKeyPath, *clientCAPath, *clientSPIFFE); err != nil {
		log.Fatal(err)
	}
}

func run(listen, regionID, socketPath, serverCertPath, serverKeyPath, clientCAPath, clientSPIFFE string) error {
	if err := validatePrivateListenAddress(listen); err != nil {
		return err
	}
	if strings.TrimSpace(regionID) == "" || strings.TrimSpace(serverCertPath) == "" ||
		strings.TrimSpace(serverKeyPath) == "" || strings.TrimSpace(clientCAPath) == "" {
		return errors.New("region ID, TLS certificate/key and client CA are required")
	}
	executor, err := regionagent.NewUnixSocketExecutor(socketPath, 5*time.Second)
	if err != nil {
		return err
	}
	handler, err := regionagent.NewHandler(regionagent.HandlerConfig{
		RegionID: regionID,
		ExpectedClientSPIFFE: clientSPIFFE,
		Executor: executor,
	})
	if err != nil {
		return err
	}
	if err := validatePrivateKeyFile(serverKeyPath); err != nil {
		return err
	}
	serverCertificate, err := tls.LoadX509KeyPair(serverCertPath, serverKeyPath)
	if err != nil {
		return fmt.Errorf("load region-agent server certificate: %w", err)
	}
	expectedServerSPIFFE := "spiffe://alexhost31/region/" + regionID
	if !certificateHasSPIFFE(serverCertificate, expectedServerSPIFFE) {
		return errors.New("region-agent server certificate must contain the configured region SPIFFE URI SAN")
	}
	caPEM, err := os.ReadFile(clientCAPath)
	if err != nil {
		return fmt.Errorf("read central client CA bundle: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caPEM) {
		return errors.New("central client CA bundle contains no valid certificates")
	}
	server := &http.Server{
		Addr: listen,
		Handler: handler,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			Certificates: []tls.Certificate{serverCertificate},
			ClientAuth: tls.RequireAndVerifyClientCert,
			ClientCAs: clientCAs,
		},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("[REGION-AGENT] listening on configured private endpoint for region %s", regionID)
	if err := server.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("region-agent HTTPS listener: %w", err)
	}
	return nil
}

func validatePrivateListenAddress(value string) error {
	host, port, err := net.SplitHostPort(value)
	if err != nil || host == "" || port == "" {
		return errors.New("region-agent listen address must be an explicit private IP:port")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return errors.New("region-agent listen port must be 1..65535")
	}
	ip := net.ParseIP(host)
	if ip == nil || (!ip.IsPrivate() && !ip.IsLoopback()) || ip.IsUnspecified() || ip.IsMulticast() {
		return errors.New("region-agent may bind only to a private or loopback IP address")
	}
	return nil
}


func validatePrivateKeyFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect region-agent private key: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("region-agent private key must be a regular file with mode 0600 or stricter")
	}
	return nil
}


func certificateHasSPIFFE(certificate tls.Certificate, expected string) bool {
	if len(certificate.Certificate) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil {
		return false
	}
	for _, identity := range leaf.URIs {
		if identity != nil && identity.String() == expected {
			return true
		}
	}
	return false
}
