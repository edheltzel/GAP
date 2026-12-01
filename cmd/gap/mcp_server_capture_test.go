package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerCachedRenderPermissions(t *testing.T) {
	a, base := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, "checkout")
	modes := map[string]os.FileMode{"SKILL.md": 0644, "shared": 0664, "script": 0751}
	for name, mode := range modes {
		path := filepath.Join(dir, "skill", name)
		write(t, path, name)
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	commit, tree := commitAll(t, dir)
	cached, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, base, commit, tree)
	if err != nil || state != storeOK {
		t.Fatal(state, err)
	}
	for label, checkout := range map[string]string{"fresh": dir, "cached": cached} {
		stage, err := gapRendered(t.Context(), base, filepath.Join(checkout, "skill"), manifestEntry{}, "skill", skillDest{})
		if err != nil {
			t.Fatal(err)
		}
		for name, mode := range modes {
			info, err := os.Stat(filepath.Join(stage, name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != mode {
				t.Errorf("%s render of %s: mode %04o, want %04o", label, name, info.Mode().Perm(), mode)
			}
		}
	}
}

func TestMCPServerStoreCapture(t *testing.T) {
	a, base := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, "store")
	path := filepath.Join(dir, "file")
	write(t, path, "original")
	commit, tree := commitAll(t, dir)
	out, st, e := gapCaptureStore(t.Context(), a.Project.Home, dir, base, commit, tree)
	if e != nil || st != storeOK {
		t.Fatal(st, e)
	}
	config := filepath.Join(dir, ".git", "config")
	original := readString(t, config)
	write(t, config, "not a valid config [\n")
	if _, st, e := gapCaptureStore(t.Context(), a.Project.Home, dir, base, commit, tree); e == nil && st == storeOK {
		t.Error("invalid repository config was accepted")
	}
	write(t, config, original)
	write(t, path, "updated")
	if readString(t, filepath.Join(out, "file")) != "original" {
		t.Fatal("capture shares live bytes")
	}
	if _, st, e := gapCaptureStore(t.Context(), a.Project.Home, dir, base, commit, tree); e == nil && st == storeOK {
		t.Fatal("unlocked content captured")
	}
	if e := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, "meta")); e != nil {
		t.Fatal(e)
	}
	write(t, filepath.Join(dir, ".git"), "gitdir: meta\n")
	if _, st, e := gapCaptureStore(t.Context(), a.Project.Home, dir, base, commit, ""); e == nil && st == storeOK {
		t.Fatal("indirect metadata accepted")
	}
}
