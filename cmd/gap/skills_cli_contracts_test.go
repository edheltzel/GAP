package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runSkillsCLI(t *testing.T, e *utilityEnv, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = e.project
	cmd.Env = []string{
		"GAP_TEST_AS_GAP=1", "GAP_TEST_MAIN=1", "GAP_TEST_SOURCE=" + e.repo,
		"HOME=" + e.home, "PATH=" + os.Getenv("PATH"), "TERM=xterm-256color",
		"GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + filepath.Join(e.home, ".gitconfig"),
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() < 0 {
			t.Fatalf("gap %v did not exit normally: %v\n%s\n%s", args, err, &stdout, &stderr)
		}
		code = exit.ExitCode()
	}
	t.Logf("gap %v: exit %d\nstdout: %s\nstderr: %s", args, code, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestSkillsCLIFailureExits(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"unknown-repo", []string{"add", "fixture/missing", "-g", "-y"}, 1, "missing.git"},
		{"unknown-flag", []string{"add", "--skil", "util-skill", "fixture/missing"}, 1, "unknown flag --skil; did you mean --skill?"},
		{"find-no-index", []string{"find", "review my PR"}, 1, "No search index yet"},
		{"find-no-query", []string{"find"}, 1, "accepts 1 arg(s), received 0"},
		{"tui-no-terminal", []string{"tui"}, 2, "gap tui needs a terminal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			if tc.name == "unknown-repo" {
				missing := filepath.Join(e.project, "missing.git")
				write(t, filepath.Join(e.home, ".gitconfig"), fmt.Sprintf("[url %q]\n\tinsteadOf = https://github.com/fixture/missing.git\n", missing))
				tc.want = missing
			}
			code, stdout, stderr := runSkillsCLI(t, e, tc.args...)
			if code != tc.code || !strings.Contains(stdout+stderr, tc.want) {
				t.Fatalf("want exit %d and %q, got exit %d", tc.code, tc.want, code)
			}
		})
	}
}

func TestSkillsCLIAddThenUpdateByExactSkillName(t *testing.T) {
	e := newUtilityEnv(t, "")
	code, stdout, _ := runSkillsCLI(t, e, addGlobalArgs("add", e.remote, "--skill", "util-skill")...)
	if code != 0 {
		t.Fatalf("add: want exit 0, got %d", code)
	}
	if !strings.Contains(stdout, "gap update remote") {
		t.Error("add stdout must name the package update command: gap update remote")
	}
	installed := filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md")
	original := readString(t, installed)
	lockCommit := func() string {
		t.Helper()
		lock, err := readLock(userConfigDir(e.home))
		if err != nil {
			t.Fatal(err)
		}
		return lock.Components["remote"].Commit
	}
	first := lockCommit()
	if first == "" {
		t.Fatal("add did not lock remote")
	}
	updated := original + "\nUpdated fixture content.\n"
	write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), updated)
	second, _ := commitAll(t, e.remote)

	code, _, stderr := runSkillsCLI(t, e, "update", "UTIL-SKILL")
	if code != 1 || strings.Contains(stderr, "gap update remote") || lockCommit() != first || readString(t, installed) != original {
		t.Fatal("a differently cased skill must not resolve to remote or change the installation")
	}
	code, _, stderr = runSkillsCLI(t, e, "update", "util-skill")
	if code != 1 || !strings.Contains(stderr, "gap update remote") || lockCommit() != first || readString(t, installed) != original {
		t.Error("the exact skill name must point to gap update remote without changing the installation")
	}
	code, stdout, _ = runSkillsCLI(t, e, "update", "remote")
	if code != 0 || !strings.Contains(stdout, "remote moved from") || lockCommit() != second || readString(t, installed) != updated {
		t.Fatal("updating the suggested package must move its lock and install the new skill content")
	}
}

func TestSkillsCLIHumanUnknownPackageHints(t *testing.T) {
	for _, tc := range []struct {
		name string
		arg  string
	}{
		{"update", "nosuch"},
		{"restore", "nosuch"},
		{"pin", "nosuch@master"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			code, _, stderr := runSkillsCLI(t, e, tc.name, tc.arg)
			if code != 1 || !strings.Contains(stderr, "package nosuch") || !strings.Contains(stderr, "gap list shows the id of every package") {
				t.Fatalf("want exit 1, an unknown-package error, and the gap list hint on stderr; got exit %d:\n%s", code, stderr)
			}
		})
	}
}
