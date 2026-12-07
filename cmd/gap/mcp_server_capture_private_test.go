package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMCPServerPrivateGitLossIsIO(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture needs a POSIX git wrapper")
	}
	a, scratch := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, "checkout")
	write(t, filepath.Join(dir, "file"), "tracked")
	commit, tree := commitAll(t, dir)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, which := range []string{"rev-parse", "fsck"} {
		t.Run(which, func(t *testing.T) {
			shim := filepath.Join(t.TempDir(), "git")
			drop := "rm -rf .git || exit 1"
			write(t, shim, "#!/bin/sh\n"+shellQuote(git)+" \"$@\" || exit $?\nfor arg do\n if [ \"$arg\" = "+which+" ]; then "+drop+"; fi\ndone\n")
			if err := os.Chmod(shim, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
			_, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
			if err == nil || state != "" || strings.Contains(err.Error(), "changed during verification") {
				t.Fatalf("private .git loss: state=%q err=%v", state, err)
			}
		})
	}
}

func TestMCPServerPrivateCheckoutBoundToOpenedRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture needs a POSIX git wrapper")
	}
	a, scratch := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, "checkout")
	write(t, filepath.Join(dir, "file"), "tracked")
	commit, tree := commitAll(t, dir)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(scratch, "impostor")
	write(t, filepath.Join(other, "file"), "forged")
	if _, err := gapGit(t.Context(), other, "init", "-q", "--template="); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(t.TempDir(), "git")
	swap := "target=$(pwd); case \"$target\" in /dev/fd/*) ;; *) exit 0 ;; esac; parent=$(dirname \"$target\"); forged=" + shellQuote(other) + "; mv \"$target\" \"$parent/displaced\" || exit 1; mv \"$forged\" \"$target\" || exit 1"
	write(t, shim, "#!/bin/sh\n"+shellQuote(git)+" \"$@\" || exit $?\nfor arg do\n if [ \"$arg\" = fsck ]; then "+swap+"; fi\ndone\n")
	if err := os.Chmod(shim, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(t.TempDir(), "git.log")
	gapGitDirLog = log
	t.Cleanup(func() { gapGitDirLog = "" })
	out, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
	if err == nil || state == storeOK || out != "" {
		t.Fatalf("swapped private checkout accepted: path=%q state=%q err=%v", out, state, err)
	}
	seen, readErr := os.ReadFile(log)
	if readErr != nil || !bytes.Contains(seen, []byte("/dev/fd/")) || bytes.Contains(seen, []byte(dir)) {
		t.Fatalf("git was not bound to the verified descriptor: %s %v", seen, readErr)
	}
	if readString(t, filepath.Join(scratch, "displaced", "file")) != "tracked" {
		t.Fatal("fixture did not move the verified checkout")
	}
}
