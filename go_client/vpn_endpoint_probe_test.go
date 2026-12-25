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
		return response
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := probeEndpointDNSAt(ctx, netip.MustParseAddr("127.0.0.1"), server); err == nil {
		t.Fatal("accepted an NXDOMAIN response as endpoint health")
	}
}

func TestProbeEndpointDNSAtRejectsMalformedAnswers(t *testing.T) {
	tests := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{
			name: "not a response",
			mutate: func(response []byte) []byte {
				binary.BigEndian.PutUint16(response[2:4], 0x0180)
				return response
			},
		},
		{
			name: "truncated response flag",
			mutate: func(response []byte) []byte {
				binary.BigEndian.PutUint16(response[2:4], 0x8380)
				return response
			},
		},
		{
			name: "server failure",
			mutate: func(response []byte) []byte {
				binary.BigEndian.PutUint16(response[2:4], 0x8182)
				return response
			},
		},
		{
			name: "question mismatch",
			mutate: func(response []byte) []byte {
				response[13] ^= 0x01
				return response
			},
		},
		{
			name: "truncated packet",
			mutate: func(response []byte) []byte {
				return response[:len(response)-1]
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := startEndpointProbeDNSServer(t, test.mutate)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := probeEndpointDNSAt(ctx, netip.MustParseAddr("127.0.0.1"), server); err == nil {
				t.Fatal("accepted a malformed DNS response as endpoint health")
			}
		})
	}
}

func TestProbeEndpointDNSAtRejectsInvalidAddresses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	local := netip.MustParseAddr("127.0.0.1")
	tests := []struct {
		name   string
		local  netip.Addr
		server netip.AddrPort
	}{
		{name: "invalid local address", local: netip.Addr{}, server: netip.MustParseAddrPort("127.0.0.1:53")},
		{name: "IPv6 local address", local: netip.MustParseAddr("::1"), server: netip.MustParseAddrPort("127.0.0.1:53")},
		{name: "invalid server", local: local, server: netip.AddrPort{}},
		{name: "IPv6 server", local: local, server: netip.MustParseAddrPort("[::1]:53")},
		{name: "zero port", local: local, server: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0)},
		{name: "unspecified server", local: local, server: netip.MustParseAddrPort("0.0.0.0:53")},
		{name: "multicast server", local: local, server: netip.MustParseAddrPort("224.0.0.1:53")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := probeEndpointDNSAt(ctx, test.local, test.server); err == nil {
				t.Fatal("accepted an invalid DNS probe address")
			}
		})
	}
}

func TestProbeConfiguredEndpointDNSSkipsInvalidResolvers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	resolvers := []netip.Addr{
		netip.MustParseAddr("::1"),
		netip.MustParseAddr("0.0.0.0"),
		netip.MustParseAddr("224.0.0.1"),
		netip.MustParseAddr("127.0.0.1"),
	}
	var probed []netip.Addr
	probe := func(_ context.Context, _ netip.Addr, server netip.Addr) error {
		probed = append(probed, server)
		return nil
	}
	if !probeConfiguredEndpointDNSWith(ctx, netip.MustParseAddr("127.0.0.1"), resolvers, probe) {
		t.Fatal("valid resolver after invalid entries was not probed")
	}
	if len(probed) != 1 || probed[0] != netip.MustParseAddr("127.0.0.1") {
		t.Fatalf("probed resolvers = %v, want only 127.0.0.1", probed)
	}
}

func TestProbeConfiguredEndpointDNSFailsClosedWithoutResolvers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if probeConfiguredEndpointDNS(ctx, netip.MustParseAddr("127.0.0.1"), nil) {
		t.Fatal("empty DNS resolver list reported a healthy endpoint")
	}
}
