package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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

// On a case-insensitive volume another spelling of the checkout or of a templates folder is the same
// directory, so it is refused the same way.
func TestPersonalIsolationIgnoresCase(t *testing.T) {
	f := newPersonalFixture(t)
	f.repo = filepath.Join(t.TempDir(), "checkout")
	f.docs = filepath.Join(f.repo, "global", "docs", "agents")
	write(t, filepath.Join(f.repo, "global", "AGENTS.md"), "# Core\n")
	upper := func(p string) string {
		return filepath.Join(filepath.Dir(p), strings.ToUpper(filepath.Base(p)))
	}
	a, errA := os.Stat(f.repo)
	b, errB := os.Stat(upper(f.repo))
	if errA != nil || errB != nil || !os.SameFile(a, b) || upper(f.repo) == f.repo {
		t.Skip("this volume is case-sensitive")
	}
	write(t, filepath.Join(f.repo, "templates", "personal-config", "policy", "AGENTS.md"), "inert example\n")
	outside := filepath.Join(t.TempDir(), "templates", "mine")
	write(t, filepath.Join(outside, "AGENTS.md"), "mine\n")
	for name, dir := range map[string]string{
		"checkout spelled in capitals":  filepath.Join(upper(f.repo), "global"),
		"templates spelled in capitals": filepath.Join(upper(f.repo), "TEMPLATES", "personal-config", "policy"),
		"a TEMPLATES folder elsewhere":  filepath.Join(filepath.Dir(filepath.Dir(outside)), "TEMPLATES", "mine"),
	} {
		t.Run(name, func(t *testing.T) {
			write(t, userConfigFile(f.home), "[policy]\noverlay = \""+dir+"\"\n")
			if _, err := f.build(t, false); err == nil {
				t.Fatalf("overlay %s was accepted", dir)
			}
		})
	}
	link := filepath.Join(f.home, ".config", "gap", "policy")
	write(t, filepath.Join(link, "AGENTS.md"), "## Mine\n")
	if err := os.MkdirAll(filepath.Join(link, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(upper(f.repo), "global", "AGENTS.md"), filepath.Join(link, "commands", "core.md")); err != nil {
		t.Fatal(err)
	}
	os.Remove(userConfigFile(f.home))
	p, err := resolvePersonal(f.home, f.repo, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policyCommands(f.repo, p); err == nil {
		t.Fatal("a personal command linked into the checkout under another spelling was read")
	}
}

// Personal resolution never blocks on a special file and never reads past the policy size limit.
func TestPersonalReadsAreBoundedAndNonblocking(t *testing.T) {
	t.Run("oversized entry", func(t *testing.T) {
		f := newPersonalFixture(t)
		write(t, filepath.Join(f.personalDir(), "AGENTS.md"), strings.Repeat("x", 2<<20+1))
		if _, err := resolvePersonal(f.home, f.repo, false); err == nil {
			t.Fatal("a personal entry over 2 MiB was read")
		}
	})
	t.Run("fifo ledger", func(t *testing.T) {
		f := newPersonalFixture(t)
		path := publishedPath(f.home)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o644); err != nil {
			t.Skip(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := resolvePersonal(f.home, f.repo, false)
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("a FIFO at published.json was read as a ledger")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("resolvePersonal blocked on a FIFO at published.json")
		}
	})
}

// An empty personal entry still turns the personal layer on, so its commands stay tracked.
func TestEmptyPersonalEntryKeepsTheLayerOn(t *testing.T) {
	f := newPersonalFixture(t)
	write(t, filepath.Join(f.personalDir(), "AGENTS.md"), "")
	p, err := resolvePersonal(f.home, f.repo, false)
	if err != nil {
		t.Fatal(err)
	}
	if !p.enabled() {
		t.Fatal("an empty personal AGENTS.md turned the personal layer off")
	}
}
