//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHarnessReportBadDestinations(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	isolateHarnesses(t)
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	t.Setenv("JCODE_HOME", "")
	t.Setenv("CODEX_HOME", "relative")
	if err := syscall.Mkfifo(filepath.Join(home, ".pi-fifo"), 0o644); err != nil {
		t.Skip("no fifo:", err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".pi", "agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(home, ".pi-fifo"), filepath.Join(home, ".pi", "agent", "APPEND_SYSTEM.md")); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(home, ".claude", "rules", "global-agent-policy.md")
	write(t, locked, gapBegin+"\npolicy\n"+gapEnd+"\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	done := make(chan []harnessState, 1)
	go func() { done <- harnessReport(home, repo) }()
	var states []harnessState
	select {
	case states = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("harnessReport blocked on a named pipe")
	}
	byName := map[string]harnessState{}
	for _, s := range states {
		byName[s.name] = s
	}
	if len(states) != len(harnesses) {
		t.Fatalf("every harness must be reported: %+v", states)
	}
	for name, want := range map[string]string{"pi": "not a regular file", "codex": "CODEX_HOME must be an absolute path", "jcode": "JCODE_HOME is set but empty"} {
		if s := byName[name]; s.policy != policyUnread || !strings.Contains(s.detail, want) {
			t.Errorf("%s: %+v, want unreadable with %q", name, s, want)
		}
	}
	if os.Geteuid() != 0 {
		if s := byName["claude"]; s.policy != policyUnread || !strings.Contains(s.detail, "permission denied") {
			t.Errorf("claude: %+v, want unreadable with permission denied", s)
		}
	}
	if s := byName["omp"]; s.policy != policyMissing || s.detail != "" {
		t.Errorf("omp: %+v", s)
	}
	var out bytes.Buffer
	r := &report{out: &out, tty: true, plain: true}
	r.harnessTable(nil)
	if out.Len() != 0 {
		t.Fatalf("no harness rows must print nothing: %q", out.String())
	}
}

func TestHarnessReportPipeSource(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	isolateHarnesses(t)
	if err := os.MkdirAll(filepath.Join(repo, "global"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(repo, "global", "AGENTS.md"), 0o644); err != nil {
		t.Skip("no fifo:", err)
	}
	done := make(chan []harnessState, 1)
	go func() { done <- harnessReport(home, repo) }()
	select {
	case states := <-done:
		if len(states) != len(harnesses) {
			t.Fatalf("every harness must be reported: %+v", states)
		}
		for _, s := range states {
			if s.policy != policyUnread || !strings.Contains(s.detail, "not a regular file") {
				t.Errorf("%s: %+v, want unreadable source", s.name, s)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("harnessReport blocked on a named pipe source")
	}
}

func TestHarnessReportSymlinkIsForeign(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	isolateHarnesses(t)
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	block := gapBegin + "\npolicy\n" + gapEnd + "\n"
	write(t, filepath.Join(home, ".pi", "agent", "APPEND_SYSTEM.md"), block)
	target := filepath.Join(home, "elsewhere.md")
	write(t, target, block)
	link := filepath.Join(home, ".claude", "rules", "global-agent-policy.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	byName := map[string]harnessState{}
	states := harnessReport(home, repo)
	for _, s := range states {
		byName[s.name] = s
	}
	if s := byName["pi"]; s.policy != policyCurrent {
		t.Fatalf("pi: %+v, want current", s)
	}
	if s := byName["claude"]; s.policy != policyForeign || s.detail != "" {
		t.Fatalf("claude: %+v, want foreign", s)
	}
	var out bytes.Buffer
	r := &report{out: &out, tty: true, plain: true}
	r.harnessTable(states)
	if !strings.Contains(out.String(), "foreign") {
		t.Fatalf("table must show foreign: %q", out.String())
	}
}
