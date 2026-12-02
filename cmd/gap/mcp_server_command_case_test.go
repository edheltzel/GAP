package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerHistoricalCommandDirectory(t *testing.T) {
	for _, location := range []string{"former", "active", "linked-home"} {
		t.Run(location, func(t *testing.T) {
			a, base := mcpReadFixture(t)
			p := a.Project
			write(t, filepath.Join(p.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
			historical := filepath.Join(p.Home, "former", "guide.md")
			if location == "active" {
				historical = commandDests(p.Home, "guide.md")[0]
			} else if location == "linked-home" {
				alias := filepath.Join(base, "home-alias")
				if err := os.Symlink(p.Home, alias); err != nil {
					t.Fatal(err)
				}
				historical = commandDests(alias, "guide.md")[0]
				write(t, historical, "previous")
			}
			if err := recordOwnership(p.Home, "previous", nil, []string{historical}, ""); err != nil {
				t.Fatal(err)
			}
			remote := filepath.Join(base, "remote")
			writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\ncommands = [\"commands/guide.md\"]\n")
			write(t, filepath.Join(remote, "commands", "guide.md"), "package")
			commit, tree := commitAll(t, remote)
			a.fetch = func(_ context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
				return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, os.CopyFS(dir, os.DirFS(remote))
			}
			plan, err := a.manage(t.Context(), gapManageInput{Operation: "update", PackageID: "demo"}, false)
			if plan.Cleanup != nil {
				defer plan.Cleanup()
			}
			if location == "former" && err != nil || location != "former" && (err == nil || !strings.Contains(err.Error(), "published by both")) {
				t.Fatalf("%s copy: %v", location, err)
			}
		})
	}
}
