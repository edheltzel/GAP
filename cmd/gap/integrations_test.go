package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeRecall(t *testing.T, marker string) {
	t.Helper()
	bin := t.TempDir()
	write(t, filepath.Join(bin, "recall"), "#!/bin/sh\ntouch "+marker+"\nprintf '%s\\n' '{\"candidates\":[{}]}'\n")
	if err := os.Chmod(filepath.Join(bin, "recall"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Recall is an integration a user turns on. With recall on PATH but no [integrations] recall = true, status never runs it.
func TestStatusRunsRecallOnlyWhenOptedIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	isolateHarnesses(t)
	repo, _ := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	marker := filepath.Join(t.TempDir(), "ran")
	fakeRecall(t, marker)
	out, _ := captureStd(t, func() { run([]string{"status"}) })
	if strings.Contains(out, "recall:") || fileExists(marker) {
		t.Fatalf("status ran recall without the opt-in:\n%s", out)
	}
	optInRecall(t, home)
	out, _ = captureStd(t, func() { run([]string{"status"}) })
	if !strings.Contains(out, "recall: 1 promotion candidates") || !fileExists(marker) {
		t.Fatalf("status skipped recall after the opt-in:\n%s", out)
	}
}

// Empryo pin advice names only the skills the user lists in [integrations] empryo_pins; none listed, no advice.
func TestEmpryoPinAdviceFollowsUserPins(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".empryo", "config.json"), `{"skills":{"autoLoad":["a","b","c"]}}`)
	if got := empryoPinAdvice(home); got != "" {
		t.Fatalf("advice with no pins configured: %q", got)
	}
	write(t, userConfigFile(home), "[integrations]\nempryo_pins = [\"x\", \"y\"]\n")
	got := empryoPinAdvice(home)
	if !strings.Contains(got, `value:'["x","y"]', scope:"global"`) {
		t.Fatalf("advice must carry the configured pins: %q", got)
	}
}

// gap init --adopt reports generic project markers by default and the user's own list when set.
func TestInitAdoptProbesFollowConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	for _, name := range []string{"go.mod", "todo.txt", ".codegraph"} {
		write(t, filepath.Join(root, name), "x\n")
	}
	got := adoptProbes(home)
	if !contains(got, "go.mod") || contains(got, "todo.txt") || contains(got, ".codegraph") {
		t.Fatalf("default probes must be generic markers only: %v", got)
	}
	write(t, userConfigFile(home), "[init]\nadopt_probes = [\"todo.txt\", \".codegraph\"]\n")
	if got := adoptProbes(home); len(got) != 2 || got[0] != "todo.txt" {
		t.Fatalf("configured probes not used: %v", got)
	}
}

func TestIntegrationsRefuseBadValues(t *testing.T) {
	for _, text := range []string{
		"[integrations]\nrecall = \"yes\"\n",
		"[integrations]\nempryo_pins = \"do-todo\"\n",
		"[integrations]\nother = true\n",
		"[init]\nadopt_probes = true\n",
		"[init]\nother = [\"x\"]\n",
	} {
		home := t.TempDir()
		write(t, userConfigFile(home), text)
		if _, err := readIntegrations(home); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

// optInRecall turns on [integrations] recall in home's user config and restores the file when the test ends.
func optInRecall(t *testing.T, home string) {
	t.Helper()
	cfg := userConfigFile(home)
	b, err := os.ReadFile(cfg)
	existed := err == nil
	t.Cleanup(func() {
		if existed {
			os.WriteFile(cfg, b, 0o644)
		} else {
			os.Remove(cfg)
		}
	})
	write(t, cfg, string(b)+"\n[integrations]\nrecall = true\n")
}

// A bad integrations setting is named on stderr, not read as an opt-out.
func TestStatusNamesBadIntegrationSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	isolateHarnesses(t)
	repo, _ := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	fakeRecall(t, filepath.Join(t.TempDir(), "ran"))
	cfg := userConfigFile(home)
	text := ""
	if b, err := os.ReadFile(cfg); err == nil {
		text = string(b)
	}
	write(t, cfg, text+"\n[integrations]\nrecall = true\n\n[init]\nadopt_probes = false\n")
	_, stderr := captureStd(t, func() { run([]string{"status"}) })
	if !strings.Contains(stderr, "init.adopt_probes must be a string array") {
		t.Fatalf("status hid the bad setting; stderr %q", stderr)
	}
}
