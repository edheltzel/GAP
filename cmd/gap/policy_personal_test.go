package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type personalFixture struct {
	home, repo, docs string
}

func newPersonalFixture(t *testing.T) personalFixture {
	t.Helper()
	f := personalFixture{home: t.TempDir(), repo: t.TempDir()}
	f.docs = filepath.Join(f.repo, "global", "docs", "agents")
	write(t, filepath.Join(f.repo, "global", "AGENTS.md"), "# Core\n\nSee [DOX](docs/agents/dox.md).\n")
	return f
}

func (f personalFixture) personalDir() string {
	return filepath.Join(f.home, ".config", "gap", "policy")
}

func (f personalFixture) build(t *testing.T, noOverlay bool) (policyBuild, error) {
	t.Helper()
	p, err := resolvePersonal(f.home, f.repo, noOverlay)
	if err != nil {
		return policyBuild{}, err
	}
	return effectivePolicy(policyInput{read: repoReader(f.repo), docs: f.docs, personal: p})
}

func TestPersonalAbsentIsByteIdentical(t *testing.T) {
	f := newPersonalFixture(t)
	got, err := f.build(t, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := adaptDocs("# Core\n\nSee [DOX](docs/agents/dox.md).\n", f.docs); got.body != want {
		t.Fatalf("body = %q, want %q", got.body, want)
	}
	if strings.Contains(got.body, "gap:personal") {
		t.Fatal("personal marker written with no personal config")
	}
}

func TestPersonalFragmentIsMarkedAndAdapted(t *testing.T) {
	f := newPersonalFixture(t)
	entry := "## Reviews\n\nSee [replies](docs/replies.md).\n"
	write(t, filepath.Join(f.personalDir(), "AGENTS.md"), entry)
	got, err := f.build(t, false)
	if err != nil {
		t.Fatal(err)
	}
	core := adaptDocs("# Core\n\nSee [DOX](docs/agents/dox.md).\n", f.docs)
	want := core + "\n<!-- gap:personal:begin source=~/.config/gap/policy/AGENTS.md sha256=" + digest(entry) + " -->\n" +
		personalLabel + "\n## Reviews\n\nSee [replies](" + f.personalDir() + "/docs/replies.md).\n<!-- gap:personal:end -->\n"
	if got.body != want {
		t.Fatalf("body =\n%s\nwant\n%s", got.body, want)
	}
	if len(got.sources) != 2 || got.sources[1] != filepath.Join(f.personalDir(), "AGENTS.md") {
		t.Fatalf("sources = %v", got.sources)
	}
	block := marked(got.body)
	next, ok := replaceBlock("head\n"+block+"tail\n", "new\n")
	if !ok || next != "head\n"+marked("new\n")+"tail\n" {
		t.Fatalf("replaceBlock lost the outer pair: %q", next)
	}
}

func TestPersonalRefusals(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, f personalFixture)
		want  string
	}{
		{"marker in personal file", func(t *testing.T, f personalFixture) {
			write(t, filepath.Join(f.personalDir(), "AGENTS.md"), "<!-- gap:end -->\n")
		}, "gap: marker"},
		{"explicit overlay missing", func(t *testing.T, f personalFixture) {
			write(t, userConfigFile(f.home), "[policy]\noverlay = \""+filepath.Join(f.home, "nowhere")+"\"\n")
		}, "overlay"},
		{"relative overlay", func(t *testing.T, f personalFixture) {
			write(t, userConfigFile(f.home), "[policy]\noverlay = \"policy\"\n")
		}, "absolute"},
		{"remembered source gone", func(t *testing.T, f personalFixture) {
			if err := recordPersonalSource(map[string]string{}, publishedPath(f.home), personalPolicy{dir: f.personalDir()}); err != nil {
				t.Fatal(err)
			}
		}, "no longer"},
		{"overlay inside the checkout templates", func(t *testing.T, f personalFixture) {
			dir := filepath.Join(f.repo, "templates", "personal-config", "policy")
			write(t, filepath.Join(dir, "AGENTS.md"), "x\n")
			write(t, userConfigFile(f.home), "[policy]\noverlay = \""+dir+"\"\n")
		}, "inside the GAP checkout"},
		{"overlay inside any templates folder", func(t *testing.T, f personalFixture) {
			dir := filepath.Join(f.home, "elsewhere", "templates", "policy")
			write(t, filepath.Join(dir, "AGENTS.md"), "x\n")
			write(t, userConfigFile(f.home), "[policy]\noverlay = \""+dir+"\"\n")
		}, "templates"},
		{"policy folder links to the template", func(t *testing.T, f personalFixture) {
			dir := filepath.Join(f.repo, "templates", "personal-config", "policy")
			write(t, filepath.Join(dir, "AGENTS.md"), "x\n")
			if err := os.MkdirAll(filepath.Dir(f.personalDir()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(dir, f.personalDir()); err != nil {
				t.Fatal(err)
			}
		}, "inside the GAP checkout"},
		{"personal file links into the checkout", func(t *testing.T, f personalFixture) {
			if err := os.MkdirAll(f.personalDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(f.repo, "global", "AGENTS.md"), filepath.Join(f.personalDir(), "AGENTS.md")); err != nil {
				t.Fatal(err)
			}
		}, "inside the GAP checkout"},
		{"folder holds a template manifest", func(t *testing.T, f personalFixture) {
			write(t, filepath.Join(f.personalDir(), "AGENTS.md"), "x\n")
			write(t, filepath.Join(f.personalDir(), "MANIFEST.tsv"), "kind\n")
		}, "MANIFEST.tsv"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newPersonalFixture(t)
			c.setup(t, f)
			if _, err := f.build(t, false); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to mention %q", err, c.want)
			}
		})
	}
}

func TestPersonalOffKeepsCoreOnly(t *testing.T) {
	for _, off := range []string{"config", "flag"} {
		t.Run(off, func(t *testing.T) {
			f := newPersonalFixture(t)
			write(t, filepath.Join(f.personalDir(), "AGENTS.md"), "mine\n")
			if err := recordPersonalSource(map[string]string{}, publishedPath(f.home), personalPolicy{dir: f.personalDir()}); err != nil {
				t.Fatal(err)
			}
			if off == "config" {
				write(t, userConfigFile(f.home), "[policy]\noverlay = false\n")
			}
			got, err := f.build(t, off == "flag")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got.body, "gap:personal") || strings.Contains(got.body, "mine") {
				t.Fatalf("personal published while off: %q", got.body)
			}
			p, _ := resolvePersonal(f.home, f.repo, off == "flag")
			if p.state() != personalStoredOff {
				t.Fatalf("state = %s, want %s", p.state(), personalStoredOff)
			}
		})
	}
}

func TestPersonalExplicitOverlayLoads(t *testing.T) {
	f := newPersonalFixture(t)
	dir := filepath.Join(f.home, "my-policy")
	write(t, filepath.Join(dir, "AGENTS.md"), "mine\n")
	write(t, filepath.Join(f.personalDir(), "AGENTS.md"), "default folder\n")
	write(t, userConfigFile(f.home), "[policy]\noverlay = \"~/my-policy\"\n")
	got, err := f.build(t, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.body, "\nmine\n") || strings.Contains(got.body, "default folder") {
		t.Fatalf("body = %q", got.body)
	}
}

func TestPolicyTableRefusedOutsideUserConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gap", "gap.toml")
	if _, err := mergeOverrideText(distro{Components: map[string]component{}}, path, false, "[policy]\noverlay = false\n"); err == nil || !strings.Contains(err.Error(), "~/.config/gap/gap.toml") {
		t.Fatalf("err = %v", err)
	}
	if _, err := mergeOverrideText(distro{Components: map[string]component{}}, path, true, "[policy]\noverlay = false\n"); err != nil {
		t.Fatalf("user file refused: %v", err)
	}
}

func TestPolicyCommandsDedupe(t *testing.T) {
	f := newPersonalFixture(t)
	write(t, filepath.Join(f.repo, "global", "commands", "shared.md"), "same\n")
	write(t, filepath.Join(f.repo, "global", "commands", "core.md"), "core\n")
	write(t, filepath.Join(f.personalDir(), "AGENTS.md"), "mine\n")
	write(t, filepath.Join(f.personalDir(), "commands", "shared.md"), "same\n")
	write(t, filepath.Join(f.personalDir(), "commands", "mine.md"), "mine\n")
	p, err := resolvePersonal(f.home, f.repo, false)
	if err != nil {
		t.Fatal(err)
	}
	cmds, err := policyCommands(f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range cmds {
		got[c.name] = c.owner
	}
	if len(cmds) != 3 || got["shared.md"] != "personal" || got["core.md"] != "global/commands" || got["mine.md"] != "personal" {
		t.Fatalf("commands = %+v", cmds)
	}
	write(t, filepath.Join(f.personalDir(), "commands", "shared.md"), "different\n")
	if _, err := policyCommands(f.repo, p); err == nil || !strings.Contains(err.Error(), "shared.md") {
		t.Fatalf("err = %v, want a refusal naming shared.md", err)
	}
}
