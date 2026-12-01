package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMCPServerTUIRefEditTransaction(t *testing.T) {
	a, base := mcpReadFixture(t)
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"fixture\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	cmd := exec.Command("git", "branch", "next", commit)
	cmd.Dir = remote
	if e := cmd.Run(); e != nil {
		t.Fatal(e)
	}
	cfg := userConfigFile(a.Project.Home)
	write(t, cfg, fmt.Sprintf("[components.fixture]\nrepo = %q\nref = \"master\"\n", remote))
	if e := writeLock(userConfigDir(a.Project.Home), lockFile{Components: map[string]lockEntryM1{"fixture": {Ref: "master", Commit: commit, Tree: tree}}}); e != nil {
		t.Fatal(e)
	}
	run := func(ref string) error {
		cmd := rootCmd()
		cmd.SetArgs([]string{"update", "--tui-from-ref=master", "--tui-to-ref=" + ref, "--", "fixture"})
		return cmd.Execute()
	}
	if e := run("missing"); e == nil {
		t.Fatal("nonexistent ref was accepted")
	}
	cc, _, e := readComponentConfig(readString(t, cfg), "fixture")
	if e != nil || cc.Ref != "master" {
		t.Fatal("rollback", cc, e)
	}
	if e := run("next"); e != nil {
		t.Fatal(e)
	}
	cc, _, e = readComponentConfig(readString(t, cfg), "fixture")
	lk, le := readLock(userConfigDir(a.Project.Home))
	if e != nil || le != nil || cc.Ref != "next" || lk.Components["fixture"].Ref != "next" {
		t.Fatal("commit", cc, lk, e, le)
	}
}
