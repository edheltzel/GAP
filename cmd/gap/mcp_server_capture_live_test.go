package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMCPServerCaptureDisappearance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture needs a POSIX git wrapper")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, which := range []string{"live entry", "live root", "private checkout", "private before fsck", "unreadable metadata"} {
		t.Run(which, func(t *testing.T) {
			a, scratch := mcpReadFixture(t)
			dir := filepath.Join(a.Project.Home, "checkout")
			file := filepath.Join(dir, "file")
			write(t, file, "tracked")
			commit, tree := commitAll(t, dir)
			if which == "unreadable metadata" {
				meta := filepath.Join(dir, ".git")
				if err := os.Chmod(meta, 0); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(meta, 0700)
				if _, err := os.Stat(filepath.Join(meta, "objects")); !os.IsPermission(err) {
					t.Skip("test requires enforced directory permissions")
				}
			} else {
				move := "mv " + shellQuote(file) + " " + shellQuote(filepath.Join(scratch, "moved-entry"))
				if which == "live root" {
					move = "mv " + shellQuote(dir) + " " + shellQuote(filepath.Join(scratch, "moved-root"))
				}
				trigger := "fsck"
				if which == "private before fsck" {
					trigger = "rev-parse"
					move = "rm -rf .git"
				}
				if which == "private checkout" {
					move = "mv \"$PWD\" " + shellQuote(filepath.Join(scratch, "moved-checkout"))
				}
				shim := filepath.Join(t.TempDir(), "git")
				write(t, shim, "#!/bin/sh\n"+shellQuote(git)+" \"$@\" || exit $?\nfor arg do\n if [ \"$arg\" = "+trigger+" ]; then "+move+" || exit 1; fi\ndone\n")
				if err := os.Chmod(shim, 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
			}
			_, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
			switch which {
			case "live entry":
				if err != nil || state != storeMissing || readString(t, filepath.Join(scratch, "moved-entry")) != "tracked" {
					t.Fatalf("missing live entry: %s, %v", state, err)
				}
			case "live root":
				if err != nil || state != storeMissing || readString(t, filepath.Join(scratch, "moved-root", "file")) != "tracked" {
					t.Fatalf("missing live root: %s, %v", state, err)
				}
			case "private checkout":
				if err == nil || state != "" || readString(t, filepath.Join(scratch, "moved-checkout", "file")) != "tracked" {
					t.Fatalf("missing private checkout: %s, %v", state, err)
				}
			case "private before fsck":
				if err == nil || state != "" {
					t.Fatalf("missing private metadata: %s, %v", state, err)
				}
			default:
				if !os.IsPermission(err) || state != "" {
					t.Fatalf("unreadable metadata: %s, %v", state, err)
				}
			}
		})
	}
}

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
