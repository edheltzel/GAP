package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerMissingPriorStore(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := a.Project
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n")
	head, tree := commitAll(t, remote)
	dir := storePath(p.Home, "demo", head)
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.CopyFS(dir, os.DirFS(remote)); e != nil {
		t.Fatal(e)
	}
	write(t, userConfigFile(p.Home), "[components.demo]\nrepo = \"github.com/example/demo\"\nref = \"next\"\nload = \"project\"\n")
	write(t, projectConfigFile(p.Root), "[components.demo]\nload = \"project\"\nnames = [\"util-skill\"]\nagents = [\"claude-code\"]\ncopy = true\n")
	if e := writeLock(userConfigDir(p.Home), lockFile{Components: map[string]lockEntryM1{"demo": {Ref: "next", Commit: head, Tree: tree}}}); e != nil {
		t.Fatal(e)
	}
	primary, _ := commitAll(t, p.Source)
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", primary}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, e := gapGit(t.Context(), p.Source, args...); e != nil {
			t.Fatal(e)
		}
	}
	for _, installed := range []bool{false, true} {
		if e := writeState(p.Home, stateFile{Components: map[string]stateEntry{"demo": {Installed: strings.Repeat("a", 40)}}}); e != nil {
			t.Fatal(e)
		}
		plan, e := a.manage(t.Context(), gapManageInput{Operation: "sync", Only: []string{"demo"}}, false)
		if plan.Cleanup != nil {
			defer plan.Cleanup()
		}
		if e != nil {
			t.Fatalf("installed=%t: %v", installed, e)
		}
		for _, step := range plan.Steps {
			if _, e := step.Apply(t.Context()); e != nil {
				t.Fatal(e)
			}
		}
		if _, e := os.Stat(filepath.Join(p.Root, ".claude", "skills", "util-skill", "SKILL.md")); e != nil {
			t.Fatal(e)
		}
	}
}
