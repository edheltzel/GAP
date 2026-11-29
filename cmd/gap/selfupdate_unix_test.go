//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func fakeGap(t *testing.T, script string) (exe, page string) {
	t.Helper()
	root := t.TempDir()
	exe = filepath.Join(root, "bin", "gap")
	write(t, exe, script)
	if err := os.Chmod(exe, 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, filepath.Join(root, "share", "man", "man1", "gap.1")
}

func withUmask(mask int, f func()) {
	old := syscall.Umask(mask)
	defer syscall.Umask(old)
	f()
}

func TestInstallManualCreatesMissingPage(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	withUmask(0o077, func() { installManual(newReport(new(bytes.Buffer)), exe) })
	info, err := os.Stat(page)
	text, _ := os.ReadFile(page)
	if err != nil || info.Mode().Perm() != 0o644 || string(text) != ".TH GAP 1\n" {
		t.Fatalf("missing manual must be installed world readable: %v %v %q", err, info, text)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(page), ".gap.1.*")); len(left) != 0 {
		t.Fatalf("staging files left behind: %v", left)
	}
}

func TestInstallManualReplacesAtomically(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	write(t, page, "old\n")
	before, err := os.Stat(page)
	if err != nil {
		t.Fatal(err)
	}
	withUmask(0o077, func() { installManual(newReport(new(bytes.Buffer)), exe) })
	after, err := os.Stat(page)
	if err != nil || os.SameFile(before, after) || after.Mode().Perm() != 0o644 || readString(t, page) != ".TH GAP 1\n" {
		t.Fatalf("manual must be renamed into place, not rewritten: %v same=%v %v", err, os.SameFile(before, after), after)
	}
}

func TestInstallManualFailureKeepsOldPage(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\nexit 3\n")
	write(t, page, "old\n")
	out := new(bytes.Buffer)
	installManual(newReport(out), exe)
	if readString(t, page) != "old\n" || !strings.Contains(out.String(), "not installed") {
		t.Fatalf("a failed gap man must keep the old page and say so: %q\n%s", readString(t, page), out)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(page), ".gap.1.*")); len(left) != 0 {
		t.Fatalf("staging files left behind: %v", left)
	}
}

func TestInstallManualFailureCreatesNothing(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\nexit 3\n")
	installManual(newReport(new(bytes.Buffer)), exe)
	if _, err := os.Stat(filepath.Dir(page)); !os.IsNotExist(err) {
		t.Fatalf("a failed gap man must not create %s: %v", filepath.Dir(page), err)
	}
}

func TestManInstallWritesBesideBinary(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	old := selfPath
	selfPath = func() (string, error) { return exe, nil }
	t.Cleanup(func() { selfPath = old })
	out, err := runGap(t, "man", "--install")
	if err != nil || !strings.Contains(out, "Installed the manual") || readString(t, page) != ".TH GAP 1\n" {
		t.Fatalf("gap man --install: %v\n%s", err, out)
	}
}

func TestInstallTldrPublishesReadablePage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom pages")
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + "/ (OS convention)\n"})
	var path string
	var err error
	withUmask(0o077, func() { path, err = installTldr([]byte("# gap\n")) })
	info, statErr := os.Stat(path)
	if err != nil || statErr != nil || path != filepath.Join(dir, "gap.page.md") || info.Mode().Perm() != 0o644 || readString(t, path) != "# gap\n" {
		t.Fatalf("tldr page must land in tealdeer's custom dir, world readable: %q %v %v %v", path, err, statErr, info)
	}
}
