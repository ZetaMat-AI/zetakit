package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

func clientConfig(root *os.Root, caller, target string) (update, error) {
	path := "configs/" + caller + ".yaml"
	data, err := root.ReadFile(path)
	if err != nil {
		return update{}, err
	}
	dest, err := root.ReadFile("configs/" + target + ".yaml")
	if err != nil {
		return update{}, err
	}
	var standalone struct {
		Server   struct{ Address string }
		Registry struct{ Register struct{ Name string } }
	}
	if err := yaml.Unmarshal(dest, &standalone); err != nil {
		return update{}, err
	}
	const marker = "  # zetakit:clients"
	if strings.Count(string(data), marker) != 1 {
		return update{}, errors.New("expected one zetakit:clients marker in " + path)
	}
	var cfg struct{ Clients map[string]any }
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return update{}, err
	}
	if _, ok := cfg.Clients[target]; ok {
		return update{}, fmt.Errorf("already configured: %s", target)
	}
	service := standalone.Registry.Register.Name
	if service == "" {
		service = target
	}
	settings, err := remoteSettings(data, service, standalone.Server.Address)
	if err != nil {
		return update{}, fmt.Errorf("configure client %s: %w", target, err)
	}
	entry := fmt.Sprintf("  %s:\n%s", target, settings)
	after := bytes.Replace(data, []byte(marker), []byte(entry+marker), 1)
	if err := yaml.Unmarshal(after, &cfg); err != nil {
		return update{}, err
	}
	if _, ok := cfg.Clients[target]; !ok {
		return update{}, errors.New("misplaced clients marker")
	}
	return update{path, data, after}, nil
}

// Profiles already using Nacos can discover new services without a fixed address.
func remoteSettings(data []byte, service, address string) (string, error) {
	var cfg struct {
		Registry struct {
			Enabled  bool
			Provider string
		}
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return "", err
	}
	const timeouts = "    timeout: 3s\n    stream_timeout: 0s\n"
	if cfg.Registry.Enabled && cfg.Registry.Provider == "nacos" {
		return fmt.Sprintf("    service: %q\n    balancer: round_robin\n", service) + timeouts, nil
	}
	addr, err := netip.ParseAddrPort(address)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		return "", fmt.Errorf("invalid local address for %q, configure discovery first", service)
	}
	return fmt.Sprintf("    # Replace endpoint with service: %q for discovery.\n    endpoint: http://%s\n", service, addr) + timeouts, nil
}
