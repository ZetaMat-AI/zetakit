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
	var standalone struct{ Server struct{ Address string } }
	if err := yaml.Unmarshal(dest, &standalone); err != nil {
		return update{}, err
	}
	addr, err := netip.ParseAddrPort(standalone.Server.Address)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
		return update{}, fmt.Errorf("invalid address in configs/%s.yaml", target)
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
	entry := fmt.Sprintf("  %s:\n    endpoint: http://%s\n    timeout: 3s\n    stream_timeout: 0s\n", target, standalone.Server.Address)
	after := bytes.Replace(data, []byte(marker), []byte(entry+marker), 1)
	if err := yaml.Unmarshal(after, &cfg); err != nil {
		return update{}, err
	}
	if _, ok := cfg.Clients[target]; !ok {
		return update{}, errors.New("misplaced clients marker")
	}
	return update{path, data, after}, nil
}
