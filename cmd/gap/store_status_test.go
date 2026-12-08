package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestStatusPipedMissingStoreUnchanged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	isolateHarnesses(t)
	repo, commit := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	if err := os.RemoveAll(storePath(home, "echo", commit)); err != nil {
		t.Fatal(err)
	}
	var code int
	out, stderr := captureStd(t, func() { code = run([]string{"status"}) })
	want := fmt.Sprintf("echo ref=master commit=%s store=missing\nNext\n  gap sync    fetch each missing source checkout and install it\n", commit[:7]) + noHarnessLines()
	if code != 1 || out != want || stderr != "" {
		t.Fatalf("piped status: exit=%d\ngot  %q\nwant %q\nstderr %q", code, out, want, stderr)
	}
}

func TestStatusTerminalRestoreHint(t *testing.T) {
	rows := []statusRow{
		{id: "do-skills", ref: "master", commit: "bb80228", store: storeOK, drifted: 1, skills: [][]string{{"do-todo", "drift=2"}}},
		{id: "echo", ref: "v0.13.0", commit: "f800126", store: storeOK, skills: [][]string{{"echo-voice", "drift=0"}}},
	}
	var buf bytes.Buffer
	ttyReport(&buf).statusSummary(rows)
	plain := ansi.Strip(buf.String())
	if !strings.Contains(plain, "  gap restore do-skills   replace drifted copies from the locked store\n") || strings.Contains(plain, "gap restore echo") {
		t.Fatalf("terminal status must name gap restore for drifted components only:\n%s", plain)
	}
	if !strings.HasSuffix(plain, "2 packages, 1 with drift, 0 store problems\n") {
		t.Fatalf("terminal status lost its summary line:\n%s", plain)
	}
}

func TestStatusNextAlignsOnTerminal(t *testing.T) {
	steps := []string{
		"gap pin echo@master    create the missing lock entry",
		"gap sync    fetch each missing source checkout and install it",
	}
	var buf bytes.Buffer
	ttyReport(&buf).next(steps...)
	want := "Next\n" +
		"  gap pin echo@master   create the missing lock entry\n" +
		"  gap sync              fetch each missing source checkout and install it\n"
	if got := ansi.Strip(buf.String()); got != want {
		t.Fatalf("terminal next steps not aligned:\ngot  %q\nwant %q", got, want)
	}
	buf.Reset()
	newReport(&buf).next(steps...)
	if want := "Next\n  " + steps[0] + "\n  " + steps[1] + "\n"; buf.String() != want {
		t.Fatalf("piped next steps changed:\ngot  %q\nwant %q", buf.String(), want)
	}
}

func TestStatusPreservesSourceAndStore(t *testing.T) {
	for _, packed := range []bool{false, true} {
		t.Run(fmt.Sprintf("packed=%t", packed), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			isolateHarnesses(t)
			repo, commit := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
			t.Chdir(repo)
			sourceRootFor = repo
			t.Cleanup(func() { sourceRootFor = "" })
			store := storePath(home, "echo", commit)
			if packed {
				if _, err := git(store, "repack", "-ad"); err != nil {
					t.Fatal(err)
				}
			}
			stamp := time.Unix(946684800, 0)
			if err := filepath.Walk(filepath.Join(store, ".git", "objects"), func(path string, info os.FileInfo, err error) error {
				if err != nil || info.IsDir() {
					return err
				}
				return os.Chtimes(path, stamp, stamp)
			}); err != nil {
				t.Fatal(err)
			}
			type fileState struct {
				mode  os.FileMode
				mtime time.Time
				body  string
			}
			snapshot := func() map[string]fileState {
				t.Helper()
				files := map[string]fileState{}
				for _, root := range []string{home, repo} {
					if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
						if err != nil {
							return err
						}
						state := fileState{mode: info.Mode(), mtime: info.ModTime()}
						if !info.IsDir() {
							body, err := os.ReadFile(path)
							if err != nil {
								return err
							}
							state.body = string(body)
						}
						files[path] = state
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				}
				return files
			}
			before := snapshot()
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"status"}) })
			want := fmt.Sprintf("echo ref=master commit=%s store=ok\n", commit[:7]) + noHarnessLines()
			if code != 0 || out != want || stderr != "" {
				t.Fatalf("healthy status: exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			after := snapshot()
			for path, state := range before {
				if after[path] != state {
					t.Errorf("status changed %s: mtime %s -> %s", path, state.mtime, after[path].mtime)
				}
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatal("status must preserve source and store contents, modes, and timestamps")
			}
		})
	}
}

func TestStatusGroupsComponentSkills(t *testing.T) {
	home, repo, remote := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	isolateHarnesses(t)
	t.Chdir(repo)
	commit, tree := gitFixture(t, remote, "skill\n")
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	config := "schema = \"2\"\n"
	lock := lockFile{Components: map[string]lockEntryM1{}}
	for _, id := range []string{"alpha", "beta", "zeta"} {
		names := "[\"do-todo\"]"
		if id == "zeta" {
			names = "[]"
		}
		config += fmt.Sprintf("[components.%s]\nrepo = %q\nref = \"master\"\nnames = %s\n", id, remote, names)
		if id == "beta" {
			config += "[components.beta.skills.do-todo]\nload = \"project\"\n[components.beta.skills.do-todo.when]\nfiles = [\"gap.toml\"]\n"
		}
		pin := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
		lock.Components[id] = pin
		if _, err := ensureStore(home, component{ID: id, Repo: remote}, pin); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(repo, "gap.toml"), config)
	if err := writeLock(repo, lock); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, repo, "project skill\n")
	for _, dir := range skillDirs(home, "do-todo") {
		write(t, filepath.Join(dir, "SKILL.md"), "skill\n")
	}
	write(t, filepath.Join(repo, ".agents", "skills", "do-todo", "SKILL.md"), "skill\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	out, stderr := captureStd(t, func() {
		if code := run([]string{"status"}); code != 1 {
			t.Errorf("status with one missing project copy exit=%d, want 1", code)
		}
	})
	want := fmt.Sprintf("alpha ref=master commit=%s store=ok\nbeta ref=master commit=%s store=ok\n  do-todo drift=1\nzeta ref=master commit=%s store=ok\n", commit[:7], commit[:7], commit[:7]) + noHarnessLines()
	if out != want || stderr != "" {
		t.Fatalf("skills must follow their component headers:\ngot %q\nwant %q\nstderr %s", out, want, stderr)
	}
}

func TestStatusStoreStates(t *testing.T) {
	for _, tc := range []struct {
		name, state, hint string
		code              int
	}{
		{"clean", "ok", "", 0},
		{"changed", "changed", "inspect local changes first", 1},
		{"missing", "missing", "fetch each missing source checkout", 1},
		{"unpinned", "unpinned", "gap pin echo@master", 1},
		{"invalid", "", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			repo, commit := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
			sourceRootFor = repo
			t.Cleanup(func() { sourceRootFor = "" })
			store := storePath(home, "echo", commit)
			switch tc.name {
			case "changed":
				write(t, filepath.Join(store, "scripts", "echo-doctor"), "changed\n")
			case "missing":
				if err := os.RemoveAll(store); err != nil {
					t.Fatal(err)
				}
			case "unpinned":
				if err := writeLock(repo, lockFile{Components: map[string]lockEntryM1{}}); err != nil {
					t.Fatal(err)
				}
			case "invalid":
				if err := os.RemoveAll(filepath.Join(store, ".git")); err != nil {
					t.Fatal(err)
				}
			}
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"status"}) })
			if code != tc.code {
				t.Fatalf("exit=%d want=%d\n%s\n%s", code, tc.code, out, stderr)
			}
			if tc.name == "invalid" {
				if !strings.Contains(stderr, "reading store") || strings.Contains(out, "store=missing") {
					t.Fatalf("invalid checkout misreported: %s\n%s", out, stderr)
				}
				return
			}
			if !strings.Contains(out, "store="+tc.state+"\n") {
				t.Fatalf("missing state %s: %s", tc.state, out)
			}
			if tc.hint != "" && !strings.Contains(out, tc.hint) {
				t.Fatalf("missing hint %q: %s", tc.hint, out)
			}
			if tc.code == 0 && strings.Contains(out, "Next") {
				t.Fatalf("healthy store showed repair advice: %s", out)
			}
			out, stderr = captureStd(t, func() { code = run([]string{"doctor"}) })
			if code != tc.code {
				t.Fatalf("doctor exit=%d want=%d: %s\n%s", code, tc.code, out, stderr)
			}
			if tc.state == "missing" || tc.state == "changed" {
				if !strings.Contains(out, "locked source checkout "+tc.state) || strings.Contains(out, "fixture-ok") {
					t.Fatalf("doctor misreported store: %s", out)
				}
			}
			if tc.state == "unpinned" && !strings.Contains(out, "gap pin echo@master") {
				t.Fatalf("doctor omitted pin command: %s", out)
			}
		})
	}
}

func TestListStoreCheckMatchesSync(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	remote := filepath.Join(t.TempDir(), "remote")
	write(t, filepath.Join(remote, "skills", "global", "core", "do-todo", "SKILL.md"), "todo\n")
	write(t, filepath.Join(remote, ".gitignore"), "dist/\n")
	child := filepath.Join(t.TempDir(), "child")
	gitFixture(t, child, "child\n")
	grandchild := filepath.Join(t.TempDir(), "grandchild")
	grandchildPin, _ := gitFixture(t, grandchild, "grandchild\n")
	if _, err := git(child, "submodule", "add", grandchild, "deps/grandchild"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(child, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-qm", "pin nested submodule"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(remote, "init", "-q", "-b", "master"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(remote, "submodule", "add", child, "deps/child"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(remote, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(remote, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-qm", "ignore build output and pin a submodule"); err != nil {
		t.Fatal(err)
	}
	commit, err := git(remote, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := git(remote, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := ensureStore(home, component{ID: "util", Repo: remote, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "dist", "built.js"), "built\n")
	syncState, syncErr := storeState(dir, tree)
	listState, listErr := gapStoreCheck(t.Context(), dir, tree)
	if syncErr != nil || syncState != storeOK {
		t.Fatalf("sync store check = %q %v, want ok", syncState, syncErr)
	}
	if listErr != nil || listState != syncState {
		t.Fatalf("gap list store check = %q %v, want %q like sync", listState, listErr, syncState)
	}
	if _, err := git(dir, "submodule", "update", "--init", "--recursive"); err != nil {
		t.Fatal(err)
	}
	syncState, syncErr = storeState(dir, tree)
	listState, listErr = gapStoreCheck(t.Context(), dir, tree)
	if syncErr != nil || syncState != storeOK {
		t.Fatalf("sync store check with a checked-out submodule = %q %v, want ok", syncState, syncErr)
	}
	if listErr != nil || listState != syncState {
		t.Fatalf("gap list store check with a checked-out submodule = %q %v, want %q like sync", listState, listErr, syncState)
	}
	childDir := filepath.Join(dir, "deps", "child")
	grandchildDir := filepath.Join(childDir, "deps", "grandchild")
	t.Run("staged moved nested submodule", func(t *testing.T) {
		if _, err := git(grandchildDir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "--allow-empty", "-m", "move the nested submodule"); err != nil {
			t.Fatal(err)
		}
		if _, err := git(childDir, "add", "--", "deps/grandchild"); err != nil {
			t.Fatal(err)
		}
		listState, listErr := gapStoreCheck(t.Context(), dir, tree)
		if listErr != nil || listState != storeChanged {
			t.Fatalf("gap list store check with a staged nested submodule move = %q %v, want changed", listState, listErr)
		}
	})
	if _, err := git(grandchildDir, "checkout", "--detach", grandchildPin); err != nil {
		t.Fatal(err)
	}
	if _, err := git(childDir, "add", "--", "deps/grandchild"); err != nil {
		t.Fatal(err)
	}
	if _, err := git(childDir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "--allow-empty", "-m", "move the submodule"); err != nil {
		t.Fatal(err)
	}
	syncState, syncErr = storeState(dir, tree)
	listState, listErr = gapStoreCheck(t.Context(), dir, tree)
	if syncErr != nil || syncState != storeChanged {
		t.Fatalf("sync store check with a moved submodule = %q %v, want changed", syncState, syncErr)
	}
	if listErr != nil || listState != syncState {
		t.Fatalf("gap list store check with a moved submodule = %q %v, want %q like sync", listState, listErr, syncState)
	}
	t.Run("staged moved submodule", func(t *testing.T) {
		if _, err := git(dir, "add", "--", "deps/child"); err != nil {
			t.Fatal(err)
		}
		syncState, syncErr := storeState(dir, tree)
		if syncErr != nil || syncState != storeChanged {
			t.Fatalf("sync store check with a staged submodule move = %q %v, want changed", syncState, syncErr)
		}
		index := filepath.Join(dir, ".git", "index")
		before := readString(t, index)
		listState, listErr := gapStoreCheck(t.Context(), dir, tree)
		if readString(t, index) != before {
			t.Fatal("gap list rewrote the store index")
		}
		if listErr != nil || listState != syncState {
			t.Fatalf("gap list store check with a staged submodule move = %q %v, want %q like sync", listState, listErr, syncState)
		}
	})
}
