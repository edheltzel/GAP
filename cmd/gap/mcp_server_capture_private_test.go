package main

import (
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
	write(t, filepath.Join(dir, "!file"), "tracked")
	commit, tree := commitAll(t, dir)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, which := range []string{"rev-parse", "fsck", "ls-tree", "ls-tree file", "ls-tree edit"} {
		t.Run(which, func(t *testing.T) {
			cmd, how, _ := strings.Cut(which, " ")
			after := "rm -rf .git || exit 1"
			switch how {
			case "file":
				after += "; printf 'gitdir: elsewhere\\n' > .git || exit 1"
			case "edit":
				after += "; printf 'gitdir: elsewhere\\n' > .git && printf 'edited' > '!file' || exit 1"
			}
			shim := filepath.Join(t.TempDir(), "git")
			write(t, shim, "#!/bin/sh\n"+shellQuote(git)+" \"$@\" || exit $?\nfor arg do\n if [ \"$arg\" = "+cmd+" ]; then "+after+"; fi\ndone\n")
			if err := os.Chmod(shim, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
			_, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
			if err == nil || state != "" {
				t.Fatalf("private .git loss: state=%q err=%v", state, err)
			}
		})
	}
}

func TestMCPServerStoreCheckKeepsByteNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "checkout")
	if err := os.MkdirAll(filepath.Join(dir, "d\xff"), 0o755); err != nil {
		t.Skipf("file system refuses non-UTF-8 names: %v", err)
	}
	write(t, filepath.Join(dir, "d\xff", "file"), "tracked")
	_, tree := commitAll(t, dir)
	if state, err := gapStoreCheck(t.Context(), dir, tree); err != nil || state != storeOK {
		t.Fatalf("unchanged store with a byte name: %s %v", state, err)
	}
}

func TestMCPServerCaptureKeepsByteNames(t *testing.T) {
	a, scratch := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, "checkout")
	if err := os.MkdirAll(filepath.Join(dir, "d\xff"), 0o755); err != nil {
		t.Skipf("file system refuses non-UTF-8 names: %v", err)
	}
	write(t, filepath.Join(dir, "d\xff", "file"), "tracked")
	commit, tree := commitAll(t, dir)
	path, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
	if err != nil || state != storeOK {
		t.Fatalf("capture with a byte name: %s %v", state, err)
	}
	if got := readString(t, filepath.Join(path, "d\xff", "file")); got != "tracked" {
		t.Fatalf("private copy holds %q", got)
	}
}

func TestMCPServerStoreCheckReadsOpenedRoot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "checkout")
	write(t, filepath.Join(dir, "file"), "tracked")
	_, tree := commitAll(t, dir)
	clean := dir + "-clean"
	if err := os.CopyFS(clean, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	write(t, filepath.Join(dir, "file"), "forged")
	if err := os.Rename(dir, dir+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(clean, dir); err != nil {
		t.Fatal(err)
	}
	if state, err := gapStoreCheck(t.Context(), dir, tree); err != nil || state != storeOK {
		t.Fatalf("clean path: %s %v", state, err)
	}
	if state, err := gapStoreCheckRoot(t.Context(), dir, root, tree, true); err != nil || state != storeChanged {
		t.Fatalf("opened checkout verified through its path: %s %v", state, err)
	}
}
