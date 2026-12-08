package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func printedStore(t *testing.T) (dir, tree, prints string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("stat fingerprint needs ctime and inode")
	}
	home := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "todo\n")
	c := component{ID: "do-skills", Repo: remote, Ref: "master"}
	l := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
	dir, err := ensureStore(home, c, l)
	if err != nil {
		t.Fatal(err)
	}
	prints = filepath.Join(home, ".gap", "state", "prints")
	if fileExists(prints) {
		t.Fatal("a fresh fetch must not record a fingerprint")
	}
	settle()
	if _, err := ensureStore(home, c, l); err != nil {
		t.Fatal(err)
	}
	files := printFiles(t, prints)
	if len(files) != 1 {
		t.Fatalf("verified reuse must record one fingerprint, got %v", files)
	}
	if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("fingerprint mode %v err %v, want 0600", info.Mode().Perm(), err)
	}
	if !storePrintMatches(dir, tree) {
		t.Fatal("recorded fingerprint must match the untouched store")
	}
	return dir, tree, prints
}

func settle() {
	time.Sleep(printRace + 20*time.Millisecond)
}

func printFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	return files
}

func assertFallback(t *testing.T, dir, tree, want string) {
	t.Helper()
	if storePrintMatches(dir, tree) {
		t.Fatal("fingerprint must miss after the change")
	}
	if got, err := storeState(dir, tree); err != nil || got != want {
		t.Fatalf("store state: got %q err %v, want %q", got, err, want)
	}
}

func TestStorePrintMatchSkipsGit(t *testing.T) {
	dir, tree, _ := printedStore(t)
	t.Setenv("PATH", t.TempDir())
	if got, err := storeState(dir, tree); err != nil || got != storeOK {
		t.Fatalf("store state without git: got %q err %v", got, err)
	}
	verify := verifyStore
	verifyStore = func(string, string) (string, error) {
		t.Fatal("full check ran on a matching fingerprint")
		return "", nil
	}
	t.Cleanup(func() { verifyStore = verify })
	if got, err := newStoreCache().state(dir, tree); err != nil || got != storeOK {
		t.Fatalf("cached store state: got %q err %v", got, err)
	}
}

func TestStorePrintFallsBack(t *testing.T) {
	skill := func(dir string) string {
		return filepath.Join(dir, "skills", "global", "core", "do-todo", "SKILL.md")
	}
	cases := []struct {
		name   string
		change func(t *testing.T, dir string)
		want   string
	}{
		{"edit keeping size and mtime", func(t *testing.T, dir string) {
			path := skill(dir)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("tidy\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}, storeChanged},
		{"untracked file", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "extra.md"), "new\n")
		}, storeChanged},
		{"deleted file", func(t *testing.T, dir string) {
			if err := os.Remove(skill(dir)); err != nil {
				t.Fatal(err)
			}
		}, storeChanged},
		{"chmod", func(t *testing.T, dir string) {
			if err := os.Chmod(skill(dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}, storeChanged},
		{"symlink swap", func(t *testing.T, dir string) {
			path := skill(dir)
			copy := filepath.Join(dir, "copy.md")
			if err := os.Rename(path, copy); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(copy, path); err != nil {
				t.Fatal(err)
			}
		}, storeChanged},
		{"global git config", func(t *testing.T, dir string) {
			global := filepath.Join(t.TempDir(), "gitconfig")
			write(t, global, "[core]\n\tautocrlf = input\n")
			t.Setenv("GIT_CONFIG_GLOBAL", global)
		}, storeOK},
		{"symlinked global git config edit", func(t *testing.T, dir string) {
			target := filepath.Join(t.TempDir(), "gitconfig")
			write(t, target, "[core]\n\tautocrlf = false\n")
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", link)
			settle()
			if !checkedStore(dir, storeTreeOf(t, dir)) || !storePrintMatches(dir, storeTreeOf(t, dir)) {
				t.Fatal("store must print under the symlinked config")
			}
			write(t, target, "[core]\n\tautocrlf = input\n")
		}, storeOK},
		{"missing cache", func(t *testing.T, dir string) {
			if err := os.RemoveAll(storePrints(dir)); err != nil {
				t.Fatal(err)
			}
		}, storeOK},
		{"corrupt cache", func(t *testing.T, dir string) {
			for _, path := range printFiles(t, storePrints(dir)) {
				write(t, path, "{not a print")
			}
		}, storeOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, tree, _ := printedStore(t)
			tc.change(t, dir)
			assertFallback(t, dir, tree, tc.want)
		})
	}
}

func storePrints(dir string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(dir))), "state", "prints")
}

func TestStorePrintFollowsGitConfigFiles(t *testing.T) {
	for _, change := range []string{"include created", "ignore rule dropped"} {
		t.Run(change, func(t *testing.T) {
			cfg := t.TempDir()
			ignore := filepath.Join(cfg, "ignore")
			write(t, ignore, "*.out\n")
			write(t, filepath.Join(cfg, "gitconfig"), "[core]\n\texcludesfile = "+ignore+"\n[include]\n\tpath = local\n")
			t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(cfg, "gitconfig"))
			dir, tree, _ := printedStore(t)
			write(t, filepath.Join(dir, "build.out"), "artifact\n")
			settle()
			if !checkedStore(dir, tree) || !storePrintMatches(dir, tree) {
				t.Fatal("an ignored artifact must keep the store verified and printed")
			}
			want := storeOK
			switch change {
			case "include created":
				write(t, filepath.Join(cfg, "local"), "[core]\n\tautocrlf = input\n")
			default:
				write(t, ignore, "\n")
				want = storeChanged
			}
			assertFallback(t, dir, tree, want)
		})
	}
}

func TestStorePrintRefusesLinkedRootAndMissingObjects(t *testing.T) {
	dir, tree, _ := printedStore(t)
	var object string
	filepath.WalkDir(filepath.Join(dir, ".git", "objects"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && object == "" {
			object = path
		}
		return err
	})
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}
	if storePrintMatches(dir, tree) {
		t.Fatal("a removed object must miss")
	}
	dir, tree, _ = printedStore(t)
	if err := os.Rename(dir, dir+"-real"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-real", dir); err != nil {
		t.Fatal(err)
	}
	if _, ok := storePrint(dir); ok {
		t.Fatal("a symlinked store root must not print")
	}
	dir, _, _ = printedStore(t)
	exclude := filepath.Join(dir, ".git", "info", "exclude")
	shared := filepath.Join(t.TempDir(), "exclude")
	write(t, shared, "*.out\n")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(exclude); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, exclude); err != nil {
		t.Fatal(err)
	}
	if _, ok := storePrint(dir); ok {
		t.Fatal("a linked file under .git must not print")
	}
	if err := os.Remove(exclude); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	write(t, filepath.Join(cfg, "gitconfig"), "[include]\n\tpath = shared/../rules\n")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(cfg, "gitconfig"))
	if _, ok := storePrint(dir); ok {
		t.Fatal("an include through .. must not print")
	}
}

func storeTreeOf(t *testing.T, dir string) string {
	t.Helper()
	tree, err := git(dir, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestStorePrintIgnoresUnrelatedGitEnv(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, tree, _ := printedStore(t)
	t.Setenv("GIT_OPTIONAL_LOCKS", "0")
	t.Setenv("GIT_PAGER", "cat")
	if !storePrintMatches(dir, tree) {
		t.Fatal("pager and lock settings must not change the fingerprint")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
	if storePrintMatches(dir, tree) {
		t.Fatal("git config from the environment must change the fingerprint")
	}
}

func TestStoreStateWritesNoPrint(t *testing.T) {
	dir, tree, prints := printedStore(t)
	if err := os.RemoveAll(prints); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := storeState(dir, tree); err != nil || got != storeOK {
			t.Fatalf("store state: got %q err %v", got, err)
		}
		if got, err := newStoreCache().state(dir, tree); err != nil || got != storeOK {
			t.Fatalf("cached store state: got %q err %v", got, err)
		}
	}
	if fileExists(prints) {
		t.Fatal("store checks outside sync must not write a fingerprint")
	}
}

func TestRecordedStoreCheckWritesPrint(t *testing.T) {
	dir, tree, prints := printedStore(t)
	if err := os.RemoveAll(prints); err != nil {
		t.Fatal(err)
	}
	cache := newStoreCache()
	cache.record = true
	if got, err := cache.state(dir, tree); err != nil || got != storeOK || !storePrintMatches(dir, tree) {
		t.Fatalf("recorded check: got %q err %v", got, err)
	}
	write(t, filepath.Join(dir, "extra.md"), "new\n")
	changed := newStoreCache()
	changed.record = true
	if got, err := changed.state(dir, tree); err != nil || got != storeChanged || storePrintMatches(dir, tree) {
		t.Fatalf("edited store: got %q err %v matched %v", got, err, storePrintMatches(dir, tree))
	}
}

func TestRecordStoreStateWalksStalePrintTwice(t *testing.T) {
	dir, tree, _ := printedStore(t)
	if _, err := git(dir, "config", "gap.test", "stale"); err != nil {
		t.Fatal(err)
	}
	settle()
	walks := 0
	storePrintProbe = func() { walks++ }
	t.Cleanup(func() { storePrintProbe = nil })
	if got, err := recordStoreState(dir, tree); err != nil || got != storeOK {
		t.Fatalf("record: got %q err %v", got, err)
	}
	if walks != 2 {
		t.Fatalf("stale fingerprint walked the store %d times, want 2", walks)
	}
	storePrintProbe = nil
	if !storePrintMatches(dir, tree) {
		t.Fatal("verified store did not save a fresh fingerprint")
	}
}

func TestRecordStoreStateWalksUnsavedStoreInsideSlot(t *testing.T) {
	dir, tree, prints := printedStore(t)
	if err := os.RemoveAll(prints); err != nil {
		t.Fatal(err)
	}
	var outside int
	storePrintProbe = func() {
		if len(storeCheckSlots) == 0 {
			outside++
		}
	}
	t.Cleanup(func() { storePrintProbe = nil })
	if got, err := recordStoreState(dir, tree); err != nil || got != storeOK {
		t.Fatalf("record: got %q err %v", got, err)
	}
	if outside != 0 {
		t.Fatalf("%d walks of a store with no saved fingerprint ran outside a check slot", outside)
	}
}

func TestRecordStoreStateWalksStalePrintInsideSlot(t *testing.T) {
	dir, tree, _ := printedStore(t)
	if _, err := git(dir, "config", "gap.test", "stale"); err != nil {
		t.Fatal(err)
	}
	settle()
	var outside int
	storePrintProbe = func() {
		if len(storeCheckSlots) == 0 {
			outside++
		}
	}
	t.Cleanup(func() { storePrintProbe = nil })
	if got, err := recordStoreState(dir, tree); err != nil || got != storeOK {
		t.Fatalf("record: got %q err %v", got, err)
	}
	if outside != 0 {
		t.Fatalf("%d walks of a stale fingerprint ran outside a check slot", outside)
	}
}

func TestStorePrintRefusesUnplainGitPaths(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"relative GIT_CONFIG_GLOBAL": func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", "gitconfig")
		},
		"relative XDG_CONFIG_HOME": func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", "config")
		},
		"quoted include": func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[include]\n\tpath = \"local\"\n"))
		},
		"escaped include": func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[include]\n\tpath = lo\\tcal\n"))
		},
		"quoted includeIf": func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[includeIf \"gitdir:/nowhere/\"]\n\tpath = \"local\"\n"))
		},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			dir, tree, _ := printedStore(t)
			set(t)
			settle()
			if _, ok := storePrint(dir); ok {
				t.Fatalf("%s must not print", name)
			}
			if got, err := storeState(dir, tree); err != nil || got != storeOK {
				t.Fatalf("store state: got %q err %v", got, err)
			}
		})
	}
	t.Run("plain include", func(t *testing.T) {
		dir, _, _ := printedStore(t)
		plainInclude(t)
		settle()
		if _, ok := storePrint(dir); !ok {
			t.Fatal("a plain include must print")
		}
	})
}

func gitConfigFile(t *testing.T, body string) string {
	path := filepath.Join(t.TempDir(), "gitconfig")
	write(t, path, body)
	return path
}

func plainInclude(t *testing.T) {
	t.Helper()
	config := gitConfigFile(t, "[include]\n\tpath = local\n")
	write(t, filepath.Join(filepath.Dir(config), "local"), "[core]\n\tautocrlf = false\n")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
}

func TestStorePrintRefusesWorktreeConfig(t *testing.T) {
	dir, tree, _ := printedStore(t)
	ignore := filepath.Join(t.TempDir(), "ignore")
	write(t, ignore, "extra.md\n")
	for _, args := range [][]string{{"config", "extensions.worktreeConfig", "true"}, {"config", "--worktree", "core.excludesFile", ignore}} {
		if _, err := git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, "extra.md"), "ignored\n")
	settle()
	if !checkedStore(dir, tree) {
		t.Fatal("the ignored file must pass the full check")
	}
	if _, ok := storePrint(dir); ok {
		t.Fatal("extensions.worktreeConfig must not print")
	}
	write(t, ignore, "")
	settle()
	if got, err := storeState(dir, tree); err != nil || got != storeChanged {
		t.Fatalf("store state: got %q err %v, want %q", got, err, storeChanged)
	}
	for name, set := range map[string]func(t *testing.T, dir string){
		"extension only": func(t *testing.T, dir string) {
			if _, err := git(dir, "config", "extensions.worktreeConfig", "true"); err != nil {
				t.Fatal(err)
			}
		},
		"config.worktree only": func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, ".git", "config.worktree"), "[core]\n\tautocrlf = false\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _, _ := printedStore(t)
			set(t, dir)
			settle()
			if _, ok := storePrint(dir); ok {
				t.Fatalf("%s must not print", name)
			}
		})
	}
}

func TestStorePrintRefusesFilterAttributes(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"tracked .gitattributes": func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "skills", ".gitattributes"), "*.md filter=lfs\n")
		},
		"info/attributes": func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, ".git", "info", "attributes"), "*.md filter=lfs\n")
		},
		"global attributes": func(t *testing.T, dir string) {
			xdg := t.TempDir()
			write(t, filepath.Join(xdg, "git", "attributes"), "*.md filter=lfs\n")
			t.Setenv("XDG_CONFIG_HOME", xdg)
		},
		"configured attributesfile": func(t *testing.T, dir string) {
			attrs := filepath.Join(t.TempDir(), "attrs")
			write(t, attrs, "*.md filter=lfs\n")
			t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[core]\n\tattributesfile = "+attrs+"\n"))
		},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			dir, _, _ := printedStore(t)
			set(t, dir)
			settle()
			if _, ok := storePrint(dir); ok {
				t.Fatalf("%s naming filter= must not print", name)
			}
		})
	}
	t.Run("attributes without filter", func(t *testing.T) {
		dir, _, _ := printedStore(t)
		write(t, filepath.Join(dir, ".git", "info", "attributes"), "*.md text\n")
		settle()
		if _, ok := storePrint(dir); !ok {
			t.Fatal("attributes without filter= must print")
		}
	})
}

func TestStorePrintKeepsFilterConfig(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[filter \"lfs\"]\n\tclean = git-lfs clean -- %f\n\tsmudge = git-lfs smudge -- %f\n\tprocess = git-lfs filter-process\n\trequired = true\n"))
	dir, tree, _ := printedStore(t)
	if !storePrintMatches(dir, tree) {
		t.Fatal("filter.lfs config without filter= attributes must print and match")
	}
}
