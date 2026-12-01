package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerInventoryHealth(t *testing.T) {
	a, _ := mcpReadFixture(t)
	p := a.Project
	write(t, userConfigFile(p.Home), "[components.demo]\nrepo = \"https://example.org/team/demo\"\nref = \"master\"\n[components.other]\nrepo = \"github.com/example/other\"\nref = \"master\"\n")
	write(t, projectConfigFile(p.Root), "[components.demo]\nref = \"next\"\n")
	hash := strings.Repeat("a", 40)
	if e := writeLock(userConfigDir(p.Home), lockFile{Components: map[string]lockEntryM1{"demo": {Ref: "next", Commit: hash, Tree: hash}}}); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"list", "status"} {
		result, e := a.inventory(t.Context(), name)
		if e != nil {
			t.Error(name, e)
			continue
		}
		b, _ := json.Marshal(result)
		var v struct {
			Packages []struct{ Repo, Store, Ref string }
		}
		if e = json.Unmarshal(b, &v); e != nil || len(v.Packages) != 2 {
			t.Fatal(e, string(b))
		}
		first := v.Packages[0]
		if first.Repo != "example.org" || name == "status" && (first.Ref != "next" || first.Store != "missing" || v.Packages[1].Store != "unpinned") || name == "list" && first.Ref != "master" {
			t.Error(name, string(b))
		}
	}
}

func TestMCPServerIgnoredPublicationMetadata(t *testing.T) {
	a, _ := mcpReadFixture(t)
	src := a.Project.Source
	write(t, filepath.Join(src, ".gitignore"), ".DS_Store\n")
	head, _ := commitAll(t, src)
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", head}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, e := gapGit(t.Context(), src, args...); e != nil {
			t.Fatal(e)
		}
	}
	write(t, filepath.Join(src, "global", ".DS_Store"), "metadata")
	if !a.Project.publishable(t.Context(), map[string][]byte{}) {
		t.Fatal("ignored non-input blocked sync")
	}
}

func TestMCPServerDanglingInternalLink(t *testing.T) {
	a, _ := mcpReadFixture(t)
	dir := a.Project.Root
	if e := os.Symlink("./optional", filepath.Join(dir, "alias")); e != nil {
		t.Fatal(e)
	}
	_, tree := commitAll(t, dir)
	if st, e := gapStoreCheck(t.Context(), dir, tree); e != nil || st != storeOK {
		t.Fatal(st, e)
	}
}

func TestMCPServerUnreadableStoreRetainsInventory(t *testing.T) {
	a, _ := mcpReadFixture(t)
	p := a.Project
	h := strings.Repeat("a", 40)
	write(t, userConfigFile(p.Home), "[components.demo]\nrepo = \"github.com/example/demo\"\nref = \"next\"\n")
	if e := writeLock(userConfigDir(p.Home), lockFile{Components: map[string]lockEntryM1{"demo": {Commit: h, Tree: h, Ref: "next"}}}); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(filepath.Join(storePath(p.Home, "demo", h), ".git"), 0700); e != nil {
		t.Fatal(e)
	}
	data, e := a.inventory(t.Context(), "status")
	if e != nil {
		t.Fatal(e)
	}
	rows := data.(gapFields)["packages"].([]gapPackageRow)
	if len(rows) != 1 || rows[0].Store != storeChanged {
		t.Fatal(rows)
	}
}

func TestMCPServerCompletedDestinationIsAPostcondition(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := gapMutationPlan{}
	c := gapChanges{plan: &p, scratch: base, targets: map[string]bool{}}
	dest := filepath.Join(a.Project.Root, "demo")
	if e := c.file(t.Context(), "publish", a.Project.Root, dest, "desired", true); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Steps[0].Apply(t.Context()); e != nil {
		t.Fatal(e)
	}
	write(t, dest, "new revision")
	for _, check := range p.Preconditions {
		if check(t.Context()) != nil {
			return
		}
	}
	t.Fatal("completed destination is not checked")
}

func TestMCPServerReceiptIdentityAndCapacity(t *testing.T) {
	a, _ := mcpReadFixture(t)
	calls := 0
	for _, id := range []string{"request-acceptance-a", "REQUEST-acceptance-a"} {
		r := executeGapMutation(t.Context(), gapMutationRequest{Home: a.Project.Home, ID: id, Operation: "sync", Allowed: true, Confirm: true}, func(context.Context) (gapMutationPlan, error) {
			calls++
			p := gapMutationPlan{Expected: "d", Digest: func() (string, error) { return "d", nil }}
			for i := 0; i < 128; i++ {
				p.Steps = append(p.Steps, gapMutationStep{fmt.Sprint(i), func(context.Context) (bool, error) { return false, nil }})
			}
			return p, nil
		})
		if r.State != "committed" {
			t.Error(r.Code)
		}
	}
	if calls != 2 {
		t.Error(calls)
	}
}

func TestMCPServerLargeHarnessPolicyIsUnreadable(t *testing.T) {
	a, _ := mcpReadFixture(t)
	write(t, filepath.Join(a.Project.Home, ".claude", "rules", "global-agent-policy.md"), strings.Repeat("a", (2<<20)+1))
	data, e := a.inventory(t.Context(), "status")
	if e != nil {
		t.Fatal(e)
	}
	rows := data.(gapFields)["harnesses"].([]gapFields)
	for _, row := range rows {
		if row["name"] == "claude" && row["state"] == policyUnread {
			return
		}
	}
	t.Fatal(rows)
}

func TestMCPServerFirstCatalogAddPreservesAllSkills(t *testing.T) {
	a, _ := mcpReadFixture(t)
	project := projectConfigFile(a.Project.Root)
	write(t, project, "[components.demo]\nload = \"project\"\n[components.demo.skills.other]\nload = \"off\"\n")
	a.fetch = func(_ context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		writeUtilityRepo(t, dir, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\", \"other\"]\n")
		write(t, filepath.Join(dir, "skills", "other", "SKILL.md"), "---\nname: other\ndescription: fixture\n---\n")
		commit, tree := commitAll(t, dir)
		return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, nil
	}
	in := gapManageInput{Operation: "add", PackageID: "demo", Skills: []string{"util-skill"}, Agents: []string{"claude-code"}, Copy: true}
	r := executeGapMutation(t.Context(), gapMutationRequest{Home: a.Project.Home, Project: a.Project.Root, Profile: a.Project.Profile, Operation: "add", ID: "first-catalog-add-01", Allowed: true, Confirm: true}, func(ctx context.Context) (gapMutationPlan, error) {
		plan, err := a.manage(ctx, in, false)
		if err != nil {
			t.Logf("add preflight: %v", err)
		}
		return plan, err
	})
	if r.State != "committed" {
		t.Fatal(r)
	}
	cc, ok, err := readComponentConfig(readString(t, project), "demo")
	if err != nil || !ok || cc.Names != nil || cc.Skills["other"]["load"] != "off" {
		t.Fatalf("saved selection = %+v, error = %v", cc, err)
	}
	if _, err := os.Stat(filepath.Join(a.Project.Root, ".claude", "skills", "util-skill", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
}

func TestMCPServerProjectAddKeepsRegistrationAndAlias(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := a.Project
	write(t, userConfigFile(p.Home), "[components.demo]\npin = true\n")
	write(t, projectConfigFile(p.Root), "[components.demo]\nload = \"project\"\nnames = [\"alias\"]\n[components.demo.skills.alias]\nfrom = \"util-skill\"\n")
	plan := gapMutationPlan{}
	c := gapChanges{plan: &plan, scratch: base, targets: map[string]bool{}}
	if e := c.projectAdd(t.Context(), p, component{ID: "demo", Repo: "github.com/example/demo", Ref: "HEAD"}, gapManageInput{Skills: []string{"alias"}, Agents: []string{"claude-code"}}, []string{"util-skill"}); e != nil {
		t.Fatal(e)
	}
	for _, s := range plan.Steps {
		if _, e := s.Apply(t.Context()); e != nil {
			t.Fatal(e)
		}
	}
	user, _, e := readComponentConfig(readString(t, userConfigFile(p.Home)), "demo")
	if e != nil || user.Repo != "github.com/example/demo" || user.Ref != "HEAD" {
		t.Error(user, e)
	}
	proj, _, e := readComponentConfig(readString(t, projectConfigFile(p.Root)), "demo")
	if e != nil || proj.From["alias"] != "util-skill" {
		t.Error(proj, e)
	}
}
