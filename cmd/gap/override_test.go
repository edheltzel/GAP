package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOverrideDisablesComponent(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	d := distro{Components: map[string]component{
		"echo":      {ID: "echo", Ref: "v0.13.0"},
		"do-skills": {ID: "do-skills", Ref: "master", Skills: []string{"do-astro"}, SkillSet: map[string]skillSpec{"do-astro": {Load: "project"}}},
	}}
	write(t, filepath.Join(home, ".config", "gap", "gap.toml"), "[components.echo]\nenabled = false\n")
	got, err := applyOverrides(d, home, repo, repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := got.Components["echo"]; kept {
		t.Fatal("a user override did not disable echo")
	}
	if got.Components["do-skills"].Ref != "master" {
		t.Fatal("an override changed a component it does not name")
	}
}

func TestOverrideColor(t *testing.T) {
	d := distro{Components: map[string]component{"echo": {ID: "echo", Color: "#111111"}}}
	for _, c := range []struct{ value, want, err string }{
		{`"#ff79c6"`, "#FF79C6", ""},
		{`"ff79c6"`, "", "color must be a hex string"},
		{`"#f7c"`, "", "color must be a hex string"},
		{`"#GG79C6"`, "", "color must be a hex string"},
		{`true`, "", "color must be a hex string"},
	} {
		home, repo := t.TempDir(), t.TempDir()
		write(t, filepath.Join(home, ".config", "gap", "gap.toml"), "[components.echo]\ncolor = "+c.value+"\n")
		got, err := applyOverrides(d, home, repo, repo, "")
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("color = %s: err %v, want %q", c.value, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got.Components["echo"].Color != c.want {
			t.Fatalf("color = %s: got %q, want %q", c.value, got.Components["echo"].Color, c.want)
		}
	}
	if c, err := parseComponent("echo", map[string]any{"repo": "github.com/a/b", "ref": "v1", "color": "#5fd7a7"}); err != nil || c.Color != "#5FD7A7" {
		t.Fatalf("gap.toml color: %q, %v", c.Color, err)
	}
}

func TestProjectOverrideWinsOverUser(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	d := distro{Components: map[string]component{
		"do-skills": {ID: "do-skills", Skills: []string{"do-astro"}, SkillSet: map[string]skillSpec{"do-astro": {Load: "project"}}},
	}}
	write(t, filepath.Join(home, ".config", "gap", "gap.toml"), "[components.do-skills.skills.do-astro]\nload = \"off\"\n")
	write(t, filepath.Join(repo, ".gap", "gap.toml"), "[components.do-skills.skills.do-astro]\nload = \"always\"\n")
	got, err := applyOverrides(d, home, repo, repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Components["do-skills"].SkillSet["do-astro"].Load != "always" {
		t.Fatalf("project override lost: %q", got.Components["do-skills"].SkillSet["do-astro"].Load)
	}
}

func TestCrewProfileDropsMachineComponents(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "profiles", "crew.toml"), "[components.recall]\nenabled = false\n[components.echo]\nenabled = false\n")
	d := distro{Components: map[string]component{
		"recall":    {ID: "recall"},
		"echo":      {ID: "echo"},
		"do-skills": {ID: "do-skills"},
	}}
	got, err := applyOverrides(d, t.TempDir(), repo, repo, "crew")
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := got.Components["recall"]; kept {
		t.Fatal("the crew profile kept recall")
	}
	if _, kept := got.Components["echo"]; kept {
		t.Fatal("the crew profile kept echo")
	}
	if _, kept := got.Components["do-skills"]; !kept {
		t.Fatal("the crew profile dropped do-skills")
	}
}

func TestUserComponent(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	repo := t.TempDir()
	project := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n")
	userToml := filepath.Join(home, ".config", "gap", "gap.toml")
	write(t, userToml, "[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\n")
	if _, err := loadTestComponents(repo, home, project); err == nil || !strings.Contains(err.Error(), "gap update util") {
		t.Fatalf("missing user pin: %v", err)
	}
	if err := writeLock(userConfigDir(home), lockFile{Components: map[string]lockEntryM1{"util": {Ref: "master", Commit: commit, Tree: tree}}}); err != nil {
		t.Fatal(err)
	}
	entries, err := loadTestComponents(repo, home, project)
	if err != nil || len(entries) != 1 || entries[0].Skills[0] != "util-skill" {
		t.Fatalf("user component: %+v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "gap.lock")); !os.IsNotExist(err) {
		t.Fatalf("distro lock written: %v", err)
	}

	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"util-skill\"]\n")
	if _, err := loadTestComponents(repo, home, project); err == nil || !strings.Contains(err.Error(), "already a default package") {
		t.Fatalf("collision: %v", err)
	}
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n")
	write(t, filepath.Join(project, ".gap", "gap.toml"), "[components.other]\nrepo = \""+remote+"\"\nref = \"master\"\n")
	if _, err := loadTestComponents(repo, home, project); err == nil || !strings.Contains(err.Error(), "only ~/.config/gap/gap.toml") {
		t.Fatalf("project add: %v", err)
	}
}

func TestEmptySkillTableIsNoOverride(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home, repo, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	remote := filepath.Join(t.TempDir(), "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\n")
	write(t, filepath.Join(repo, "gap.lock"), "schema = \"2\"\n\n[components.util]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	user := "[components.util.skills.util-skill]\n"
	write(t, userConfigFile(home), user)
	entries, err := loadTestComponents(repo, home, project)
	if err != nil || len(entries) != 1 || entries[0].Skills[0] != "util-skill" {
		t.Fatalf("empty user skill table: %+v %v", entries, err)
	}
	if got := effectiveOverrides(t, repo, home, project)["util"]; len(got) != 0 {
		t.Fatalf("empty user skill table listed as an override: %v", got)
	}
	write(t, projectConfigFile(project), user+"\n[components.util.skills.util-skill.when]\n")
	if _, err := loadTestComponents(repo, home, project); err != nil {
		t.Fatalf("empty project skill table: %v", err)
	}
	if got := effectiveOverrides(t, repo, home, project)["util"]; len(got) != 0 {
		t.Fatalf("empty project skill table listed as an override: %v", got)
	}
	write(t, projectConfigFile(project), "[components.util.skills.missing]\n")
	if _, err := loadTestComponents(repo, home, project); err != nil {
		t.Fatalf("empty unknown skill table: %v", err)
	}
	write(t, projectConfigFile(project), "[components.util.skills.missing]\nload = \"off\"\n")
	_, err = loadTestComponents(repo, home, project)
	if err == nil || !strings.Contains(err.Error(), projectConfigFile(project)) || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("unknown skill error = %v, want the project file and the skill name", err)
	}
}

func TestRestatedOverrideIsNotListed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home, repo, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	remote := filepath.Join(t.TempDir(), "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"util-skill\"]\n[components.util.skills.util-skill]\nload = \"always\"\n")
	write(t, filepath.Join(repo, "gap.lock"), "schema = \"2\"\n\n[components.util]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	write(t, userConfigFile(home), "[components.util]\nref = \"master\"\n[components.util.skills.util-skill]\nload = \"off\"\n")
	if _, err := loadTestComponents(repo, home, project); err != nil {
		t.Fatal(err)
	}
	if got := effectiveOverrides(t, repo, home, project)["util"]; len(got) != 1 || got[0] != userConfigFile(home) {
		t.Fatalf("a restated ref hid the load = \"off\" change: %v", got)
	}
	write(t, userConfigFile(home), "[components.util]\nref = \"master\"\n[components.util.skills.util-skill]\nload = \"always\"\n")
	if got := effectiveOverrides(t, repo, home, project)["util"]; len(got) != 0 {
		t.Fatalf("restated ref and load listed as overrides: %v", got)
	}
	write(t, userConfigFile(home), "[components.util]\nref = \"master\"\n[components.util.skills.util-skill]\nload = \"off\"\n[components.util.skills.other]\n")
	if got := effectiveOverrides(t, repo, home, project)["util"]; len(got) != 1 || got[0] != userConfigFile(home) {
		t.Fatalf("a matching ref dropped the file that changed a skill: %v", got)
	}
	write(t, userConfigFile(home), "[components.util]\nref = \"other\"\n")
	if _, err := loadTestComponents(repo, home, project); err == nil || !strings.Contains(err.Error(), "requests ref other") {
		t.Fatalf("a different ref must still stop the command: %v", err)
	}
}

func effectiveOverrides(t *testing.T, repo, home, project string) map[string][]string {
	t.Helper()
	d, _, err := effectivePins(repo, home, project, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for id, c := range d.Components {
		got[id] = c.Overrides
	}
	return got
}

func TestNoOverrideChangesNothing(t *testing.T) {
	d := distro{Components: map[string]component{"echo": {ID: "echo", Ref: "v0.13.0"}}}
	got, err := applyOverrides(d, t.TempDir(), t.TempDir(), t.TempDir(), "")
	if err != nil || len(got.Components) != 1 {
		t.Fatalf("missing overrides must leave the distro: %+v %v", got, err)
	}
}

func TestSkillTableKeepsExplicitEmptyWhenFiles(t *testing.T) {
	set, err := skillSettings(map[string]any{"skills": map[string]any{"util-skill": map[string]any{"when": map[string]any{"files": []string{}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if spec, ok := set["util-skill"]; !ok || spec.WhenFiles == nil {
		t.Fatalf("explicit empty when.files dropped: %+v", set)
	}
}

func TestProjectNamesErrorNamesFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home, repo, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	remote := filepath.Join(t.TempDir(), "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	pin := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
	if _, err := ensureStore(home, component{ID: "util", Repo: remote, Ref: "master"}, pin); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n")
	write(t, userConfigFile(home), "[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\nload = \"project\"\n")
	if err := writeLock(userConfigDir(home), lockFile{Components: map[string]lockEntryM1{"util": pin}}); err != nil {
		t.Fatal(err)
	}
	alias := "[components.util]\nload = \"project\"\nnames = [\"alias\"]\n[components.util.skills.alias]\nfrom = \"missing\"\n"
	for _, tc := range []struct{ text, profile string }{
		{"[components.util]\nload = \"project\"\nnames = [\"missing\"]\n", "[components.util.skills.missing]\nload = \"off\"\n"},
		{alias, "[components.util.skills.alias]\nload = \"off\"\n"},
		{alias, "[components.util]\nnames = [\"alias\"]\n"},
		{"[components.util]\nload = \"project\"\n[components.util.skills.util-skill]\nfrom = \"missing\"\n", ""},
	} {
		text := tc.text
		write(t, projectConfigFile(project), text)
		write(t, filepath.Join(repo, "profiles", "late.toml"), tc.profile)
		_, _, err := effectivePins(repo, home, project, "")
		if err == nil || !strings.Contains(err.Error(), projectConfigFile(project)) {
			t.Fatalf("%q: error = %v, want %s", text, err, projectConfigFile(project))
		}
		_, _, err = effectivePins(repo, home, project, "late")
		if err == nil || !strings.Contains(err.Error(), projectConfigFile(project)) {
			t.Fatalf("%q: error = %v, want %s", text, err, projectConfigFile(project))
		}
	}
}

func TestUserLockRefErrorNamesFile(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	addedUtility(t, e, addGlobalArgs(e.remote, "--id", "util"))
	write(t, projectConfigFile(e.project), "[components.util]\nref = \"beta\"\n")
	_, _, err := effectivePins(e.repo, e.home, e.project, "")
	if err == nil || !strings.Contains(err.Error(), projectConfigFile(e.project)) {
		t.Fatalf("error = %v, want %s", err, projectConfigFile(e.project))
	}
}

func TestRefOverrideComparesWithTheLayerBelow(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "v1")
	user, project := userConfigFile(f.home), projectConfigFile(f.project)
	ref := func(r string) string {
		if r == "" {
			return ""
		}
		return "[components.util]\nref = \"" + r + "\"\n"
	}
	for _, tc := range []struct {
		user, project string
		want          []string
	}{
		{"master", "v2", []string{project}},
		{"v2", "master", []string{user, project}},
		{"v2", "v2", []string{user}},
		{"master", "master", nil},
		{"", "master", nil},
		{"", "v1", []string{project}},
	} {
		write(t, user, ref(tc.user))
		write(t, project, ref(tc.project))
		env, text, code := agentRun(t, rootCmd(), "list", "--format=json")
		if code != 0 {
			t.Fatalf("gap list exit %d for user %q project %q: %+v", code, tc.user, tc.project, env)
		}
		if got := listedOverrides(t, "CLI", text); !reflect.DeepEqual(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Fatalf("gap list overrides for user %q project %q = %v, want %v", tc.user, tc.project, got, tc.want)
		}
		failed, wire := f.mcpList(t)
		if failed {
			t.Fatalf("gap_list: %s", wire)
		}
		if got := listedOverrides(t, "MCP", wire); !reflect.DeepEqual(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Fatalf("gap_list overrides for user %q project %q = %v, want %v", tc.user, tc.project, got, tc.want)
		}
	}
}
