package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func mcpReadFixture(t *testing.T) (*gapReadApp, string) {
	t.Helper()
	base := canonicalRoot(t.TempDir())
	home, source, project := filepath.Join(base, "home"), filepath.Join(base, "source"), filepath.Join(base, "project")
	for _, p := range []string{home, source, project} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Chdir(project)
	write(t, filepath.Join(source, "global", "AGENTS.md"), "fixture")
	write(t, filepath.Join(source, "catalog.toml"), "[utilities.demo]\nrepo = \"github.com/example/demo\"\ndescription = \"Fixture catalog package\"\ntags = [\"test\"]\n")
	prior := sourceRootFor
	sourceRootFor = source
	t.Cleanup(func() { sourceRootFor = prior })
	p, err := newGapProject(home, source, project, "")
	if err != nil {
		t.Fatal(err)
	}
	return &gapReadApp{Project: p, catalog: func(context.Context) ([]byte, error) { return os.ReadFile(filepath.Join(source, "catalog.toml")) }}, base
}

func mcpFixtureTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		files[path] = info.Mode().String()
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[path] += fmt.Sprintf("%x", sha256.Sum256(b))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestMCPServerReadParity(t *testing.T) {
	a, root := mcpReadFixture(t)
	for _, tc := range []struct {
		name  string
		args  []string
		field string
	}{{"source", []string{"source"}, "path"}, {"list", []string{"list"}, "packages"}, {"search", []string{"search", "--packages", "fixture"}, "matches"}, {"dashboard", []string{"axi"}, "source"}, {"describe", []string{"describe", "status"}, "purpose"}, {"status", []string{"status"}, "packages"}} {
		t.Run(tc.name, func(t *testing.T) {
			env, _, code := agentRun(t, rootCmd(), append(tc.args, "--format=json")...)
			if code != 0 {
				t.Fatalf("CLI: %+v", env)
			}
			var cli map[string]any
			b, _ := json.Marshal(env.Data)
			if err := json.Unmarshal(b, &cli); err != nil {
				t.Fatal(err)
			}
			before := mcpFixtureTree(t, root)
			result, err := a.read(t.Context(), tc.name, "status", "fixture")
			if err != nil {
				t.Fatal(err)
			}
			var out map[string]any
			b, _ = json.Marshal(result)
			if err = json.Unmarshal(b, &out); err != nil {
				t.Fatal(err)
			}
			if tc.name == "describe" {
				out = out["command"].(map[string]any)
			}
			if tc.name == "search" {
				for _, match := range out["matches"].([]any) {
					m := match.(map[string]any)
					var tags []string
					for _, tag := range m["tags"].([]any) {
						tags = append(tags, tag.(string))
					}
					m["tags"] = strings.Join(tags, ", ")
				}
			}
			if !reflect.DeepEqual(cli[tc.field], out[tc.field]) || out[tc.field] == nil {
				t.Errorf("%s CLI=%v MCP=%v", tc.field, cli[tc.field], out[tc.field])
			}
			if !reflect.DeepEqual(before, mcpFixtureTree(t, root)) {
				t.Fatal("read wrote to fixture")
			}
		})
	}
}

func TestListConfigProvenance(t *testing.T) {
	base := canonicalRoot(t.TempDir())
	home, source, project := filepath.Join(base, "home"), filepath.Join(base, "source"), filepath.Join(base, "project")
	for _, p := range []string{home, source, project} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Chdir(project)
	write(t, filepath.Join(source, "global", "AGENTS.md"), "fixture")
	write(t, filepath.Join(source, "gap.toml"), "schema = \"2\"\n\n[components.recall]\nrepo = \"github.com/example/recall\"\nref = \"master\"\n")
	write(t, filepath.Join(source, "profiles", "crew.toml"), "[components.recall]\nenabled = false\n\n[components.util]\nref = \"\"\nenabled = false\npin = false\n")
	write(t, userConfigFile(home), "[components.util]\nrepo = \"github.com/example/util\"\nref = \"master\"\n")
	write(t, projectConfigFile(project), "profile = \"crew\"\n\n[components.recall]\npin = false\n\n[components.util]\nenabled = false\npin = false\n")
	prior := sourceRootFor
	sourceRootFor = source
	t.Cleanup(func() { sourceRootFor = prior })
	want := map[string][]any{
		"recall": {filepath.Join(source, "gap.toml"), []any{filepath.Join(source, "profiles", "crew.toml")}},
		"util":   {userConfigFile(home), []any{projectConfigFile(project)}},
	}
	check := func(who string, data any) {
		t.Helper()
		var out struct {
			Packages []map[string]any `json:"packages"`
		}
		b, _ := json.Marshal(data)
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		got := map[string][]any{}
		for _, p := range out.Packages {
			got[p["id"].(string)] = []any{p["config"], p["overrides"]}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s provenance = %v, want %v", who, got, want)
		}
	}
	env, _, _ := agentRun(t, rootCmd(), "list", "--format=json")
	if env.Data == nil {
		t.Fatalf("CLI: %+v", env)
	}
	check("CLI", env.Data)
	p, err := newGapProject(home, source, project, "")
	if err != nil {
		t.Fatal(err)
	}
	a := &gapReadApp{Project: p}
	result, err := a.read(t.Context(), "list", "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("MCP", result)
}

func TestEmptySkillTableList(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := canonicalRoot(t.TempDir())
	home, source, project := filepath.Join(base, "home"), filepath.Join(base, "source"), filepath.Join(base, "project")
	for _, p := range []string{home, source, project} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Chdir(project)
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	if _, err := ensureStore(home, component{ID: "util", Repo: remote, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(source, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\n")
	write(t, filepath.Join(source, "gap.lock"), "schema = \"2\"\n\n[components.util]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	write(t, userConfigFile(home), "[components.util.skills.util-skill]\n")
	write(t, projectConfigFile(project), "[components.util.skills.util-skill]\nload = \"listed\"\n")
	prior := sourceRootFor
	sourceRootFor = source
	t.Cleanup(func() { sourceRootFor = prior })
	check := func(who string, data any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", who, err)
		}
		var out struct {
			Packages []map[string]any `json:"packages"`
		}
		b, _ := json.Marshal(data)
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Packages) != 1 || out.Packages[0]["id"] != "util" {
			t.Fatalf("%s packages = %v", who, out.Packages)
		}
		if got := out.Packages[0]["overrides"]; got != nil && len(got.([]any)) != 0 {
			t.Fatalf("%s listed an empty skill table as an override: %v", who, got)
		}
	}
	env, _, code := agentRun(t, rootCmd(), "list", "--format=json")
	if code != 0 {
		t.Fatalf("CLI exit %d: %+v", code, env)
	}
	check("CLI", env.Data, nil)
	p, err := newGapProject(home, source, project, "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := (&gapReadApp{Project: p}).read(t.Context(), "list", "", "")
	check("MCP", result, err)

	write(t, projectConfigFile(project), "[components.util.skills.missing]\nload = \"off\"\n")
	want := projectConfigFile(project)
	env, text, code := agentRun(t, rootCmd(), "list", "--format=json")
	if code == 0 || !strings.Contains(text, want) {
		t.Fatalf("gap list error = %s, want %s", text, want)
	}
	if _, err := (&gapReadApp{Project: p}).read(t.Context(), "list", "", ""); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("gap_list error = %v, want %s", err, want)
	}
}

func TestMCPServerReadsConcurrentAndFixed(t *testing.T) {
	a, _ := mcpReadFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			for _, name := range []string{"source", "list", "describe", "dashboard", "status", "search"} {
				if _, err := a.read(t.Context(), name, "status", "test"); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.read(ctx, "source", "", ""); err == nil {
		t.Fatal("ignored cancellation")
	}
	write(t, projectConfigFile(a.Project.Root), "profile = \"crew\"\n")
	if _, err := a.read(t.Context(), "status", "", ""); err == nil {
		t.Fatal("profile changed without restart")
	}
	for _, key := range []string{"sync", "remove", "sh", "../status", strings.Repeat("a", 129)} {
		if _, err := a.read(t.Context(), key, "", ""); err == nil {
			t.Fatal(key)
		}
	}
}

type listFixture struct {
	home, source, project, store string
	p                            gapProject
}

func newListFixture(t *testing.T, manifest, distroRef string) listFixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := canonicalRoot(t.TempDir())
	f := listFixture{home: filepath.Join(base, "home"), source: filepath.Join(base, "source"), project: filepath.Join(base, "project")}
	for _, p := range []string{f.home, f.source, f.project} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Chdir(f.project)
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, manifest)
	commit, tree := commitAll(t, remote)
	if _, err := ensureStore(f.home, component{ID: "util", Repo: remote, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree}); err != nil {
		t.Fatal(err)
	}
	f.store = storePath(f.home, "util", commit)
	write(t, filepath.Join(f.source, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \""+distroRef+"\"\n")
	write(t, filepath.Join(f.source, "gap.lock"), "schema = \"2\"\n\n[components.util]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	prior := sourceRootFor
	sourceRootFor = f.source
	t.Cleanup(func() { sourceRootFor = prior })
	var err error
	if f.p, err = newGapProject(f.home, f.source, f.project, ""); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f listFixture) mcpList(t *testing.T) (bool, string) {
	t.Helper()
	s, err := newGapMCPService(f.p, gapMCPServerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	in, out, err := gapToolSchemas("list")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.dispatch(t.Context(), "gap_list", []byte("{}"), in, out)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(r.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return r.IsError, string(b)
}

func listedOverrides(t *testing.T, who, wire string) []string {
	t.Helper()
	var out struct {
		Data struct {
			Packages []struct {
				ID        string   `json:"id"`
				Overrides []string `json:"overrides"`
			} `json:"packages"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(wire), &out); err != nil {
		t.Fatalf("%s: %v\n%s", who, err, wire)
	}
	if len(out.Data.Packages) != 1 || out.Data.Packages[0].ID != "util" {
		t.Fatalf("%s packages: %s", who, wire)
	}
	return out.Data.Packages[0].Overrides
}

func TestListHidesManifestEnvValue(t *testing.T) {
	const secret = "sk-live-SECRET123"
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n\n[mcp.srv]\ncommand = [\"run\"]\nenv = [\""+secret+"\"]\n", "master")
	_, text, code := agentRun(t, rootCmd(), "list", "--format=json")
	if code == 0 || strings.Contains(text, secret) || !strings.Contains(text, "mcp.srv.env") {
		t.Fatalf("gap list exit %d: %s", code, text)
	}
	failed, wire := f.mcpList(t)
	if !failed || strings.Contains(wire, secret) || !strings.Contains(wire, filepath.Join(f.store, utilityManifestName)) {
		t.Fatalf("gap_list error = %s", wire)
	}
}

func TestListDropsRefOnlyOverride(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "v1")
	user := userConfigFile(f.home)
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"[components.util]\nref = \"master\"\n", nil},
		{"[components.util]\nref = \"master\"\n[components.util.skills.util-skill]\nload = \"off\"\n", []string{user}},
	} {
		write(t, user, tc.text)
		if got := effectiveOverrides(t, f.source, f.home, f.project)["util"]; !reflect.DeepEqual(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Fatalf("effective overrides for %q = %v, want %v", tc.text, got, tc.want)
		}
		env, text, code := agentRun(t, rootCmd(), "list", "--format=json")
		if code != 0 {
			t.Fatalf("gap list exit %d: %+v", code, env)
		}
		if got := listedOverrides(t, "CLI", text); !reflect.DeepEqual(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Fatalf("gap list overrides for %q = %v, want %v", tc.text, got, tc.want)
		}
		failed, wire := f.mcpList(t)
		if failed {
			t.Fatalf("gap_list: %s", wire)
		}
		if got := listedOverrides(t, "MCP", wire); !reflect.DeepEqual(got, tc.want) && len(got)+len(tc.want) > 0 {
			t.Fatalf("gap_list overrides for %q = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestListLeavesSkillUnverifiedOnRefMismatch(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	write(t, projectConfigFile(f.project), "[components.util]\nref = \"v2\"\n[components.util.skills.new-skill]\nload = \"off\"\n")
	if _, text, code := agentRun(t, rootCmd(), "list", "--format=json"); code != 0 {
		t.Fatalf("gap list exit %d: %s", code, text)
	}
	if failed, wire := f.mcpList(t); failed {
		t.Fatalf("gap_list: %s", wire)
	}
}

func TestDisabledPackageKeepsCommandClaim(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\ncommands = [\"commands/util-cmd.md\"]\n", "master")
	write(t, userConfigFile(f.home), "[components.util]\nenabled = false\n")
	write(t, projectConfigFile(f.project), "[components.util.skills.gone]\nload = \"off\"\n")
	views, err := f.p.packageViews(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]component{"other": {ID: "other", Manifest: true, Commands: []string{"cmd/util-cmd.md"}}}
	for id, v := range views {
		selected[id] = v.component
	}
	err = checkCommandClaims(nil, distro{Components: selected}, stateFile{}, func(name string) string { return name })
	if err == nil || !strings.Contains(err.Error(), "util-cmd.md") {
		t.Fatalf("a disabled package's command claim = %v", err)
	}
	if failed, wire := f.mcpList(t); failed {
		t.Fatalf("gap_list: %s", wire)
	}
}

func TestListValidatesLockedManifestAfterPin(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "v1")
	write(t, userConfigFile(f.home), "[components.util.skills.nope]\nload = \"off\"\n")
	if _, text, code := agentRun(t, rootCmd(), "list", "--format=json"); code == 0 || !strings.Contains(text, "nope") {
		t.Fatalf("gap list exit %d: %s", code, text)
	}
	if failed, wire := f.mcpList(t); !failed || !strings.Contains(wire, "nope") {
		t.Fatalf("gap_list: %s", wire)
	}
}

func TestListAttributesExplicitRef(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "v1")
	project := projectConfigFile(f.project)
	for _, tc := range []struct{ user, project string }{
		{"", "[components.util]\nref = \"v1\"\n"},
		{"[components.util]\nref = \"v3\"\n", "[components.util]\nref = \"master\"\n"},
	} {
		write(t, userConfigFile(f.home), tc.user)
		write(t, project, tc.project)
		_, text, code := agentRun(t, rootCmd(), "list", "--format=json")
		if code != 0 || !slices.Contains(listedOverrides(t, "CLI", text), project) {
			t.Fatalf("gap list exit %d for %q + %q: %s", code, tc.user, tc.project, text)
		}
		failed, wire := f.mcpList(t)
		if failed || !slices.Contains(listedOverrides(t, "MCP", wire), project) {
			t.Fatalf("gap_list for %q + %q: %s", tc.user, tc.project, wire)
		}
	}
	write(t, userConfigFile(f.home), "")
	write(t, project, "[components.util]\nref = \"v1\"\n")
	if _, _, err := effectivePins(f.source, f.home, f.project, ""); err == nil || !strings.Contains(err.Error(), project) {
		t.Fatalf("effectivePins error = %v, want %s", err, project)
	}
}

func TestDoctorReportsRefConflictBeforeSkills(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	write(t, projectConfigFile(f.project), "[components.util]\nref = \"v2\"\n[components.util.skills.new-skill]\nload = \"off\"\n")
	_, err := gapReadApp{Project: f.p}.doctor(t.Context(), []string{"util"}, false, false)
	var ae *axiError
	if !errors.As(err, &ae) || ae.Code != "MUTATION_CONFLICT" {
		t.Fatalf("doctor error = %v", err)
	}
}

func TestListRunsNoCleanFilter(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	marker := filepath.Join(t.TempDir(), "filtered")
	attrs, cfg := filepath.Join(t.TempDir(), "attributes"), filepath.Join(t.TempDir(), "gitconfig")
	write(t, attrs, "* filter=probe\n")
	write(t, cfg, "[core]\n\tattributesFile = "+attrs+"\n[filter \"probe\"]\n\tclean = \"touch '"+marker+"'; cat\"\n")
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	write(t, filepath.Join(f.store, "README.md"), "changed\n")
	if _, text, code := agentRun(t, rootCmd(), "list", "--format=json"); code != 0 {
		t.Fatalf("gap list exit %d: %s", code, text)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("gap list ran a git clean filter")
	}
}

func TestConflictingRefKeepsSkillClaims(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	write(t, projectConfigFile(f.project), "[components.util]\nref = \"v2\"\n")
	views, err := f.p.packageViews(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := views["util"].component.Skills; !slices.Contains(got, "util-skill") {
		t.Fatalf("skills of a package with a pending ref = %v", got)
	}
}

func TestDoctorReportsRefConflictBeforeManifest(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n\n[mcp.srv]\ncommand = [\"run\"]\nenv = [\"bad\"]\n", "master")
	write(t, projectConfigFile(f.project), "[components.util]\nref = \"v2\"\n")
	_, err := gapReadApp{Project: f.p}.doctor(t.Context(), []string{"util"}, false, false)
	var ae *axiError
	if !errors.As(err, &ae) || ae.Code != "MUTATION_CONFLICT" {
		t.Fatalf("doctor error = %v", err)
	}
}

func TestDoctorReportsRefConflictBeforeHooks(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n\n[hooks]\ndoctor = \"true\"\n", "master")
	write(t, projectConfigFile(f.project), "[components.util]\nref = \"v2\"\n")
	_, err := gapReadApp{Project: f.p}.doctor(t.Context(), []string{"util"}, false, true)
	var ae *axiError
	if !errors.As(err, &ae) || ae.Code != "MUTATION_CONFLICT" {
		t.Fatalf("doctor error = %v", err)
	}
}

func TestPendingRefKeepsManifestError(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n\n[mcp.srv]\ncommand = [\"run\"]\nenv = [\"bad\"]\n", "master")
	write(t, projectConfigFile(f.project), "[components.util]\nref = \"v2\"\n")
	if _, err := f.p.packageViews(t.Context(), ""); err == nil {
		t.Fatal("a mutation scan accepted an unreadable manifest")
	}
}

func TestDoctorAcceptsMovedDefaultPin(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "v1")
	_, err := gapReadApp{Project: f.p}.doctor(t.Context(), []string{"util"}, false, false)
	var ae *axiError
	if errors.As(err, &ae) && ae.Code == "MUTATION_CONFLICT" {
		t.Fatalf("doctor rejected a moved default pin: %v", err)
	}
}

func TestListNamesCheckIsValidation(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	distro, err := os.ReadFile(filepath.Join(f.source, "gap.toml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.source, "gap.toml"), string(distro)+"names = [\"util-skill\"]\n")
	write(t, projectConfigFile(f.project), "[components.util.skills.other]\nload = \"off\"\n")
	if failed, wire := f.mcpList(t); !failed || !strings.Contains(wire, "skill other") || !strings.Contains(wire, projectConfigFile(f.project)) || !strings.Contains(wire, codeValidation) {
		t.Fatalf("gap_list: %s", wire)
	}
}

func TestListBadSkillLoadIsValidation(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	for _, load := range []string{"false", "\"secret-word\""} {
		write(t, projectConfigFile(f.project), "[components.util.skills.util-skill]\nload = "+load+"\n")
		failed, wire := f.mcpList(t)
		if !failed || !strings.Contains(wire, codeValidation) || !strings.Contains(wire, projectConfigFile(f.project)) || !strings.Contains(wire, "util-skill") || strings.Contains(wire, "secret-word") {
			t.Fatalf("gap_list for load = %s: %s", load, wire)
		}
	}
}

func TestListBadDeclaredLoadIsValidation(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	distro := filepath.Join(f.source, "gap.toml")
	base, err := os.ReadFile(distro)
	if err != nil {
		t.Fatal(err)
	}
	user := userConfigFile(f.home)
	for _, tc := range []struct{ distro, user, file, pkg, skill string }{
		{"[components.util.skills.pick]\nload = false\n", "", distro, "package util", "skill pick"},
		{"", "[components.mine]\nrepo = \"github.com/o/r\"\nref = \"master\"\n[components.mine.skills.grab]\nload = false\n", user, "package mine", "skill grab"},
		{"", "[components.mine]\nrepo = \"github.com/o/r\"\nref = \"master\"\n[components.mine.skills.grab]\nload = \"project\"\n", user, "package mine", "skill grab"},
	} {
		write(t, distro, string(base)+tc.distro)
		write(t, user, tc.user)
		failed, wire := f.mcpList(t)
		if !failed || !strings.Contains(wire, codeValidation) || !strings.Contains(wire, tc.file) || !strings.Contains(wire, tc.pkg) || !strings.Contains(wire, tc.skill) {
			t.Fatalf("gap_list for %q%q: %s", tc.distro, tc.user, wire)
		}
	}
}

func TestListKeepsPinnedHooksWhenLoose(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ndoctor = \"true\"\nupdate = \"true\"\n", "master")
	spec := filepath.Join(f.source, "gap.toml")
	cases := []string{"", "[components.util]\nenabled = false\n", "[components.util]\nref = \"v2\"\n[components.util.skills.new-skill]\nload = \"off\"\n", "legacy"}
	for _, project := range cases {
		if project == "legacy" {
			body, err := os.ReadFile(spec)
			if err != nil {
				t.Fatal(err)
			}
			write(t, spec, string(body)+"doctor = \"legacy\"\n")
			project = cases[1]
		}
		write(t, projectConfigFile(f.project), project)
		failed, wire := f.mcpList(t)
		var out struct {
			Data struct {
				Packages []struct {
					Hooks int    `json:"hooks"`
					Store string `json:"store"`
				} `json:"packages"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(wire), &out); err != nil {
			t.Fatal(err)
		}
		if failed || len(out.Data.Packages) != 1 || out.Data.Packages[0].Hooks != 2 || out.Data.Packages[0].Store != storeOK {
			t.Fatalf("gap_list for %q: %s", project, wire)
		}
	}
}

func TestListDropsLegacyHooksForBadLooseManifest(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"missing-skill\"]\n", "master")
	spec := filepath.Join(f.source, "gap.toml")
	body, err := os.ReadFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	write(t, spec, string(body)+"doctor = \"legacy\"\n")
	write(t, projectConfigFile(f.project), "[components.util]\nenabled = false\n")
	failed, wire := f.mcpList(t)
	if failed || !strings.Contains(wire, `"id":"util"`) || !strings.Contains(wire, `"hooks":0`) {
		t.Fatalf("gap_list: %s", wire)
	}
}

func TestListValidatesManifestBesideIgnoredBuildOutput(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	write(t, filepath.Join(f.store, ".git", "info", "exclude"), "dist/\n")
	write(t, filepath.Join(f.store, "dist", "built.js"), "built\n")
	write(t, userConfigFile(f.home), "[components.util.skills.nope]\nload = \"off\"\n")
	if _, text, code := agentRun(t, rootCmd(), "list", "--format=json"); code == 0 || !strings.Contains(text, "nope") {
		t.Fatalf("gap list exit %d: %s", code, text)
	}
	if failed, wire := f.mcpList(t); !failed || !strings.Contains(wire, "nope") {
		t.Fatalf("gap_list: %s", wire)
	}
}

func TestListUnparsedConfigIsValidation(t *testing.T) {
	f := newListFixture(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n", "master")
	source := filepath.Join(f.source, "gap.toml")
	declared, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{userConfigFile(f.home), projectConfigFile(f.project), source} {
		write(t, path, "load = 1\n")
		env, text, code := agentRun(t, rootCmd(), "list", "--format=json")
		if code == 0 || env.Error == nil || env.Error.Code != codeValidation || !strings.Contains(env.Error.Message, path) {
			t.Fatalf("gap list --format json with %s: exit %d error %+v text %s", path, code, env.Error, text)
		}
		failed, wire := f.mcpList(t)
		if !failed || !strings.Contains(wire, codeValidation) || !strings.Contains(wire, path) || strings.Contains(wire, codeIO) {
			t.Fatalf("gap_list with %s: %s", path, wire)
		}
		if path == source {
			write(t, path, string(declared))
		} else if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
