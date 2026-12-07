package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestMCPServerWriteOnlyStageKeepsDescriptor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gap.lock")
	write(t, path, "previous")
	stage := filepath.Join(dir, "stage")
	write(t, stage, "probe")
	if err := os.Chmod(stage, 0200); err != nil {
		t.Fatal(err)
	}
	probe, err := os.OpenFile(stage, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err == nil {
		probe.Close()
		t.Skip("write-only file stayed readable")
	}
	if !os.IsPermission(err) {
		t.Fatal(err)
	}
	err = writeRefFile(path, []byte("previous"), "repaired", nil, func() error {
		matches, _ := filepath.Glob(path + ".*.tmp")
		if len(matches) != 1 {
			return errors.New("stage missing")
		}
		if err := os.Chmod(matches[0], 0200); err != nil {
			return err
		}
		return os.Chmod(path, 0644)
	})
	body := ""
	if b, readErr := os.ReadFile(path); readErr == nil {
		body = string(b)
	}
	if err != nil || body != "repaired" {
		info, _ := os.Stat(path)
		t.Fatalf("write-only stage: live=%v err=%v body=%q", info.Mode().Perm(), err, body)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0644 {
		t.Fatalf("published mode: %v %v", info, err)
	}
}

func TestSaveSelectedPinReopensWriteOnlyStage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	commit, tree := strings.Repeat("a", 40), strings.Repeat("b", 40)
	write(t, userConfigFile(home), "[components.pkg]\nrepo = \"github.com/o/r\"\nref = \"master\"\n")
	write(t, filepath.Join(userConfigDir(home), "gap.lock"), "schema = \"2\"\n\n[components.pkg]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	pin := lockEntryM1{Ref: "next", Commit: strings.Repeat("c", 40), Tree: strings.Repeat("d", 40)}
	stageText = func(path, tmp, text string) error { // write-only stage
		if err := realStageText(path, tmp, text); err != nil {
			return err
		}
		return os.Chmod(tmp, 0200)
	}
	t.Cleanup(func() { stageText = realStageText })
	if err := saveSelectedPin(home, "pkg", "github.com/o/r", "master", "next", lockEntryM1{Ref: "master", Commit: commit, Tree: tree}, pin, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(userConfigFile(home))
	if err != nil || !strings.Contains(string(got), "ref = \"next\"") {
		t.Fatalf("config: %v %s", err, got)
	}
	locked, err := os.ReadFile(filepath.Join(userConfigDir(home), "gap.lock"))
	if err != nil || !strings.Contains(string(locked), pin.Commit) {
		t.Fatalf("lock: %v %s", err, locked)
	}
}
