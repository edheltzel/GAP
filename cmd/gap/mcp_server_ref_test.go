package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerTUIRefEditTransaction(t *testing.T) {
	a, base := mcpReadFixture(t)
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"fixture\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	if _, e := gapGit(t.Context(), remote, "branch", "next", commit); e != nil {
		t.Fatal(e)
	}
	cfg := userConfigFile(a.Project.Home)
	write(t, cfg, fmt.Sprintf("[components.fixture]\nrepo = %q\nref = \"master\"\n", remote))
	if e := writeLock(userConfigDir(a.Project.Home), lockFile{Components: map[string]lockEntryM1{"fixture": {Ref: "master", Commit: commit, Tree: tree}}}); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(remote, ".git", "refs", "heads", "next")); e != nil {
		t.Fatal(e)
	}
	update := func(ref string) int {
		return run([]string{"update", "--tui-from-ref=master", "--tui-to-ref=" + ref, "--", "fixture"})
	}
	if code := update("missing"); code != 1 {
		t.Fatal("nonexistent ref was accepted")
	}
	cc, _, e := readComponentConfig(readString(t, cfg), "fixture")
	if e != nil || cc.Ref != "master" {
		t.Fatal("rollback", cc, e)
	}
	override := projectConfigFile(a.Project.Root)
	write(t, override, "[components.fixture]\nref = \"master\"\n")
	if code := update("next"); code != 1 {
		t.Fatal("project override accepted")
	}
	after, _, _ := readComponentConfig(readString(t, cfg), "fixture")
	locks, err := readLock(userConfigDir(a.Project.Home))
	if err != nil || after.Ref != "master" || locks.Components["fixture"].Ref != "master" {
		t.Fatal("ref edit changed a pin behind a project override")
	}
	write(t, override, "profile = \"crew\"\n[components.fixture]\nref = \"master\"\n")
	write(t, filepath.Join(a.Project.Source, "profiles", "crew.toml"), "[components.fixture]\nref = \"next\"\n")
	if code := update("next"); code != 0 {
		t.Fatalf("update next: exit %d", code)
	}
	cc, _, e = readComponentConfig(readString(t, cfg), "fixture")
	lk, le := readLock(userConfigDir(a.Project.Home))
	if e != nil || le != nil || cc.Ref != "next" || lk.Components["fixture"].Ref != "next" {
		t.Fatal("commit", cc, lk, e, le)
	}
}
