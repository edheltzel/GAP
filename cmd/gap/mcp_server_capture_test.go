package main

import (
	"os"
	"path/filepath"
	"testing"
)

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
