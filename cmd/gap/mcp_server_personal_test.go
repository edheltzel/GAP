package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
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
	before := mcpFixtureTree(t, base)
	if r := run(); r.Mutated || r.Code != codeInteraction || !reflect.DeepEqual(before, mcpFixtureTree(t, base)) {
		t.Fatalf("MCP apply recorded a new personal source itself: %+v", r)
	}
	if err := recordPersonalSource(map[string]string{}, publishedPath(a.Project.Home), personalPolicy{dir: filepath.Join(userConfigDir(a.Project.Home), "policy")}); err != nil {
		t.Fatal(err)
	}
	req.ID = "policy-2234567893"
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
	before = mcpFixtureTree(t, base)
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

// A package-only MCP sync never publishes over a personal command, active or recorded.
func TestMCPServerPackageCommandRefusesPersonalName(t *testing.T) {
	for _, kind := range []string{"active", "recorded"} {
		t.Run(kind, func(t *testing.T) {
			a, base := mcpReadFixture(t)
			p := a.Project
			write(t, filepath.Join(p.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
			remote := filepath.Join(base, "remote")
			writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\ncommands = [\"commands/util-cmd.md\"]\n")
			commit, tree := commitAll(t, remote)
			pin := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
			if err := writeLock(p.Source, lockFile{Components: map[string]lockEntryM1{"demo": pin}}); err != nil {
				t.Fatal(err)
			}
			head, _ := commitAll(t, p.Source)
			for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", head}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
				if _, err := gapGit(t.Context(), p.Source, args...); err != nil {
					t.Fatal(err)
				}
			}
			a.fetch = func(ctx context.Context, dir string, _ component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
				return pin, os.CopyFS(dir, os.DirFS(remote))
			}
			if kind == "active" {
				write(t, filepath.Join(userConfigDir(p.Home), "policy", "AGENTS.md"), "## Mine\n")
				write(t, filepath.Join(userConfigDir(p.Home), "policy", "commands", "util-cmd.md"), "mine\n")
			} else {
				dest := commandDests(p.Home, "util-cmd.md")[0]
				write(t, dest, "mine\n")
				if err := writeLedger(publishedPath(p.Home), map[string]string{dest: digest("mine\n"), ledgerPersonalCommand + dest: digest("mine\n")}); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := a.manage(t.Context(), gapManageInput{Operation: "sync", Only: []string{"demo"}}, false)
			if plan.Cleanup != nil {
				defer plan.Cleanup()
			}
			if err == nil || !strings.Contains(err.Error(), "personal command") {
				t.Fatalf("a package command over a %s personal command: %v", kind, err)
			}
		})
	}
}

// mcpPackageCommandFixture registers a package shipping commands/util-cmd.md and returns the app and plan input.
func mcpPackageCommandFixture(t *testing.T) (*gapReadApp, gapManageInput) {
	t.Helper()
	a, base := mcpReadFixture(t)
	p := a.Project
	write(t, filepath.Join(p.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\ncommands = [\"commands/util-cmd.md\"]\n")
	commit, tree := commitAll(t, remote)
	pin := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
	if err := writeLock(p.Source, lockFile{Components: map[string]lockEntryM1{"demo": pin}}); err != nil {
		t.Fatal(err)
	}
	head, _ := commitAll(t, p.Source)
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", head}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, err := gapGit(t.Context(), p.Source, args...); err != nil {
			t.Fatal(err)
		}
	}
	a.fetch = func(ctx context.Context, dir string, _ component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		return pin, os.CopyFS(dir, os.DirFS(remote))
	}
	return a, gapManageInput{Operation: "sync", Only: []string{"demo"}}
}

// The personal-name check compares names the way command destinations do, so Util-cmd.md and util-cmd.md
// collide where the destination folders ignore case.
func TestMCPServerPackageCommandRefusesPersonalNameByDestinationKey(t *testing.T) {
	a, in := mcpPackageCommandFixture(t)
	p := a.Project
	if commandNameKey(p.Home)("Util-cmd.md") != commandNameKey(p.Home)("util-cmd.md") {
		t.Skip("command destinations here are case-sensitive")
	}
	write(t, filepath.Join(userConfigDir(p.Home), "policy", "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(userConfigDir(p.Home), "policy", "commands", "Util-cmd.md"), "mine\n")
	plan, err := a.manage(t.Context(), in, false)
	if plan.Cleanup != nil {
		defer plan.Cleanup()
	}
	if err == nil || !strings.Contains(err.Error(), "personal command") {
		t.Fatalf("a package command over a personal command in another case: %v", err)
	}
}

// The package preflight reads only command names, so a special file among the core commands cannot hang it.
func TestMCPServerPackagePreflightReadsNoCoreCommand(t *testing.T) {
	a, _ := mcpPackageCommandFixture(t)
	in := gapManageInput{Operation: "update", PackageID: "demo"}
	fifo := filepath.Join(a.Project.Source, "global", "commands", "other.md")
	if err := os.MkdirAll(filepath.Dir(fifo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	var err error
	go func() {
		var plan gapMutationPlan
		plan, err = a.manage(t.Context(), in, false)
		if plan.Cleanup != nil {
			plan.Cleanup()
		}
		close(done)
	}()
	select {
	case <-done:
		t.Logf("plan error: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("the package preflight blocked reading a core command")
	}
}
