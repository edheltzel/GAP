package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerPriorStoreIOStaysIO(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := a.Project
	prior := strings.Repeat("c", 40)
	store := storePath(p.Home, "demo", prior)
	if err := os.MkdirAll(filepath.Join(store, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(store, 0700) })
	if _, err := os.ReadDir(store); !os.IsPermission(err) {
		t.Skip("test requires enforced directory permissions")
	}
	plan := gapMutationPlan{}
	c := component{ID: "demo", Repo: "example/demo", Ref: "master", User: true, Skills: []string{"util-skill"}, Manifest: true}
	sel := gapManageSelection{IDs: []string{"demo"}, Config: distro{Components: map[string]component{"demo": c}}, Lock: lockFile{Components: map[string]lockEntryM1{"demo": {Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}}}}
	if err := writeState(p.Home, stateFile{Components: map[string]stateEntry{"demo": {Installed: prior, Skills: []string{"util-skill"}}}}); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(p.Home, ".agents", "skills", "util-skill")
	write(t, filepath.Join(installed, "SKILL.md"), "---\nname: util-skill\ndescription: edited\n---\nedited body\n")
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	a.fetch = func(_ context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, os.CopyFS(dir, os.DirFS(remote))
	}
	err := a.planSelected(t.Context(), &plan, base, sel, gapManageInput{Operation: "update"})
	var issue *axiError
	if !errors.As(err, &issue) || issue.Code != codeIO || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("prior-store I/O became %v", err)
	}
}
