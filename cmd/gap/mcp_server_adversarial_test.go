package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPServerAddRefusesNewInstaller(t *testing.T) {
	a, _ := mcpReadFixture(t)
	a.fetch = func(ctx context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		writeUtilityRepo(t, dir, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n[hooks]\ninstall = \"fixture-installer\"\n")
		commit, tree := commitAll(t, dir)
		return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, nil
	}
	before := mcpFixtureTree(t, a.Project.Home)
	project := mcpFixtureTree(t, a.Project.Root)
	in := gapManageInput{Operation: "add", PackageID: "demo", Agents: []string{"claude-code"}, Skills: []string{"util-skill"}, RunHooks: true}
	r := executeGapMutation(t.Context(), gapMutationRequest{Home: a.Project.Home, Project: a.Project.Root, Profile: a.Project.Profile, Operation: "add", ID: "candidate-12345678", Allowed: true, Confirm: true}, func(ctx context.Context) (gapMutationPlan, error) { return a.manage(ctx, in, true) })
	if r.Code != codeUntrusted || r.Message != "demo: hook approval not available in M2" || r.Mutated || !reflect.DeepEqual(before, mcpFixtureTree(t, a.Project.Home)) || !reflect.DeepEqual(project, mcpFixtureTree(t, a.Project.Root)) {
		t.Fatal(r)
	}
}

func TestMCPServerOutputCap(t *testing.T) {
	_, schema, e := gapToolSchemas("search")
	if e != nil {
		t.Fatal(e)
	}
	matches := []gapCatalogMatch{}
	for i := 0; i < 500; i++ {
		matches = append(matches, gapCatalogMatch{ID: fmt.Sprintf("skill%d", i), Description: strings.Repeat("界", 2000), Tags: []string{}, Add: "gap add"})
	}
	r := gapMutationReceipt{State: "none", Completed: []string{}, Remaining: []string{}}
	res, e := gapToolResult("gap_search", "test", gapReadSearch{Matches: matches}, r, schema)
	if e != nil || !res.IsError {
		t.Fatal(e, res.IsError)
	}
	b, e := json.Marshal(res.StructuredContent)
	if e != nil || len(b) > 2<<20 || !strings.Contains(string(b), "INCOMPLETE") {
		t.Fatal(e, len(b))
	}
}

func TestMCPServerPolicyRefusesChangedSelection(t *testing.T) {
	a, base := mcpReadFixture(t)
	write(t, filepath.Join(a.Project.Source, "global", "commands", "guide.md"), "fixture guide\n")
	commit, _ := commitAll(t, a.Project.Source)
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", commit}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, e := gapGit(t.Context(), a.Project.Source, args...); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("CODEX_HOME", filepath.Join(a.Project.Home, ".codex"))
	in := gapManageInput{Operation: "sync", Only: []string{"policy"}}
	req := gapMutationRequest{Home: a.Project.Home, Source: a.Project.Source, Project: a.Project.Root, Profile: a.Project.Profile, Operation: "sync", ID: "policy-1234567890", Allowed: true, Confirm: true}
	run := func() gapMutationReceipt {
		return executeGapMutation(t.Context(), req, func(ctx context.Context) (gapMutationPlan, error) { return a.manage(ctx, in, false) })
	}
	r := run()
	if !r.Mutated || r.State != "committed" {
		t.Fatal(r)
	}
	req.ID = "policy-1234567891"
	write(t, filepath.Join(a.Project.Home, ".pi", "agent", "prompts", "guide.md"), "foreign")
	before := mcpFixtureTree(t, base)
	r = run()
	if r.Mutated || r.Code != codeInteraction || !reflect.DeepEqual(before, mcpFixtureTree(t, base)) {
		t.Fatal(r)
	}
}
