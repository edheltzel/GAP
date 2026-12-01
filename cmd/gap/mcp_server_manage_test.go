package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerHookFreePackageLifecycle(t *testing.T) {
	a, base := mcpReadFixture(t)
	head, _ := commitAll(t, a.Project.Source)
	if _, e := gapGit(t.Context(), a.Project.Source, "update-ref", "refs/remotes/origin/master", head); e != nil {
		t.Fatal(e)
	}
	if _, e := gapGit(t.Context(), a.Project.Source, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"); e != nil {
		t.Fatal(e)
	}
	write(t, projectConfigFile(a.Project.Root), "profile = \"machine\"\nslug = \"fixture\"\n")
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	a.fetch = func(ctx context.Context, dir string, c component, pin lockEntryM1, latest bool) (lockEntryM1, error) {
		if c.Repo != "github.com/example/demo" {
			t.Fatalf("unexpected fetch %s", c.Repo)
		}
		if err := os.CopyFS(dir, os.DirFS(remote)); err != nil {
			t.Fatal(err)
		}
		return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, nil
	}
	run := func(id string, in gapManageInput) gapMutationReceipt {
		t.Helper()
		r := executeGapMutation(t.Context(), gapMutationRequest{Home: a.Project.Home, Project: a.Project.Root, Profile: a.Project.Profile, Source: a.Project.Source, Allowed: true, Confirm: true, Operation: in.Operation, ID: id, Args: in}, func(ctx context.Context) (gapMutationPlan, error) {
			plan, e := a.manage(ctx, in, false)
			if e != nil {
				t.Logf("preflight: %v", e)
			}
			return plan, e
		})
		if r.State != "committed" {
			t.Fatalf("%s: %+v", in.Operation, r)
		}
		return r
	}
	a.Project.Selector = "fixture"
	a.Project.Profile = "fixture"
	write(t, filepath.Join(a.Project.Source, "profiles", "fixture.toml"), "[components.demo]\nref = \"selected\"\n")
	write(t, projectConfigFile(a.Project.Root), "[components.demo]\nload = \"project\"\n[components.demo.skills.alias]\nfrom = \"util-skill\"\n")
	run("fixture-add-alias-01", gapManageInput{Operation: "add", PackageID: "demo", Skills: []string{"alias"}, Agents: []string{"claude-code"}, Copy: true})
	locks0, e := readLock(userConfigDir(a.Project.Home))
	if e != nil || locks0.Components["demo"].Ref != "selected" {
		t.Errorf("profile pin: %+v %v", locks0, e)
	}
	if _, err := os.Stat(filepath.Join(a.Project.Root, ".claude", "skills", "alias", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	add := gapManageInput{Operation: "add", PackageID: "demo", Skills: []string{"util-skill"}, Agents: []string{"claude-code"}, Copy: true}
	run("fixture-add-000001", add)
	dst := filepath.Join(a.Project.Root, ".claude", "skills", "util-skill", "SKILL.md")
	original := readString(t, dst)
	mode, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dst, mode.Mode().Perm()^0040); err != nil {
		t.Fatal(err)
	}
	run("fixture-restore-mode", gapManageInput{Operation: "restore", PackageID: "demo"})
	fixed, err := os.Stat(dst)
	if err != nil || fixed.Mode().Perm() != mode.Mode().Perm() {
		t.Fatalf("permission-only drift not restored: %v, %v", fixed, err)
	}
	write(t, dst, "local edit")
	run("fixture-restore-01", gapManageInput{Operation: "restore", PackageID: "demo"})
	if readString(t, dst) != original {
		t.Fatal("restore did not repair skill")
	}
	path := filepath.Join(remote, "skills", "util-skill", "SKILL.md")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = filepath.Join(remote, "util-skill", "SKILL.md")
	}
	write(t, path, original+"\nnew release\n")
	commit, tree = commitAll(t, remote)
	run("fixture-update-001", gapManageInput{Operation: "update", PackageID: "demo"})
	if !strings.Contains(readString(t, dst), "new release") {
		t.Fatal("update did not install new content")
	}
	run("fixture-sync-00001", gapManageInput{Operation: "sync", Only: []string{"demo"}})
	locks, err := readLock(userConfigDir(a.Project.Home))
	if err != nil || locks.Components["demo"].Commit != commit {
		t.Fatal(locks, err)
	}
	if _, err := os.Stat(filepath.Join(a.Project.Home, ".claude", "skills", "util-skill")); !os.IsNotExist(err) {
		t.Fatal("project add installed a global copy")
	}
}
