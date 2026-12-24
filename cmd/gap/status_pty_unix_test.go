//go:build unix

package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

func TestStatusPTYHelper(t *testing.T) {
	if os.Getenv("GAP_TEST_STATUS_HELPER") != "1" {
		t.Skip("helper process")
	}
	sourceRootFor = os.Getenv("GAP_TEST_REPO")
	os.Exit(run([]string{"status"}))
}

// statusOnTerminal runs gap status in a child process whose stdout and stderr are a pseudo-terminal.
func statusOnTerminal(t *testing.T, home, repo string) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestStatusPTYHelper$")
	cmd.Env = append(os.Environ(), "GAP_TEST_STATUS_HELPER=1", "GAP_TEST_REPO="+repo, "HOME="+home, "TERM=xterm-256color", "NO_COLOR=1", "CODEX_HOME=")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 160})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() { io.Copy(&buf, tty); close(done) }()
	cmd.Wait()
	<-done
	return ansi.Strip(buf.String())
}

func TestTerminalStatusNamesPersonalSource(t *testing.T) {
	home, repo := policySyncFixture(t)
	alternate := filepath.Join(home, "alternate")
	write(t, filepath.Join(alternate, "AGENTS.md"), "## Mine\n")
	write(t, userConfigFile(home), "[policy]\noverlay = \"~/alternate\"\n")
	if out := statusOnTerminal(t, home, repo); !strings.Contains(out, filepath.Join(alternate, "AGENTS.md")) || !strings.Contains(out, "Personal policy  on") {
		t.Fatalf("terminal status does not name the personal source:\n%s", out)
	}
	write(t, userConfigFile(home), "[policy]\noverlay = false\n")
	write(t, filepath.Join(home, ".config", "gap", "policy", "AGENTS.md"), "## Stored\n")
	if out := statusOnTerminal(t, home, repo); !strings.Contains(out, "Personal policy  stored-off") {
		t.Fatalf("terminal status does not report the opt-out:\n%s", out)
	}
}
