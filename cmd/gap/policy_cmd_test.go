package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func starterRepo(t *testing.T, repo string) {
	t.Helper()
	base := filepath.Join(repo, "templates", "personal-config")
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "# Core\n")
	write(t, filepath.Join(base, "README.md"), "how to start\n")
	write(t, filepath.Join(base, "MANIFEST.tsv"), "kind\tpath\n")
	write(t, filepath.Join(base, "gap.toml.example"), "# [policy]\n# overlay = false\n")
	write(t, filepath.Join(base, "catalog.toml.example"), "# [utilities.example]\n")
	write(t, filepath.Join(base, "policy", "AGENTS.md.example"), "## Style\n\nSee [replies](docs/replies.md).\n")
	write(t, filepath.Join(base, "policy", "docs", "replies.md.example"), "# Replies\n")
}

func treeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			out[rel] = "link:" + target
		case d.Type().IsRegular():
			b, _ := os.ReadFile(path)
			out[rel] = string(b)
		default:
			out[rel] = "dir"
		}
		return nil
	})
	return out
}

func TestPolicyInitLayouts(t *testing.T) {
	for _, layout := range []string{"release", "source"} {
		t.Run(layout, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			repo := filepath.Join(home, ".gap", "checkout")
			if layout == "source" {
				repo = filepath.Join(t.TempDir(), "GAP")
			}
			starterRepo(t, repo)
			sourceRootFor = repo
			t.Cleanup(func() { sourceRootFor = "" })
			t.Chdir(t.TempDir())
			cfg := userConfigDir(home)
			write(t, filepath.Join(cfg, "policy", "docs", "replies.md"), "mine\n")
			if err := os.Symlink(filepath.Join(home, "missing"), filepath.Join(cfg, "catalog.toml")); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(cfg, "gap.toml"), "schema = \"2\"\n")

			before := treeSnapshot(t, home)
			if code := run([]string{"policy", "init", "--dry-run"}); code != 0 {
				t.Fatalf("dry run exit %d", code)
			}
			if after := treeSnapshot(t, home); !mapsEqual(before, after) {
				t.Fatal("--dry-run wrote")
			}

			if code := run([]string{"policy", "init"}); code != 0 {
				t.Fatalf("init exit %d", code)
			}
			if got := readString(t, filepath.Join(cfg, "policy", "docs", "replies.md")); got != "mine\n" {
				t.Fatalf("existing file replaced: %q", got)
			}
			if target, err := os.Readlink(filepath.Join(cfg, "catalog.toml")); err != nil || target != filepath.Join(home, "missing") {
				t.Fatalf("dangling link changed: %q %v", target, err)
			}
			if _, err := os.Lstat(filepath.Join(home, "missing")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("init followed the dangling link")
			}
			if got := readString(t, filepath.Join(cfg, "gap.toml")); got != "schema = \"2\"\n" {
				t.Fatalf("gap.toml changed: %q", got)
			}
			if got := readString(t, filepath.Join(cfg, "policy", "AGENTS.md")); got != "## Style\n\nSee [replies](docs/replies.md).\n" {
				t.Fatalf("starter not copied: %q", got)
			}
			for path := range treeSnapshot(t, cfg) {
				if strings.HasSuffix(path, ".example") || strings.HasSuffix(path, "MANIFEST.tsv") || strings.HasSuffix(path, "README.md") {
					t.Fatalf("init copied %s", path)
				}
			}
			p, err := resolvePersonal(home, repo, false)
			if err != nil {
				t.Fatal(err)
			}
			b, err := effectivePolicy(policyInput{read: repoReader(repo), docs: "/docs", personal: p})
			if err != nil || !strings.Contains(b.personal, "## Style\n") {
				t.Fatalf("effectivePolicy did not load the copy: %v %q", err, b.personal)
			}
		})
	}
}

func TestPolicyInitRefusesLinkedFolders(t *testing.T) {
	for _, folder := range []string{"", "policy", "policy/docs"} {
		t.Run("link "+folder, func(t *testing.T) {
			home, repo := t.TempDir(), t.TempDir()
			starterRepo(t, repo)
			cfg := userConfigDir(home)
			link := filepath.Join(cfg, filepath.FromSlash(folder))
			real := filepath.Join(t.TempDir(), "real")
			if err := os.MkdirAll(real, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, link); err != nil {
				t.Fatal(err)
			}
			if _, _, err := policyInit(home, repo, false); err == nil || !strings.Contains(err.Error(), "linked folder") {
				t.Fatalf("err = %v", err)
			}
			if entries, _ := os.ReadDir(real); len(entries) != 0 {
				t.Fatalf("init wrote through the link: %v", entries)
			}
		})
	}
}

func TestPolicyInitRacesNeverReplace(t *testing.T) {
	repo := t.TempDir()
	starterRepo(t, repo)
	for i := 0; i < 200; i++ {
		home := t.TempDir()
		dest := filepath.Join(userConfigDir(home), "policy", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var racer bool
		wg.Add(1)
		go func() {
			defer wg.Done()
			racer, _ = createExclusive(dest, []byte("racer\n"))
		}()
		data, _, err := policyInit(home, repo, false)
		wg.Wait()
		if err != nil {
			t.Fatal(err)
		}
		initWon := false
		for _, p := range data.Created {
			initWon = initWon || p == dest
		}
		if racer == initWon {
			t.Fatalf("run %d: racer created %v, init created %v; exactly one must win", i, racer, initWon)
		}
		want := "## Style\n\nSee [replies](docs/replies.md).\n"
		if racer {
			want = "racer\n"
		}
		if got := readString(t, dest); got != want {
			t.Fatalf("run %d: final bytes %q, want the winner's %q", i, got, want)
		}
	}
}

func TestPolicyShowWritesNothing(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	starterRepo(t, repo)
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	write(t, filepath.Join(userConfigDir(home), "policy", "AGENTS.md"), "## Mine\n")
	before := treeSnapshot(t, home)
	for _, args := range [][]string{{"policy", "show"}, {"policy", "show", "--core"}, {"policy", "show", "--personal"}, {"policy", "show", "--sources"}} {
		if code := run(args); code != 0 {
			t.Fatalf("%v exit %d", args, code)
		}
	}
	if after := treeSnapshot(t, home); !mapsEqual(before, after) {
		t.Fatal("policy show wrote")
	}
}

var templatesJoin = regexp.MustCompile(`Join\([^)]*"templates"`)

// Only gap policy init may read the starter templates; every other path builds from global/ and the personal folder.
func TestOnlyPolicyInitReadsTemplates(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "policy_cmd.go" {
			continue
		}
		if src := readString(t, file); strings.Contains(src, `"templates/`) || templatesJoin.MatchString(src) {
			t.Errorf("%s builds a path under templates/; only policy_cmd.go (gap policy init) may", file)
		}
	}
}

func TestPolicyInitRealStarterLoads(t *testing.T) {
	home := t.TempDir()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	data, keys, err := policyInit(home, repo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Created) == 0 || len(data.Kept) != 0 || !strings.Contains(keys, "[policy]") {
		t.Fatalf("init = %+v, keys %q", data, keys)
	}
	if _, err := os.Lstat(userConfigFile(home)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("init wrote gap.toml")
	}
	p, err := resolvePersonal(home, repo, false)
	if err != nil {
		t.Fatal(err)
	}
	want := readString(t, filepath.Join(repo, "templates", "personal-config", "policy", "AGENTS.md.example"))
	if string(p.entry) != want {
		t.Fatal("the personal entry is not the renamed starter copy")
	}
	b, err := effectivePolicy(policyInput{read: repoReader(repo), docs: filepath.Join(repo, "global", "docs", "agents"), personal: p})
	if err != nil || !strings.Contains(b.personal, "# My GAP policy") {
		t.Fatalf("fragment: %v %q", err, b.personal)
	}
}
