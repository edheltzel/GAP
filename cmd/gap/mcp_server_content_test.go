package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerReadBudgetCountsExpandedSymlinks(t *testing.T) {
	a, _ := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Root, "skill")
	write(t, filepath.Join(dir, "shared", "doc.txt"), "12345678")
	if e := os.Symlink("shared", filepath.Join(dir, "copy")); e != nil {
		t.Fatal(e)
	}
	b := &gapRenderBudget{ctx: t.Context(), bytes: 8, entries: 10}
	out := filepath.Join(t.TempDir(), "out")
	if e := renderSkill(dir, out, renderOpts{Quiet: true, budget: b}); e == nil {
		t.Fatal("expanded content escaped byte limit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.ctx = ctx
	if e := renderSkill(dir, out, renderOpts{Quiet: true, budget: b}); e == nil {
		t.Fatal("render ignored cancellation")
	}
}

func TestMCPServerPinnedPolicyCapture(t *testing.T) {
	a, _ := mcpReadFixture(t)
	src := filepath.Join(a.Project.Source, "global", "AGENTS.md")
	head, _ := commitAll(t, a.Project.Source)
	for _, v := range [][]string{{"update-ref", "refs/remotes/origin/master", head}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, e := gapGit(t.Context(), a.Project.Source, v...); e != nil {
			t.Fatal(e)
		}
	}
	captured := map[string][]byte{}
	if !a.Project.publishable(t.Context(), captured) {
		t.Fatal("clean fixture rejected")
	}
	write(t, src, "changed after gate")
	if string(captured["global/AGENTS.md"]) != "fixture" || a.Project.publishable(t.Context(), map[string][]byte{}) {
		t.Fatal("unapproved policy entered capture")
	}
}

func TestMCPServerLegacyOwnership(t *testing.T) {
	a, _ := mcpReadFixture(t)
	for _, rec := range []stateEntry{{Skills: []string{"x"}}, {ProjectSkills: map[string][]string{a.Project.Home: {"x"}}}, {Dests: map[string]map[string][]string{a.Project.Root: {"other": {filepath.Join(a.Project.Home, ".agents", "skills", "x")}}}}} {
		if !gapLegacyOwner(rec, a.Project.Home, filepath.Join(a.Project.Home, ".agents", "skills", "x")) {
			t.Fatal("legacy owner not detected")
		}
	}
}
