package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDirectoryCLISubprocess(t *testing.T) {
	if root := os.Getenv("GAP_TEST_DIR_CLI_ROOT"); root != "" {
		sourceRootFor = root
		var args []string
		if err := json.Unmarshal([]byte(os.Getenv("GAP_TEST_DIR_CLI_ARGS")), &args); err != nil {
			t.Fatal(err)
		}
		os.Exit(run(args))
	}
}
func directoryCLI(t *testing.T, e *utilityEnv, code int, args ...string) string {
	t.Helper()
	raw, _ := json.Marshal(append([]string{"update"}, args...))
	cmd := exec.Command(os.Args[0], "-test.run=^TestDirectoryCLISubprocess$")
	cmd.Dir = e.project
	cmd.Env = append(os.Environ(), "GAP_TEST_DIR_CLI_ROOT="+e.repo, "GAP_TEST_DIR_CLI_ARGS="+string(raw), "GAP_FORMAT=human", "NO_COLOR=1")
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code {
		t.Fatalf("%v: %v: %s", args, err, out)
	}
	return string(out)
}
func TestDirectoryCLI(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, head := addExternalExample(t, e, false)
	before := readString(t, path)
	write(t, filepath.Join(e.project, ".agents", "skills", "unknown", "SKILL.md"), dirSkillText)
	for _, args := range [][]string{{"--global", "--project"}, {"--path", base, "--global"}, {"--project", "remote"}, {"--no-lock"}, {"--project", "--adopt", "../other"}, {"--global", "--no-lock", "--adopt", "demo"}, {"--force"}, {"--path", base, "--tui-from-ref", "next"}, {"--project", "--discover", "--force"}, {"--path", "missing"}} {
		directoryCLI(t, e, 1, args...)
	}
	if got := directoryCLI(t, e, 0, "--global", "--discover"); !strings.Contains(got, "util-skill") || strings.Contains(got, "unknown") {
		t.Fatal(got)
	}
	if got := directoryCLI(t, e, 0, "--project", "--dry-run"); !strings.Contains(got, "unknown") || !strings.Contains(got, "repository") {
		t.Fatal(got)
	}
	if got := directoryCLI(t, e, 0, "--path", base, "--dry-run"); !strings.Contains(got, head) || readString(t, path) != before {
		t.Fatal(got)
	}
	if got := directoryCLI(t, e, 0, "--global"); !strings.Contains(got, "1 updated") || !strings.Contains(readString(t, path), head) {
		t.Fatal(got)
	}
	if got := directoryCLI(t, e, 0, "--global", "--adopt", "util-skill", "--dry-run"); !strings.Contains(got, "1 to adopt") || e.exists(".config/gap/gap.lock") {
		t.Fatal(got)
	}
	if got := directoryCLI(t, e, 0, "--global", "--adopt", "util-skill"); !strings.Contains(got, "1 adopted") || !e.exists(".config/gap/gap.lock") {
		t.Fatal(got)
	}
}
func TestDirectoryCLIRequiresNoLocks(t *testing.T) {
	e := newUtilityEnv(t, "")
	base := filepath.Join(e.home, ".agents", "skills")
	if err := os.MkdirAll(base, 0755); err != nil {
		t.Fatal(err)
	}
	_, head := trackedExample(t, base)
	xdg := t.TempDir()
	t.Setenv("XDG_STATE_HOME", xdg)
	paths := []string{filepath.Join(e.home, ".agents", ".skill-lock.json"), skillLockPath(e.home), filepath.Join(e.project, "skills-lock.json"), filepath.Join(e.repo, "gap.lock"), filepath.Join(userConfigDir(e.home), "gap.lock")}
	stamp := time.Unix(1000000000, 0)
	for _, p := range paths {
		write(t, p, "invalid")
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, format := range []string{"human", "json", "toon"} {
		args := []string{"--global", "--no-lock", "--format", format}
		directoryCLI(t, e, 1, append(args, "--project")...)
		got := directoryCLI(t, e, 0, append(args, "--dry-run")...)
		if !strings.Contains(got, "Warning:") || !strings.Contains(got, "local") {
			t.Fatal(got)
		}
	}
	if err := os.MkdirAll(refSavePath(e.home), 0700); err != nil {
		t.Fatal(err)
	}
	directoryCLI(t, e, 1, "--global", "--no-lock")
	if err := os.Remove(refSavePath(e.home)); err != nil {
		t.Fatal(err)
	}
	got := directoryCLI(t, e, 0, "--global", "--no-lock")
	if !strings.Contains(got, head) || strings.Index(got, "Warning:") > strings.Index(got, "updated") {
		t.Fatal(got)
	}
	for _, p := range paths {
		args := []string{"-c", "%X", p}
		if runtime.GOOS == "darwin" {
			args = []string{"-f", "%a", p}
		}
		if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
			s, err := exec.Command("stat", args...).Output()
			if err != nil || strings.TrimSpace(string(s)) != "1000000000" {
				t.Fatalf("lock read: %s, %s %v", p, s, err)
			}
		}
		if readString(t, p) != "invalid" {
			t.Fatal("lock modified", p)
		}
	}
}

func TestDirectoryCLIExplicitProject(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, head := addExternalExample(t, e, true)
	e.project = t.TempDir()
	out := directoryCLI(t, e, 0, "--path", base)
	if !strings.Contains(out, "1 updated") || !strings.Contains(readString(t, path), head) {
		t.Fatal(out)
	}
}
