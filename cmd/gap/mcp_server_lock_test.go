package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerLockExcludesCLIAndTUI(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	release, err := lockGapMutations(home)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	cmd := rootCmd()
	cmd.SetArgs([]string{"init", root})
	err = cmd.Execute()
	if !errors.Is(err, errGapMutationBusy) {
		t.Errorf("CLI init while locked: %v", err)
	}
	file := projectConfigFile(root)
	if err := saveItem(home, file, true, root, "fixture", []configField{{"pin", true}}); !errors.Is(err, errGapMutationBusy) {
		t.Errorf("TUI save while locked: %v", err)
	}
	if _, err = os.Stat(filepath.Join(root, ".gap")); !os.IsNotExist(err) {
		t.Fatal("project changed")
	}
}
