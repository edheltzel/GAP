package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// userIntegrations holds the optional tool integrations a user turns on in ~/.config/gap/gap.toml:
// [integrations] recall and empryo_pins, and [init] adopt_probes. All are off or generic by default.
type userIntegrations struct {
	Recall      bool
	EmpryoPins  []string
	AdoptProbes []string
}

// defaultAdoptProbes are the project markers gap init --adopt reports when [init] adopt_probes is unset.
var defaultAdoptProbes = []string{"AGENTS.md", "CLAUDE.md", "package.json", "go.mod", "Cargo.toml", "Package.swift"}

func readIntegrations(home string) (userIntegrations, error) {
	out := userIntegrations{AdoptProbes: defaultAdoptProbes}
	path := userConfigFile(home)
	b, err := readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	doc, err := parseTOML(string(b))
	if err != nil {
		return out, fmt.Errorf("%s: %w", path, err)
	}
	table := func(name string, keys ...string) (map[string]any, error) {
		raw, ok := doc[name]
		if !ok {
			return nil, nil
		}
		t, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: %s must be a table", path, name)
		}
		for key := range t {
			if !strings.HasPrefix(key, "\x00") && !contains(keys, key) {
				return nil, fmt.Errorf("%s: %s: unknown key %q", path, name, key)
			}
		}
		return t, nil
	}
	in, err := table("integrations", "recall", "empryo_pins")
	if err != nil {
		return out, err
	}
	if raw, ok := in["recall"]; ok {
		if out.Recall, ok = raw.(bool); !ok {
			return out, fmt.Errorf("%s: integrations.recall must be true or false", path)
		}
	}
	if raw, ok := in["empryo_pins"]; ok {
		if out.EmpryoPins, ok = raw.([]string); !ok {
			return out, fmt.Errorf("%s: integrations.empryo_pins must be a string array", path)
		}
	}
	ini, err := table("init", "adopt_probes")
	if err != nil {
		return out, err
	}
	if raw, ok := ini["adopt_probes"]; ok {
		if out.AdoptProbes, ok = raw.([]string); !ok {
			return out, fmt.Errorf("%s: init.adopt_probes must be a string array", path)
		}
	}
	return out, nil
}

// integrationsOrWarn reads the user's integrations for a command that should keep going on a bad setting:
// it names the error on stderr and returns every integration off, with the generic adopt probes.
func integrationsOrWarn(home string) userIntegrations {
	in, err := readIntegrations(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: "+err.Error()+"; integrations are off until it is fixed")
		return userIntegrations{AdoptProbes: defaultAdoptProbes}
	}
	return in
}

// adoptProbes is the list gap init --adopt reports.
func adoptProbes(home string) []string { return integrationsOrWarn(home).AdoptProbes }

// recallEnabled reports whether the user turned on the Recall integration.
func recallEnabled(home string) bool { return integrationsOrWarn(home).Recall }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
