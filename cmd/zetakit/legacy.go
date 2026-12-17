package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"
)

// A missing lock is recoverable only when the old file still contains its
// original baseline. Never establish trust from the working tree.
func (m *manifest) loadCombined(data []byte) error {
	var header struct {
		Template string `yaml:"template_version"`
	}
	if err := yaml.Unmarshal(data, &header); err != nil {
		return err
	}
	if header.Template == "" {
		return errors.New("missing zetakit.lock: restore it from version control")
	}
	var old struct {
		Version int
		Local   bool
		Modules map[string]int
		Clients yaml.Node
		Lock    generationLock `yaml:",inline"`
	}
	if err := decodeFile(manifestPath, data, &old); err != nil {
		return err
	}
	if old.Modules == nil || old.Clients.Kind != yaml.MappingNode {
		return errors.New("invalid legacy zetakit.yaml")
	}
	clients := map[string][]string{}
	if old.Version == 1 {
		var methods map[string]map[string][]struct {
			RPC    string
			Manual bool
		}
		if err := old.Clients.Decode(&methods); err != nil {
			return err
		}
		for caller, targets := range methods {
			clients[caller] = slices.Sorted(maps.Keys(targets))
		}
	} else if err := old.Clients.Decode(&clients); err != nil {
		return err
	}
	for caller := range clients {
		if _, ok := old.Modules[caller]; !ok {
			return fmt.Errorf("unknown caller %q", caller)
		}
	}
	m.projectConfig = projectConfig{Schema: old.Version, Modules: make(map[string]moduleConfig, len(old.Modules))}
	m.generationLock = old.Lock
	for name, port := range old.Modules {
		m.Modules[name] = moduleConfig{Port: port, Clients: clients[name]}
	}
	return nil
}
