package main

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"
)

func startEndpointProbeDNSServer(t *testing.T, mutate func([]byte) []byte) netip.AddrPort {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buffer := make([]byte, 512)
		n, client, readErr := conn.ReadFromUDP(buffer)
		if readErr != nil {
			return
		}
		response := append([]byte(nil), buffer[:n]...)
		binary.BigEndian.PutUint16(response[2:4], 0x8180)
		binary.BigEndian.PutUint16(response[6:8], 1)
		response = append(response, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 93, 184, 216, 34)
		if mutate != nil {
			response = mutate(response)
		}
		_, _ = conn.WriteToUDP(response, client)
	}()
	addr := conn.LocalAddr().(*net.UDPAddr)
	return netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(addr.Port))
}

func TestProbeEndpointDNSAtAcceptsValidAnswer(t *testing.T) {
	server := startEndpointProbeDNSServer(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := probeEndpointDNSAt(ctx, netip.MustParseAddr("127.0.0.1"), server); err != nil {
		t.Fatalf("probeEndpointDNSAt: %v", err)
	}
}

func TestProbeEndpointDNSAtRejectsMismatchedResponseID(t *testing.T) {
	server := startEndpointProbeDNSServer(t, func(response []byte) []byte {
		response[0] ^= 0xff
		return response
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := probeEndpointDNSAt(ctx, netip.MustParseAddr("127.0.0.1"), server); err == nil {
		t.Fatal("accepted a DNS response for another query")
	}
}

func TestProbeEndpointDNSAtRejectsNXDomain(t *testing.T) {
	server := startEndpointProbeDNSServer(t, func(response []byte) []byte {
		binary.BigEndian.PutUint16(response[2:4], 0x8183)
		binary.BigEndian.PutUint16(response[6:8], 0)
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := probeEndpointDNSAt(ctx, netip.MustParseAddr("127.0.0.1"), server); err == nil {
		t.Fatal("accepted an NXDOMAIN response as endpoint health")
	}
}

func TestProbeAnyEndpointDNSAtUsesAnyResponsiveConfiguredResolver(t *testing.T) {
	bad := startEndpointProbeDNSServer(t, func(response []byte) []byte {
		response[0] ^= 0xff
		return response
	})
	good := startEndpointProbeDNSServer(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if !probeAnyEndpointDNSAt(ctx, netip.MustParseAddr("127.0.0.1"), []netip.AddrPort{bad, good}) {
		t.Fatal("a responsive configured resolver was ignored")
	}
}

func TestProbeConfiguredEndpointDNSFailsClosedWithoutResolvers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if probeConfiguredEndpointDNS(ctx, netip.MustParseAddr("127.0.0.1"), nil) {
		t.Fatal("empty DNS resolver list reported a healthy endpoint")
	}
}
