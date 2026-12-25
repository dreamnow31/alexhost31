package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"
)

const endpointDNSProbeTimeout = 2 * time.Second

func endpointDNSQuery() ([]byte, error) {
	var idBytes [2]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return nil, err
	}
	query := make([]byte, 12, 29)
	copy(query[:2], idBytes[:])
	query[2] = 0x01
	query[5] = 0x01
	query = append(query, 7)
	query = append(query, "example"...)
	query = append(query, 3)
	query = append(query, "com"...)
	query = append(query, 0, 0, 1, 0, 1)
	return query, nil
}

func validEndpointDNSResponse(query, response []byte) bool {
	if len(query) < 12 || len(response) < len(query)+16 ||
		binary.BigEndian.Uint16(response[:2]) != binary.BigEndian.Uint16(query[:2]) ||
		binary.BigEndian.Uint16(response[4:6]) != 1 ||
		!bytes.Equal(query[12:], response[12:len(query)]) {
		return false
	}
	flags := binary.BigEndian.Uint16(response[2:4])
	return flags&0x8000 != 0 && flags&0x7800 == 0 &&
		flags&0x0200 == 0 && flags&0x000f == 0 &&
		binary.BigEndian.Uint16(response[6:8]) > 0
}

func probeEndpointDNSAt(ctx context.Context, local netip.Addr, server netip.AddrPort) error {
	if !local.IsValid() || !local.Is4() || !server.IsValid() || !server.Addr().Is4() ||
		server.Port() == 0 || server.Addr().IsUnspecified() || server.Addr().IsMulticast() {
		return errors.New("invalid VPN DNS probe address")
	}
	query, err := endpointDNSQuery()
	if err != nil {
		return err
	}
	dialer := net.Dialer{
		Timeout: endpointDNSProbeTimeout,
		LocalAddr: &net.UDPAddr{IP: net.IP(local.AsSlice())},
	}
	conn, err := dialer.DialContext(ctx, "udp", server.String())
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(endpointDNSProbeTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err = conn.Write(query); err != nil {
		return err
	}
	response := make([]byte, 512)
	n, err := conn.Read(response)
	if err != nil {
		return err
	}
	if !validEndpointDNSResponse(query, response[:n]) {
		return errors.New("invalid VPN DNS probe response")
	}
	return nil
}

func probeAnyEndpointDNSAt(ctx context.Context, local netip.Addr, servers []netip.AddrPort) bool {
	probeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan bool, len(servers))
	count := 0
	for _, server := range servers {
		if !server.IsValid() || !server.Addr().Is4() || server.Port() == 0 || server.Addr().IsUnspecified() || server.Addr().IsMulticast() {
			continue
		}
		count++
		go func(server netip.AddrPort) {
			serverCtx, serverCancel := context.WithTimeout(probeCtx, endpointDNSProbeTimeout)
			defer serverCancel()
			results <- probeEndpointDNSAt(serverCtx, local, server) == nil
		}(server)
	}
	for i := 0; i < count; i++ {
		select {
		case healthy := <-results:
			if healthy {
				return true
			}
		case <-ctx.Done():
			return false
		}
	}
	return false
}

func probeConfiguredEndpointDNS(ctx context.Context, local netip.Addr, servers []netip.Addr) bool {
	resolvers := make([]netip.AddrPort, 0, len(servers))
	for _, server := range servers {
		if server.IsValid() && server.Is4() && server.IsGlobalUnicast() {
			resolvers = append(resolvers, netip.AddrPortFrom(server, 53))
		}
	}
	return probeAnyEndpointDNSAt(ctx, local, resolvers)
}

func waitForConfiguredEndpointDNS(ctx context.Context, local netip.Addr, servers []netip.Addr, timeout time.Duration) bool {
	if timeout <= 0 {
		return false
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	retry := time.NewTicker(2 * time.Second)
	defer retry.Stop()
	for {
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		healthy := probeConfiguredEndpointDNS(probeCtx, local, servers)
		cancel()
		if healthy {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-retry.C:
		}
	}
}
