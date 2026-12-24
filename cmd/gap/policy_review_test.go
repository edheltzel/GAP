package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stdoutFrom(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		io.Copy(&buf, r)
		done <- buf.String()
	}()
	fn()
	w.Close()
	os.Stdout = old
	return <-done
}

func TestNoOverlayLeavesPersonalCommandsOut(t *testing.T) {
	home, _ := policySyncFixture(t)
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(personal, "commands", "core.md"), "a different core command\n")
	if code := syncPolicy(t, "--no-overlay"); code != 0 {
		t.Fatalf("--no-overlay sync exit %d", code)
	}
	if got := readString(t, filepath.Join(home, ".claude", "commands", "core.md")); got != "core command\n" {
		t.Fatalf("core command = %q", got)
	}
}

func TestRememberedOverlayBlocksDefaultFallback(t *testing.T) {
	home, _ := policySyncFixture(t)
	custom := filepath.Join(home, "my-policy")
	write(t, filepath.Join(custom, "AGENTS.md"), "## Custom\n")
	write(t, filepath.Join(home, ".config", "gap", "policy", "AGENTS.md"), "## Default\n")
	write(t, userConfigFile(home), "[policy]\noverlay = \"~/my-policy\"\n")
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("custom sync exit %d", code)
	}
	if err := os.RemoveAll(custom); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(userConfigFile(home)); err != nil {
		t.Fatal(err)
	}
	before := policyFiles(t, home)
	if code := syncPolicy(t); code == 0 {
		t.Fatal("sync fell back to the default folder after the remembered overlay vanished")
	}
	if !mapsEqual(before, policyFiles(t, home)) {
		t.Fatal("a refused sync wrote")
	}
	write(t, userConfigFile(home), "[policy]\noverlay = \"~/.config/gap/policy\"\n")
	if code := syncPolicy(t); code != 0 || !strings.Contains(readString(t, filepath.Join(home, ".claude", "rules", "global-agent-policy.md")), "## Default") {
		t.Fatalf("naming the default folder did not switch to it: exit %d", code)
	}
}

func TestPolicyShowSourcesHashesRawFiles(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	core := "# Core\n\nSee [DOX](docs/agents/dox.md).\n"
	write(t, filepath.Join(repo, "global", "AGENTS.md"), core)
	write(t, filepath.Join(userConfigDir(home), "policy", "AGENTS.md"), "## Mine\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	out := stdoutFrom(t, func() { run([]string{"policy", "show", "--sources"}) })
	if !strings.Contains(out, "sha256="+digest(core)) || !strings.Contains(out, "sha256="+digest("## Mine\n")) {
		t.Fatalf("show --sources does not hash the raw files:\n%s", out)
	}
}

func TestPreviewAndStatusNamePersonalSource(t *testing.T) {
	home, _ := policySyncFixture(t)
	entry := filepath.Join(home, ".config", "gap", "policy", "AGENTS.md")
	write(t, entry, "## Mine\n")
	preview := stdoutFrom(t, func() { syncPolicy(t) })
	if !strings.Contains(preview, "personal "+homeLabel(home, entry)) {
		t.Fatalf("preview does not name the personal source:\n%s", preview)
	}
	status := stdoutFrom(t, func() { run([]string{"status"}) })
	if !strings.Contains(status, "policy personal=on source="+entry) {
		t.Fatalf("status does not name the personal source:\n%s", status)
	}
	write(t, userConfigFile(home), "[policy]\noverlay = false\n")
	status = stdoutFrom(t, func() { run([]string{"status"}) })
	if !strings.Contains(status, "policy personal=stored-off") {
		t.Fatalf("status does not report the opt-out:\n%s", status)
	}
}
