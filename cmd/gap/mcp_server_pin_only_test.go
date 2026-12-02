package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerDistroPinWithoutInstall(t *testing.T) {
	a, base := mcpReadFixture(t)
	write(t, filepath.Join(a.Project.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"github.com/example/demo\"\nref = \"master\"\n")
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n[hooks]\ninstall = \"fixture-install\"\n")
	head, tree := commitAll(t, remote)
	a.fetch = func(ctx context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		return lockEntryM1{Ref: c.Ref, Commit: head, Tree: tree}, os.CopyFS(dir, os.DirFS(remote))
	}
	p, e := a.manage(t.Context(), gapManageInput{Operation: "update", PackageID: "demo"}, false)
	if p.Cleanup != nil {
		defer p.Cleanup()
	}
	if e != nil {
		t.Fatal(e)
	}
	for _, step := range p.Steps {
		if step.Name != "demo:store" && step.Name != "demo:lock" {
			t.Fatal(step.Name)
		}
	}
}
