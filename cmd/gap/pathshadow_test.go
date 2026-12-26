package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stubGapOnPath(t *testing.T, path, version string) {
	t.Helper()
	t.Setenv("PATH", "/usr/bin:/bin")
	oldLook, oldVersion := lookPathGap, gapVersionOf
	lookPathGap = func() (string, error) {
		if path == "" {
			return "", errors.New("not found")
		}
		return path, nil
	}
	gapVersionOf = func(string) string { return version }
	t.Cleanup(func() { lookPathGap, gapVersionOf = oldLook, oldVersion })
}

func TestPathShadowNamesPathVersionAndFix(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old", "gap")
	exe := filepath.Join(dir, "new", "gap")
	write(t, old, "x")
	write(t, exe, "y")
	stubGapOnPath(t, old, "gap v0.10.0 (devel+abc1234)")
	got := pathShadow(exe)
	for _, want := range []string{old, "gap v0.10.0 (devel+abc1234)", exe, "before " + filepath.Dir(old), "Delete " + old} {
		if !strings.Contains(got, want) {
			t.Errorf("shadow message lacks %q:\n%s", want, got)
		}
	}
}

func TestPathShadowQuietForDifferentlyNamedBinary(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "a", "gap")
	exe := filepath.Join(dir, "b", "gap-dev")
	write(t, other, "x")
	write(t, exe, "y")
	stubGapOnPath(t, other, "gap v1")
	if got := pathShadow(exe); got != "" {
		t.Errorf("gap-dev is not shadowed by gap: %s", got)
	}
}

func TestPathShadowSkipsVersionProbeWithRelativePathEntry(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "a", "gap")
	exe := filepath.Join(dir, "b", "gap")
	write(t, other, "x")
	write(t, exe, "y")
	stubGapOnPath(t, other, "gap v1")
	t.Setenv("PATH", ".:"+filepath.Dir(other))
	if got := pathShadow(exe); !strings.Contains(got, "version unknown") {
		t.Errorf("probe ran with a relative PATH entry: %s", got)
	}
}

func TestPathShadowQuietWhenPathUsesDotDotOrGoRun(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "a", "gap")
	exe := filepath.Join(dir, "b", "gap")
	write(t, other, "x")
	write(t, exe, "y")
	stubGapOnPath(t, other, "gap v1")
	t.Setenv("PATH", dir+"/a/link/..:"+filepath.Dir(other))
	if got := pathShadow(exe); got != "" {
		t.Errorf("warned although a .. PATH entry makes the lookup ambiguous: %s", got)
	}
	t.Setenv("PATH", filepath.Dir(other))
	goRun := filepath.Join(dir, "go-build123", "b001", "exe", "gap")
	write(t, goRun, "z")
	if got := pathShadow(goRun); got != "" {
		t.Errorf("warned for a go run binary: %s", got)
	}
	builder := filepath.Join(dir, "go-builder", "go", "bin", "gap")
	write(t, builder, "z")
	if got := pathShadow(builder); got == "" {
		t.Errorf("a user named go-builder must still get the warning")
	}
	cached := filepath.Join(dir, "gocache", "ab", "exe", "gap")
	write(t, cached, "z")
	t.Setenv("GOCACHE", filepath.Join(dir, "gocache"))
	if got := pathShadow(cached); got != "" {
		t.Errorf("warned for a binary in GOCACHE: %s", got)
	}
}

func TestPathShadowQuietWhenFirstOrAbsent(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "gap")
	write(t, exe, "x")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	stubGapOnPath(t, link, "gap v1")
	if got := pathShadow(exe); got != "" {
		t.Errorf("same binary through a symlink reported: %s", got)
	}
	stubGapOnPath(t, "", "")
	if got := pathShadow(exe); got != "" {
		t.Errorf("no gap on PATH reported: %s", got)
	}
}

func TestSelfUpdateEndsWithShadowWarning(t *testing.T) {
	e := newSelfUpdateEnv(t)
	e.advanceOrigin(t)
	other := filepath.Join(t.TempDir(), "gap")
	write(t, other, "old")
	stubGapOnPath(t, other, "gap v0.10.0")
	code, out := selfUpdateRun(t)
	if code != 0 {
		t.Fatalf("self-update exit %d:\n%s", code, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, other) || !strings.Contains(last, "gap v0.10.0") || !strings.Contains(last, "before") {
		t.Fatalf("last line does not name the other gap, its version and the fix:\n%s", out)
	}
}

func TestStatusReportsShadowInHumanAndJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	isolateHarnesses(t)
	repo, _ := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	other := filepath.Join(t.TempDir(), "gap")
	write(t, other, "old")
	stubGapOnPath(t, other, "gap v0.10.0")
	self := filepath.Join(t.TempDir(), "gap")
	write(t, self, "new")
	oldSelf := selfPath
	selfPath = func() (string, error) { return self, nil }
	t.Cleanup(func() { selfPath = oldSelf })

	env, _, code := agentRun(t, rootCmd(), "status", "--format", "json")
	raw, err := json.Marshal(env.Data)
	if err != nil {
		t.Fatal(err)
	}
	var data statusData
	if json.Unmarshal(raw, &data) != nil || code != 0 || !strings.Contains(data.PathShadow, other) || !strings.Contains(data.PathShadow, "gap v0.10.0") {
		t.Fatalf("status --format json lacks the shadow warning: exit %d data %s", code, raw)
	}

	var exit int
	out, stderr := captureStd(t, func() { exit = run([]string{"status"}) })
	lines := strings.Split(strings.TrimSpace(out+stderr), "\n")
	if exit != 0 || !strings.Contains(lines[len(lines)-1], other) {
		t.Fatalf("status does not end with the shadow warning (exit %d):\n%s%s", exit, out, stderr)
	}
}
