package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func resetGitInit(t *testing.T) {
	t.Helper()
	prev := runGitInit
	runGitInit = &gitInitCache{}
	t.Cleanup(func() { runGitInit = prev })
}

func printedSkill(t *testing.T) (manifestEntry, string, string, string) {
	t.Helper()
	resetGitInit(t)
	store, _, prints := printedStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	e := manifestEntry{Skills: []string{"do-todo"}, Path: store, SkillPath: "skills"}
	if _, err := replaceSkill(home, e, "do-todo"); err != nil {
		t.Fatal(err)
	}
	if n := len(printFiles(t, prints)); n != 1 {
		t.Fatalf("replaceSkill must not record; %d fingerprints", n)
	}
	settle()
	if ok, err := checkDrift(home, []manifestEntry{e}); err != nil || !ok {
		t.Fatalf("checkDrift ok %v err %v", ok, err)
	}
	dests := entryDests(home, e, "do-todo")
	files := printFiles(t, prints)
	if len(files) != 1+len(dests) {
		t.Fatalf("checkDrift must record one fingerprint per copy, got %d for %d copies", len(files)-1, len(dests))
	}
	for _, path := range files {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("fingerprint %s mode %v err %v, want 0600", path, info.Mode().Perm(), err)
		}
	}
	var dest string
	for _, d := range dests {
		if !skillPrintMatches(e, realSkillDir(e, "do-todo"), "do-todo", d, nil) {
			t.Fatalf("recorded fingerprint must match the untouched copy %s", d.Dir)
		}
		if d.LinkTo == "" && dest == "" {
			dest = d.Dir
		}
	}
	return e, home, dest, prints
}

func TestSkillPrintMatchSkipsGit(t *testing.T) {
	e, home, _, _ := printedSkill(t)
	t.Setenv("PATH", t.TempDir())
	if n := entryDriftCount(e, home, "do-todo"); n != 0 {
		t.Fatalf("matching fingerprints must report no drift without git, got %d", n)
	}
}

func TestSkillPrintFallsBack(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, e manifestEntry, dest, cache string)
		drift  bool
	}{
		{"edit keeping size and mtime", func(t *testing.T, _ manifestEntry, dest, _ string) {
			path := filepath.Join(dest, "SKILL.md")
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
		}, true},
		{"untracked file", func(t *testing.T, _ manifestEntry, dest, _ string) {
			write(t, filepath.Join(dest, "extra.md"), "new\n")
		}, true},
		{"deleted file", func(t *testing.T, _ manifestEntry, dest, _ string) {
			if err := os.Remove(filepath.Join(dest, "SKILL.md")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"chmod", func(t *testing.T, _ manifestEntry, dest, _ string) {
			if err := os.Chmod(filepath.Join(dest, "SKILL.md"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"symlink swap", func(t *testing.T, _ manifestEntry, dest, _ string) {
			path := filepath.Join(dest, "SKILL.md")
			copy := filepath.Join(t.TempDir(), "copy.md")
			if err := os.Rename(path, copy); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(copy, path); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"store skill edit", func(t *testing.T, e manifestEntry, _, _ string) {
			write(t, filepath.Join(realSkillDir(e, "do-todo"), "SKILL.md"), "store edit\n")
		}, true},
		{"global git config", func(t *testing.T, _ manifestEntry, _, _ string) {
			global := filepath.Join(t.TempDir(), "gitconfig")
			write(t, global, "[core]\n\tautocrlf = input\n")
			t.Setenv("GIT_CONFIG_GLOBAL", global)
		}, false},
		{"source link leaving the skill", func(t *testing.T, e manifestEntry, _, _ string) {
			outside := filepath.Join(t.TempDir(), "outside.md")
			write(t, outside, "outside\n")
			if err := os.Symlink(outside, filepath.Join(realSkillDir(e, "do-todo"), "extra.md")); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"missing cache", func(t *testing.T, _ manifestEntry, _, prints string) {
			if err := os.RemoveAll(prints); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"corrupt cache", func(t *testing.T, _ manifestEntry, _, prints string) {
			for _, path := range printFiles(t, prints) {
				write(t, path, "{not a print")
			}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, home, dest, cache := printedSkill(t)
			tc.change(t, e, dest, cache)
			src := realSkillDir(e, "do-todo")
			for _, d := range entryDests(home, e, "do-todo") {
				if d.Dir == dest && skillPrintMatches(e, src, "do-todo", d, nil) {
					t.Fatal("fingerprint must miss after the change")
				}
			}
			if n := entryDriftCount(e, home, "do-todo"); (n > 0) != tc.drift {
				t.Fatalf("drift count %d, want drift %v", n, tc.drift)
			}
		})
	}
}

func TestSkillPrintNeedsResolvedSource(t *testing.T) {
	e, _, dest, _ := printedSkill(t)
	src := realSkillDir(e, "do-todo")
	if _, ok := skillPrint(src, dest, nil); !ok {
		t.Fatal("a resolved source must print")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := skillPrint(link, dest, nil); ok {
		t.Fatal("a source reached through a link must not print")
	}
}

func TestSkillPrintFollowsGitIncludes(t *testing.T) {
	cfg := t.TempDir()
	write(t, filepath.Join(cfg, "gitconfig"), "[include]\n\tpath = local\n")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(cfg, "gitconfig"))
	e, home, dest, _ := printedSkill(t)
	write(t, filepath.Join(cfg, "local"), "[core]\n\tautocrlf = input\n")
	src := realSkillDir(e, "do-todo")
	for _, d := range entryDests(home, e, "do-todo") {
		if d.Dir == dest && skillPrintMatches(e, src, "do-todo", d, nil) {
			t.Fatal("a created include must miss")
		}
	}
	if n := entryDriftCount(e, home, "do-todo"); n != 0 {
		t.Fatalf("drift count %d", n)
	}
}

func TestSkillDriftCheckWritesNoPrint(t *testing.T) {
	e, home, _, prints := printedSkill(t)
	if err := os.RemoveAll(prints); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if n := entryDriftCount(e, home, "do-todo"); n != 0 {
			t.Fatalf("drift count %d", n)
		}
	}
	if fileExists(prints) {
		t.Fatal("a read-only drift check must not write a skill fingerprint")
	}
	if n := checkedDriftCount(e, home, "do-todo"); n != 0 || !fileExists(prints) {
		t.Fatalf("a verified writer check must record the fingerprint, drift %d", n)
	}
}

func TestSkillPrintSeesGitTemplate(t *testing.T) {
	includeTemplate := func(body string) func(t *testing.T, template string) {
		return func(t *testing.T, template string) {
			ext := filepath.Join(filepath.Dir(template), "external")
			write(t, ext, body)
			write(t, filepath.Join(template, "config"), "[include]\n\tpath = "+ext+"\n")
		}
	}
	changeInclude := func(body string) func(t *testing.T, template string) {
		return func(t *testing.T, template string) {
			write(t, filepath.Join(filepath.Dir(template), "external"), body)
		}
	}
	cases := map[string]struct {
		setup, change func(t *testing.T, template string)
	}{
		"attributes": {nil, func(t *testing.T, template string) {
			write(t, filepath.Join(template, "info", "attributes"), "* text eol=crlf\n")
		}},
		"external attributes file": {func(t *testing.T, template string) {
			attrs := filepath.Join(filepath.Dir(template), "attrs")
			write(t, attrs, "*.md text\n")
			write(t, filepath.Join(template, "config"), "[core]\n\tattributesFile = "+attrs+"\n")
		}, func(t *testing.T, template string) {
			write(t, filepath.Join(filepath.Dir(template), "attrs"), "*.md -text\n")
		}},
		"index created": {nil, func(t *testing.T, template string) {
			write(t, filepath.Join(template, "index"), "not an index\n")
		}},
		"index corrupted": {func(t *testing.T, template string) {
			bare := t.TempDir()
			for _, args := range [][]string{{"init", "-q", "--bare", bare}, {"--git-dir=" + bare, "read-tree", "--empty"}} {
				cmd := exec.Command("git", args...)
				cmd.Env = append(gitEnv(), "GIT_INDEX_FILE="+filepath.Join(template, "index"))
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
			}
		}, func(t *testing.T, template string) {
			path := filepath.Join(template, "index")
			data, err := os.ReadFile(path)
			if err != nil || len(data) == 0 {
				t.Fatalf("index %d bytes, err %v", len(data), err)
			}
			data[len(data)-1] ^= 0xff
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		"included config value": {includeTemplate("[core]\n\tautocrlf = false\n"), changeInclude("[core]\n\tautocrlf = input\n")},
		"included config bytes": {includeTemplate("# a\n[core]\n\tautocrlf = false\n"), changeInclude("# b\n[core]\n\tautocrlf = false\n")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			template := filepath.Join(t.TempDir(), "template")
			if err := os.MkdirAll(template, 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.setup != nil {
				tc.setup(t, template)
			}
			t.Setenv("GIT_TEMPLATE_DIR", template)
			e, home, dest, _ := printedSkill(t)
			tc.change(t, template)
			resetGitInit(t)
			src := realSkillDir(e, "do-todo")
			for _, d := range entryDests(home, e, "do-todo") {
				if d.Dir == dest && skillPrintMatches(e, src, "do-todo", d, nil) {
					t.Fatal("a changed git template must miss")
				}
			}
			t.Setenv("PATH", t.TempDir())
			if n := entryDriftCount(e, home, "do-todo"); n == 0 {
				t.Fatal("a changed git template must fall back to the full check")
			}
		})
	}
}

func TestSkillPrintNeedsGitInitProbe(t *testing.T) {
	e, home, dest, _ := printedSkill(t)
	resetGitInit(t)
	probe := gitInitProbe
	t.Cleanup(func() { gitInitProbe = probe })
	gitInitProbe = func() (string, bool) { return "", false }
	if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); ok {
		t.Fatal("a failed git init probe must leave the skill without a fingerprint")
	}
	if n := entryDriftCount(e, home, "do-todo"); n != 0 {
		t.Fatalf("full check drift count %d", n)
	}
}

func TestGitInitProbeRunsOnce(t *testing.T) {
	e, home, dest, _ := printedSkill(t)
	resetGitInit(t)
	probe := gitInitProbe
	t.Cleanup(func() { gitInitProbe = probe })
	calls := 0
	gitInitProbe = func() (string, bool) {
		calls++
		return probe()
	}
	src := realSkillDir(e, "do-todo")
	for range 3 {
		if n := entryDriftCount(e, home, "do-todo"); n != 0 {
			t.Fatalf("drift count %d", n)
		}
		if _, ok := skillPrint(src, dest, nil); !ok {
			t.Fatal("skill must print")
		}
	}
	if calls != 1 {
		t.Fatalf("git init probe ran %d times, want 1", calls)
	}
}

func TestTUIRefreshReprobesGitInit(t *testing.T) {
	resetGitInit(t)
	probe := gitInitProbe
	t.Cleanup(func() { gitInitProbe = probe })
	var calls atomic.Int32
	gitInitProbe = func() (string, bool) {
		calls.Add(1)
		return "sum", true
	}
	m := newTUIModel(t.TempDir(), t.TempDir(), "", darkPalette)
	for want := int32(1); want <= 3; want++ {
		m.reload()
		m.stores.gitInit().print()
		m.stores.gitInit().print()
		if n := calls.Load(); n != want {
			t.Fatalf("after %d loads the git init probe ran %d times", want, n)
		}
	}
	runGitInit.print()
	runGitInit.print()
	if n := calls.Load(); n != 4 {
		t.Fatalf("the CLI probe ran %d times beside 3 TUI loads, want 4 total", n-3)
	}
}

func TestTUIReloadDoesNotWaitForProbe(t *testing.T) {
	resetGitInit(t)
	probe := gitInitProbe
	t.Cleanup(func() { gitInitProbe = probe })
	started, release := make(chan struct{}), make(chan struct{})
	gitInitProbe = func() (string, bool) {
		close(started)
		<-release
		return "sum", true
	}
	m := newTUIModel(t.TempDir(), t.TempDir(), "", darkPalette)
	m.reload()
	old := m.stores.gitInit()
	go old.print()
	<-started
	reloaded := make(chan struct{})
	go func() {
		m.reload()
		close(reloaded)
	}()
	select {
	case <-reloaded:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("reload waited on the running probe")
	}
	close(release)
	if m.stores.gitInit() == old {
		t.Fatal("reload must give the new load its own probe")
	}
}

func TestGitInitProbeStableAcrossScratchDirs(t *testing.T) {
	template := filepath.Join(t.TempDir(), "template")
	ext := filepath.Join(filepath.Dir(template), "external")
	write(t, ext, "[core]\n\tautocrlf = false\n")
	write(t, filepath.Join(template, "config"), "[include]\n\tpath = "+ext+"\n")
	t.Setenv("GIT_TEMPLATE_DIR", template)
	a, okA := probeGitInit()
	b, okB := probeGitInit()
	if !okA || !okB || a != b {
		t.Fatalf("two probes of unchanged inputs: %q %v, %q %v", a, okA, b, okB)
	}
	write(t, ext, "[core]\n\tautocrlf = input\n")
	if c, ok := probeGitInit(); !ok || c == a {
		t.Fatalf("changed include kept print %q %v", c, ok)
	}
}

func TestSkillPrintMissingSource(t *testing.T) {
	e, home, _, prints := printedSkill(t)
	before := len(printFiles(t, prints))
	t.Chdir(realSkillDir(e, "do-todo"))
	if src := realSkillDir(e, "do-gone"); src != "" {
		t.Fatalf("missing skill resolved to %q", src)
	}
	if n := entryDriftCount(e, home, "do-gone"); n != 1 {
		t.Fatalf("missing source drift count %d, want 1", n)
	}
	gone := manifestEntry{Skills: []string{"do-gone"}, Path: e.Path, SkillPath: e.SkillPath}
	if ok, err := checkDrift(home, []manifestEntry{gone}); err != nil || ok {
		t.Fatalf("checkDrift ok %v err %v, want missing source failure", ok, err)
	}
	if n := len(printFiles(t, prints)); n != before {
		t.Fatalf("missing source wrote fingerprints: %d to %d", before, n)
	}
}

func TestScratchAttributesDefaultPath(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TEMPLATE_DIR", t.TempDir())
	tmp := t.TempDir()
	init := exec.Command("git", "init", "-q", tmp)
	init.Env = gitEnv()
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Setenv("XDG_CONFIG_HOME", "../config")
	var w bytes.Buffer
	if printScratchAttributes(&w, tmp) {
		t.Fatalf("a relative default attributes path must not print, got %q", w.String())
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	w.Reset()
	if !printScratchAttributes(&w, tmp) || !strings.HasPrefix(w.String(), "attributes missing ") {
		t.Fatalf("an absolute missing default must print, got %q", w.String())
	}
}

func TestSkillPrintRefusesUnplainGitPaths(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"relative GIT_CONFIG_GLOBAL": func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", "gitconfig")
		},
		"quoted include": func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[include]\n\tpath = \"local\"\n"))
		},
		"template attributes naming filter": func(t *testing.T) {
			template := t.TempDir()
			write(t, filepath.Join(template, "info", "attributes"), "*.md filter=lfs\n")
			t.Setenv("GIT_TEMPLATE_DIR", template)
		},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			e, home, dest, _ := printedSkill(t)
			set(t)
			resetGitInit(t)
			settle()
			if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); ok {
				t.Fatalf("%s must not print", name)
			}
			if name == "relative GIT_CONFIG_GLOBAL" {
				return
			}
			if n := entryDriftCount(e, home, "do-todo"); n != 0 {
				t.Fatalf("drift count %d", n)
			}
		})
	}
	t.Run("plain include", func(t *testing.T) {
		e, _, dest, _ := printedSkill(t)
		plainInclude(t)
		resetGitInit(t)
		settle()
		if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); !ok {
			t.Fatal("a plain include must print")
		}
	})
}

func TestSkillPrintRefusesFilterAttributes(t *testing.T) {
	e, home, dest, _ := printedSkill(t)
	src := realSkillDir(e, "do-todo")
	clean := filepath.Join(t.TempDir(), "clean")
	write(t, clean, "#!/bin/sh\ncat\n")
	if err := os.Chmod(clean, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[filter \"strip\"]\n\tclean = "+clean+"\n\trequired = true\n"))
	resetGitInit(t)
	write(t, filepath.Join(src, ".gitattributes"), "*.md filter=strip\n")
	for _, d := range entryDests(home, e, "do-todo") {
		if d.LinkTo == "" {
			write(t, filepath.Join(d.Dir, ".gitattributes"), "*.md filter=strip\n")
		}
	}
	settle()
	if ok, err := checkDrift(home, []manifestEntry{e}); err != nil || !ok {
		t.Fatalf("checkDrift ok %v err %v", ok, err)
	}
	if _, ok := skillPrint(src, dest, nil); ok {
		t.Fatal("a skill .gitattributes naming filter= must not print")
	}
	if err := os.Remove(clean); err != nil {
		t.Fatal(err)
	}
	if n := entryDriftCount(e, home, "do-todo"); n == 0 {
		t.Fatal("a removed required clean filter must report drift")
	}
	t.Run("attributes without filter", func(t *testing.T) {
		e, _, dest, _ := printedSkill(t)
		write(t, filepath.Join(dest, ".gitattributes"), "*.md text\n")
		settle()
		if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); !ok {
			t.Fatal("a skill .gitattributes without filter= must print")
		}
	})
	t.Run("mixed case name", func(t *testing.T) {
		e, _, dest, _ := printedSkill(t)
		write(t, filepath.Join(dest, ".GitAttributes"), "*.md filter=strip\n")
		settle()
		if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); ok {
			t.Fatal("a mixed-case .gitattributes naming filter= must not print")
		}
	})
	t.Run("symlinked attributes", func(t *testing.T) {
		e, _, dest, _ := printedSkill(t)
		write(t, filepath.Join(dest, "attrs"), "*.md text\n")
		if err := os.Symlink("attrs", filepath.Join(dest, ".gitattributes")); err != nil {
			t.Fatal(err)
		}
		settle()
		if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); ok {
			t.Fatal("a symlinked .gitattributes must not print")
		}
	})
	t.Run("attributes folder", func(t *testing.T) {
		e, _, dest, _ := printedSkill(t)
		if err := os.Mkdir(filepath.Join(dest, ".gitattributes"), 0o755); err != nil {
			t.Fatal(err)
		}
		settle()
		if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); ok {
			t.Fatal("a .gitattributes folder must not print")
		}
	})
}

func TestSkillPrintKeepsFilterConfig(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[filter \"lfs\"]\n\tclean = git-lfs clean -- %f\n\trequired = true\n"))
	e, _, dest, _ := printedSkill(t)
	if _, ok := skillPrint(realSkillDir(e, "do-todo"), dest, nil); !ok {
		t.Fatal("filter.lfs config without filter= attributes must print")
	}
}
