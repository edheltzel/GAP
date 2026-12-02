package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMCPServerManageSelectsOnlyRequestedTargets(t *testing.T) {
	a, base := mcpReadFixture(t)
	src := a.Project.Source
	write(t, filepath.Join(src, "gap.toml"), `schema = "2"
[components.first]
repo = "github.com/example/first"
ref = "master"
[components.second]
repo = "github.com/example/second"
ref = "master"
`)
	write(t, projectConfigFile(a.Project.Root), "[components.second]\nenabled = false\n")
	before := mcpFixtureTree(t, base)
	for _, tc := range []struct {
		op   string
		only []string
		pkg  string
		ok   bool
	}{{"sync", nil, "", false}, {"sync", []string{}, "", false}, {"sync", []string{"first"}, "", true}, {"sync", []string{"policy", "first"}, "", true}, {"sync", []string{"first", "first"}, "", false}, {"sync", []string{"first", "missing"}, "", false}, {"sync", []string{"second"}, "", false}, {"sync", []string{"manifest"}, "", false}, {"restore", nil, "first", true}, {"update", nil, "second", false}, {"update", nil, "", false}, {"add", nil, "demo", true}, {"add", nil, "https://example.invalid/demo", false}} {
		in := gapManageInput{Operation: tc.op, Only: tc.only, PackageID: tc.pkg}
		if tc.op == "add" {
			in.Skills = []string{"demo"}
			in.Agents = []string{"claude-code"}
		}
		target, err := a.selectManage(t.Context(), in)
		if (err == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, err)
		}
		if err == nil && in.Operation == "sync" && !slices.Equal(target.IDs, tc.only) {
			t.Fatal("selection broadened", target)
		}
	}
	if n := len(mcpFixtureTree(t, base)); n != len(before) {
		t.Fatal("preflight wrote")
	}
	for _, v := range []string{"../outside", "-flag", "shell;test", "a\\b", strings.Repeat("x", 129)} {
		_, err := a.selectManage(t.Context(), gapManageInput{Operation: "add", PackageID: "demo", Skills: []string{v}, Agents: []string{"claude"}})
		if err == nil {
			t.Fatal("unsafe skill name")
		}
	}
	if _, err := os.Stat(filepath.Join(a.Project.Home, ".gap", "state.json")); !os.IsNotExist(err) {
		t.Fatal("unexpected ledger")
	}
}
