package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMCPServerCaptureRejectsLiveTrackedEdit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture needs a POSIX git wrapper")
	}
	a, scratch := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, "checkout")
	file := filepath.Join(dir, "skill", "SKILL.md")
	write(t, file, "original\n")
	commit, tree := commitAll(t, dir)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(t.TempDir(), "git")
	write(t, shim, "#!/bin/sh\nfor arg do\n if [ \"$arg\" = fsck ]; then printf 'modified\\n' > "+shellQuote(file)+" || exit 1; fi\ndone\nexec "+shellQuote(git)+" \"$@\"\n")
	if err := os.Chmod(shim, 0700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
	if readString(t, file) != "modified\n" {
		t.Fatal("fixture did not edit the live checkout during private verification")
	}
	if err != nil || state != storeChanged {
		t.Fatalf("expected changed live checkout, got %q: %v", state, err)
	}
}
