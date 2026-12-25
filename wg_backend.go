package main

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type wgDevice interface {
	IpcSet(string) error
	Close()
}

type kernelWGDevice struct {
	iface string
	index int
	mu    sync.Mutex
}

func (d *kernelWGDevice) Close() {
	if d == nil || d.iface == "" {
		return
	}
	if current, err := net.InterfaceByName(d.iface); err == nil && current.Index == d.index {
		_, _ = runCmd("ip", "link", "del", d.iface)
	}
}

func (d *kernelWGDevice) IpcSet(configuration string) error {
	if d == nil || d.iface == "" {
		return errors.New("kernel WireGuard is not initialized")
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	values := make(map[string]string)
	for _, line := range strings.Split(configuration, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			values[key] = value
		}
	}
	publicHex := strings.TrimSpace(values["public_key"])
	if publicHex == "" {
		return errors.New("kernel WireGuard peer update has no public key")
	}
	publicKey, err := wireGuardHexToBase64(publicHex)
	if err != nil {
		return fmt.Errorf("kernel WireGuard public key: %w", err)
	}
	args := []string{"set", d.iface, "peer", publicKey}
	if values["remove"] == "true" {
		args = append(args, "remove")
	} else if allowedIP := strings.TrimSpace(values["allowed_ip"]); allowedIP != "" {
		args = append(args, "allowed-ips", allowedIP)
	} else {
		return errors.New("kernel WireGuard peer update has no operation")
	}
	if output, err := runCmd("wg", args...); err != nil {
		return fmt.Errorf("wg peer update: %s", output)
	}
	return nil
}


func (d *kernelWGDevice) IpcGet() (string, error) {
	if d == nil || d.iface == "" {
		return "", errors.New("kernel WireGuard is not initialized")
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	output, err := runCmd("wg", "show", d.iface, "dump")
	if err != nil {
		return "", fmt.Errorf("inspect kernel WireGuard peers: %s", output)
	}
	return wireGuardDumpToIPC(output)
}

// wgDeviceInspector is optional so a backend without a verified read-back
// implementation cannot accidentally be treated as a successful commit.
type wgDeviceInspector interface {
	IpcGet() (string, error)
}

// wireGuardDumpToIPC converts the public, non-secret columns from
// "wg show <iface> dump" into the peer subset of WireGuard's IPC format.
// Private and preshared keys are deliberately never copied into the result.
func wireGuardDumpToIPC(dump string) (string, error) {
	lines := strings.Split(strings.TrimSpace(dump), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return "", errors.New("WireGuard dump is empty")
	}
	interfaceFields := strings.Split(lines[0], "\t")
	if len(interfaceFields) < 4 {
		return "", errors.New("WireGuard dump has an invalid interface row")
	}

	var result strings.Builder
	for lineIndex, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 8 {
			return "", fmt.Errorf("WireGuard dump peer row %d has %d fields", lineIndex+1, len(fields))
		}
		publicHex, err := wireGuardBase64ToHex(fields[0])
		if err != nil {
			return "", fmt.Errorf("WireGuard dump peer row %d public key: %w", lineIndex+1, err)
		}
		result.WriteString("public_key=")
		result.WriteString(publicHex)
		result.WriteByte('\n')
		allowedIPs := strings.TrimSpace(fields[3])
		if allowedIPs != "" && allowedIPs != "(none)" {
			for _, allowedIP := range strings.Split(allowedIPs, ",") {
				allowedIP = strings.TrimSpace(allowedIP)
				if allowedIP == "" {
					return "", fmt.Errorf("WireGuard dump peer row %d has an empty allowed IP", lineIndex+1)
				}
				result.WriteString("allowed_ip=")
				result.WriteString(allowedIP)
				result.WriteByte('\n')
			}
		}
		result.WriteByte('\n')
	}
	return result.String(), nil
}

func wireGuardBase64ToHex(value string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return "", err
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("key length %d != 32", len(raw))
	}
	return hex.EncodeToString(raw), nil
}

func verifyWireGuardPeerIPC(ipcState, publicKey, allowedIP string) error {
	publicHex, err := wireGuardBase64ToHex(publicKey)
	if err != nil {
		return fmt.Errorf("expected WireGuard public key: %w", err)
	}
	peers := make(map[string][]string)
	currentPeer := ""
	for _, line := range strings.Split(ipcState, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "public_key":
			if value == "" {
				return errors.New("WireGuard IPC contains an empty public key")
			}
			if _, duplicate := peers[value]; duplicate {
				return errors.New("WireGuard IPC contains a duplicate peer")
			}
			currentPeer = value
			peers[currentPeer] = nil
		case "allowed_ip":
			if currentPeer == "" || value == "" {
				return errors.New("WireGuard IPC contains an unbound allowed IP")
			}
			peers[currentPeer] = append(peers[currentPeer], value)
		}
	}
	allowed, found := peers[publicHex]
	if !found {
		return errors.New("WireGuard peer is absent after update")
	}
	if len(allowed) != 1 || allowed[0] != allowedIP {
		return fmt.Errorf("WireGuard peer allowed IP mismatch: got %v, want [%s]", allowed, allowedIP)
	}
	return nil
}

// inspectWireGuardPeer fails closed when the active backend cannot read back
// its peer state. A successful IpcSet alone is not proof of activation.
func inspectWireGuardPeer(wgDev wgDevice, dev *ClientDevice) error {
	if wgDev == nil {
		return errors.New("WireGuard backend is not initialized")
	}
	if dev == nil || dev.PubKey == "" || net.ParseIP(dev.IP) == nil || net.ParseIP(dev.IP).To4() == nil {
		return errors.New("WireGuard peer identity is invalid")
	}
	inspector, ok := wgDev.(wgDeviceInspector)
	if !ok {
		return errors.New("WireGuard backend does not support peer inspection")
	}
	state, err := inspector.IpcGet()
	if err != nil {
		return fmt.Errorf("read WireGuard peer state: %w", err)
	}
	return verifyWireGuardPeerIPC(state, dev.PubKey, dev.IP+"/32")
}

func wireGuardHexToBase64(value string) (string, error) {
	raw, err := hex.DecodeString(value)
	if err != nil {
		return "", err
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("key length %d != 32", len(raw))
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

func startKernelWG(keys *wgKeys, wgPort int, configDir string) (wgDevice, error) {
	if !commandExists("wg") || !commandExists("ip") {
		return nil, errors.New("commands ip/wg are not installed")
	}
	if err := ensureServerInterfaceAvailable(); err != nil {
		return nil, err
	}
	if output, err := runCmd("ip", "link", "add", wgIfaceName, "type", "wireguard"); err != nil {
		return nil, fmt.Errorf("kernel WireGuard unavailable: %s", output)
	}
	dev := &kernelWGDevice{iface: wgIfaceName}
	created, err := net.InterfaceByName(wgIfaceName)
	if err != nil {
		return nil, err
	}
	dev.index = created.Index
	ok := false
	defer func() {
		if !ok {
			dev.Close()
		}
	}()

	runtimeDir := filepath.Join(configDir, ".runtime")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return nil, fmt.Errorf("create WireGuard runtime directory: %w", err)
	}
	keyFile, err := os.CreateTemp(runtimeDir, "wg-private-*")
	if err != nil {
		return nil, fmt.Errorf("create WireGuard key file: %w", err)
	}
	keyPath := keyFile.Name()
	defer os.Remove(keyPath)
	if err := keyFile.Chmod(0600); err != nil {
		keyFile.Close()
		return nil, err
	}
	if _, err := keyFile.WriteString(keys.serverPrivate + "\n"); err != nil {
		keyFile.Close()
		return nil, err
	}
	if err := keyFile.Close(); err != nil {
		return nil, err
	}
	if output, err := runCmd(
		"wg", "set", wgIfaceName,
		"private-key", keyPath,
		"listen-port", strconv.Itoa(wgPort),
	); err != nil {
		return nil, fmt.Errorf("configure kernel WireGuard: %s", output)
	}
	if err := configureInterface(wgIfaceName); err != nil {
		return nil, err
	}
	if err := setupFullConeNAT(wgIfaceName); err != nil {
		return nil, err
	}
	ok = true
	logWGBackend("kernel")
	return dev, nil
}

func startWGBackend(mode string, keys *wgKeys, wgPort int, configDir string) (wgDevice, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "kernel":
		return startKernelWG(keys, wgPort, configDir)
	case "userspace":
		dev, err := startUserspaceWG(keys, wgPort)
		if err == nil {
			logWGBackend("userspace")
		}
		return dev, err
	case "auto":
		if dev, err := startKernelWG(keys, wgPort, configDir); err == nil {
			return dev, nil
		} else {
			fmt.Printf("[WG] Kernel backend недоступен, использую userspace: %v\n", err)
		}
		dev, err := startUserspaceWG(keys, wgPort)
		if err == nil {
			logWGBackend("userspace")
		}
		return dev, err
	default:
		return nil, fmt.Errorf("unknown WireGuard backend %q", mode)
	}
}

var activeWGBackend atomicString

type atomicString struct {
	mu    sync.RWMutex
	value string
}

func (s *atomicString) Store(value string) {
	s.mu.Lock()
	s.value = value
	s.mu.Unlock()
}

func (s *atomicString) Load() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.value
}

func logWGBackend(name string) {
	activeWGBackend.Store(name)
	fmt.Printf("[WG] Backend: %s\n", name)
}
