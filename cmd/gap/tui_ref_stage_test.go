package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCommitRefFileRepairsWriteOnlyStage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gap.lock")
	write(t, path, "previous")
	stage := filepath.Join(dir, "gap.lock.stage")
	write(t, stage, "next")
	if err := os.Chmod(stage, 0200); err != nil {
		t.Fatal(err)
	}
	if probe, err := os.OpenFile(stage, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
		probe.Close()
		t.Skip("write-only file stayed readable")
	}
	if err := commitRefFile(stage, path, []byte("previous"), nil, nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0644 || readString(t, path) != "next" {
		t.Fatalf("published %v %v", info, err)
	}
}
