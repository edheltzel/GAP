package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPServerPolicyIncludesPersonalFragment(t *testing.T) {
	a, base := mcpReadFixture(t)
	commit, _ := commitAll(t, a.Project.Source)
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", commit}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, e := gapGit(t.Context(), a.Project.Source, args...); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("CODEX_HOME", filepath.Join(a.Project.Home, ".codex"))
	write(t, filepath.Join(userConfigDir(a.Project.Home), "policy", "AGENTS.md"), "## Mine\n")
	in := gapManageInput{Operation: "sync", Only: []string{"policy"}}
	req := gapMutationRequest{Home: a.Project.Home, Source: a.Project.Source, Project: a.Project.Root, Profile: a.Project.Profile, Operation: "sync", ID: "policy-2234567890", Allowed: true, Confirm: true}
	run := func() gapMutationReceipt {
		return executeGapMutation(t.Context(), req, func(ctx context.Context) (gapMutationPlan, error) { return a.manage(ctx, in, false) })
	}
	if r := run(); !r.Mutated || r.State != "committed" {
		t.Fatal(r)
	}
	p, err := resolvePersonal(a.Project.Home, a.Project.Source, false)
	if err != nil {
		t.Fatal(err)
	}
	want, err := effectivePolicy(policyInput{read: repoReader(a.Project.Source), docs: filepath.Join(a.Project.Source, "global", "docs", "agents"), personal: p})
	if err != nil {
		t.Fatal(err)
	}
	got := readString(t, filepath.Join(a.Project.Home, ".claude", "rules", "global-agent-policy.md"))
	if got != marked(want.body) || !strings.Contains(got, "<!-- gap:personal:begin") {
		t.Fatalf("MCP apply published %q, want the effectivePolicy body %q", got, want.body)
	}
	if remembered, err := rememberedPersonal(a.Project.Home); err != nil || remembered != filepath.Join(userConfigDir(a.Project.Home), "policy") {
		t.Fatalf("MCP apply did not remember the personal source: %q %v", remembered, err)
	}
	write(t, filepath.Join(userConfigDir(a.Project.Home), "policy", "commands", "mine.md"), "mine\n")
	req.ID = "policy-2234567891"
	before := mcpFixtureTree(t, base)
	if r := run(); r.Mutated || r.Code != codeInteraction || !reflect.DeepEqual(before, mcpFixtureTree(t, base)) {
		t.Fatalf("personal command through MCP: %+v", r)
	}
	write(t, userConfigFile(a.Project.Home), "[policy]\noverlay = false\n")
	ledger, err := readLedger(publishedPath(a.Project.Home))
	if err != nil {
		t.Fatal(err)
	}
	dest := commandDests(a.Project.Home, "mine.md")[0]
	ledger[ledgerPersonalCommand+dest] = digest("mine\n")
	if err := writeLedger(publishedPath(a.Project.Home), ledger); err != nil {
		t.Fatal(err)
	}
	req.ID = "policy-2234567892"
	before = mcpFixtureTree(t, base)
	if r := run(); r.Mutated || r.Code != codeInteraction || !reflect.DeepEqual(before, mcpFixtureTree(t, base)) {
		t.Fatalf("an opt-out with published personal commands through MCP: %+v", r)
	}
}
