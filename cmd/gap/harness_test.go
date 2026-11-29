package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func TestJcodeHomeEmptyRefused(t *testing.T) {
	jcode := harnessNamed("jcode")
	unsetEnv(t, "JCODE_HOME")
	if got, err := harnessHome(jcode, "/h"); err != nil || got != filepath.Join("/h", ".jcode") {
		t.Fatalf("unset: %q %v", got, err)
	}
	t.Setenv("JCODE_HOME", "")
	if _, err := harnessHome(jcode, "/h"); err == nil || !strings.Contains(err.Error(), "unset it") {
		t.Fatalf("set but empty: %v", err)
	}
	if dests, err := policyDests("/h", policyPath); err == nil || dests != nil {
		t.Fatalf("policyDests with empty JCODE_HOME: %v %v", dests, err)
	}
	t.Setenv("CODEX_HOME", "")
	if got, err := resolveCodexHome(os.Getenv("CODEX_HOME"), "/h"); err != nil || got != filepath.Join("/h", ".codex") {
		t.Fatalf("empty CODEX_HOME must stay unset: %q %v", got, err)
	}
}

func noHarnessLines() string {
	var b strings.Builder
	for _, h := range harnesses {
		fmt.Fprintf(&b, "harness=%s installed=false policy=missing\n", h.name)
	}
	return b.String()
}

func isolateHarnesses(t *testing.T) {
	t.Helper()
	unsetEnv(t, "CODEX_HOME")
	unsetEnv(t, "JCODE_HOME")
	installHarnesses(t)
}

func installHarnesses(t *testing.T, names ...string) {
	t.Helper()
	old := harnessInstalled
	harnessInstalled = func(name string) bool { return slices.Contains(names, name) }
	t.Cleanup(func() { harnessInstalled = old })
}

func TestHarnessReport(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	isolateHarnesses(t)
	installHarnesses(t, "claude", "codex")
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy [x](docs/agents/x.md)")
	payload := adaptDocs("policy [x](docs/agents/x.md)", filepath.Join(repo, "global", "docs", "agents"), false)
	block := func(inner string) string { return "head\n" + gapBegin + "\n" + inner + gapEnd + "\n" }
	write(t, filepath.Join(home, ".claude", "rules", "global-agent-policy.md"), block(payload))
	write(t, filepath.Join(home, ".pi", "agent", "APPEND_SYSTEM.md"), block("old policy\n"))
	write(t, filepath.Join(home, ".omp", "agent", "APPEND_SYSTEM.md"), "no block\n")
	write(t, filepath.Join(home, ".codex", "gap", "global-agent-policy.md"), block(payload))
	write(t, filepath.Join(home, ".cursor", "rules", "global-agent-policy.mdc"), cursorFront+block(payload))
	if err := os.MkdirAll(filepath.Join(home, ".empryo"), 0o755); err != nil {
		t.Fatal(err)
	}
	report := func() []string {
		var got []string
		for _, s := range harnessReport(home, repo) {
			got = append(got, strings.TrimSpace(fmt.Sprintf("%s %t %s %s", s.name, s.installed, s.policy, s.detail)))
		}
		return got
	}
	want := []string{"claude true current", "pi false stale", "omp false missing", "codex true current", "cursor false current", "empryo false missing", "jcode false missing"}
	if got := report(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("harness report:\ngot  %q\nwant %q", got, want)
	}
	if state, _ := policyState("", payload); state != policyNA {
		t.Fatal("a harness without a policy path must report n/a")
	}
	moved := t.TempDir()
	t.Setenv("JCODE_HOME", moved)
	write(t, filepath.Join(moved, "prompt-overlay.md"), block(payload))
	if states := harnessReport(home, repo); states[6] != (harnessState{name: "jcode", policy: policyCurrent}) {
		t.Fatalf("JCODE_HOME: %+v", states)
	}
	if states := harnessReport(home, t.TempDir()); states != nil {
		t.Fatalf("missing policy source: %+v", states)
	}
}
