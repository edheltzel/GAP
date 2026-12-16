package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectoryApplyMixed(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, head := addExternalExample(t, e, false)
	_, gitHead := trackedExample(t, base)
	write(t, filepath.Join(base, "unknown", "SKILL.md"), dirSkillText)
	b := testBatch(t, e, base, directoryOptions{})
	changes := batchChanges(t, b)
	assertAction(t, changes, "local", "update")
	assertAction(t, changes, "util-skill", "update")
	assertAction(t, changes, "unknown", "skipped")
	b.apply(changes)
	for _, p := range []string{"local", "util-skill"} {
		assertAction(t, changes, p, "updated")
	}
	dest := filepath.Join(base, "local")
	if dirGit(t, dest, "rev-parse", "HEAD") != gitHead || dirGit(t, dest, "branch", "--show-current") != "release" || dirGit(t, dest, "status", "--porcelain") != "" {
		t.Fatal("checkout did not fast-forward cleanly")
	}
	raw := readString(t, path)
	if !strings.Contains(raw, head) || !strings.Contains(raw, `"other": {"source":"x/y"}`) || readString(t, filepath.Join(base, "util-skill", "more")) != "v2" {
		t.Fatal(raw)
	}
	again := batchChanges(t, testBatch(t, e, base, directoryOptions{}))
	for _, p := range []string{"local", "util-skill"} {
		assertAction(t, again, p, "current")
	}
}
func TestDirectoryApplyEdited(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, true)
	old := readString(t, path)
	file := filepath.Join(base, "util-skill", "extra")
	write(t, file, "mine")
	b := testBatch(t, e, base, directoryOptions{force: true})
	changes := batchChanges(t, b)
	write(t, file, "later")
	b.apply(changes)
	assertAction(t, changes, "util-skill", "failed")
	if readString(t, file) != "later" || readString(t, path) != old {
		t.Fatal("edit overwritten")
	}
	changes = batchChanges(t, b)
	b.apply(changes)
	c := assertAction(t, changes, "util-skill", "updated")
	if readString(t, filepath.Join(c.backup, "extra")) != "later" {
		t.Fatal("lost backup")
	}
}
func TestDirectoryApplyBackupFailure(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, true)
	old := readString(t, path)
	file := filepath.Join(base, "util-skill", "extra")
	write(t, file, "mine")
	write(t, filepath.Join(e.home, ".gap", "backups"), "occupied")
	b := testBatch(t, e, base, directoryOptions{force: true})
	changes := batchChanges(t, b)
	b.apply(changes)
	assertAction(t, changes, "util-skill", "failed")
	if readString(t, file) != "mine" || readString(t, path) != old {
		t.Fatal("edit overwritten")
	}
}
func TestDirectoryApplyGAP(t *testing.T) {
	for _, mode := range []string{"normal", "strict", "shared"} {
		t.Run(mode, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			quietStdout(t)
			args := []string{e.remote, "-p", "-y", "-a", "codex"}
			if err := runAdd(args); err != nil {
				t.Fatal(err)
			}
			other := t.TempDir()
			if mode == "shared" {
				commitAll(t, e.repo)
				dirGit(t, e.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
				dirGit(t, e.repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
				t.Chdir(other)
				if err := runAdd(args); err != nil {
					t.Fatal(err)
				}
				t.Chdir(e.project)
			}
			path := filepath.Join(userConfigDir(e.home), "gap.lock")
			old := readString(t, path)
			write(t, filepath.Join(e.remote, "skills", "util-skill", "next"), "latest")
			head, _ := commitAll(t, e.remote)
			base := filepath.Join(e.project, ".agents", "skills")
			b := testBatch(t, e, base, directoryOptions{strict: mode == "strict"})
			changes := batchChanges(t, b)
			b.apply(changes)
			if mode == "shared" {
				assertAction(t, changes, "util-skill", "skipped")
			} else {
				assertAction(t, changes, "util-skill", "updated")
				if readString(t, filepath.Join(base, "util-skill", "next")) != "latest" {
					t.Fatal("update missing")
				}
			}
			if mode == "normal" {
				if !strings.Contains(readString(t, path), head) {
					t.Fatal("new commit missing")
				}
				assertAction(t, batchChanges(t, testBatch(t, e, base, directoryOptions{})), "util-skill", "current")
				return
			}
			if readString(t, path) != old {
				t.Fatal("shared or strict lock moved")
			}
			roots := []string{e.project}
			if mode == "shared" {
				roots = append(roots, other)
			}
			for _, root := range roots {
				t.Chdir(root)
				if mode == "shared" {
					if code := run([]string{"sync", "--only", "remote"}); code != 0 {
						t.Fatalf("sync exit %d", code)
					}
				}
				if err := restoreAll("remote"); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(root, ".agents", "skills", "util-skill", "next")); !os.IsNotExist(err) {
					t.Fatal("older lock was not respected")
				}
			}
		})
	}
}
func TestDirectoryAdopt(t *testing.T) {
	for _, scope := range []string{"home", "project"} {
		t.Run(scope, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			base, path, _ := addExternalExample(t, e, scope == "project")
			b := testBatch(t, e, base, directoryOptions{adopt: []string{"util-skill"}})
			changes := batchChanges(t, b)
			b.apply(changes)
			assertAction(t, changes, "util-skill", "adopted")
			if scope == "project" {
				state, err := readState(e.home)
				if err != nil {
					t.Fatal(err)
				}
				names, err := gapSkills(e.home, state)
				if err != nil || len(names) != 0 {
					t.Fatalf("project adoption would uninstall global skills %v: %v", names, err)
				}
			}
			raw := readString(t, path)
			if strings.Contains(raw, "util-skill") || !strings.Contains(raw, "other") {
				t.Fatal(raw)
			}
			if err := restoreAll("adopt-util-skill"); err != nil {
				t.Fatal(err)
			}
			changes = batchChanges(t, testBatch(t, e, base, directoryOptions{}))
			assertAction(t, changes, "util-skill", "update")
		})
	}
}

func TestDirectoryAdoptInterrupted(t *testing.T) {
	if home := os.Getenv("GAP_TEST_INTERRUPTED_ADOPTION"); home != "" {
		e := &utilityEnv{home: home, repo: os.Getenv("GAP_TEST_ADOPT_REPO"), project: os.Getenv("GAP_TEST_ADOPT_PROJECT")}
		b := testBatch(t, e, filepath.Join(home, ".agents", "skills"), directoryOptions{adopt: []string{"util-skill"}})
		b.afterWrite = func(i int) {
			if i == 2 {
				os.Exit(72)
			}
		}
		b.apply(batchChanges(t, b))
		t.Fatal("adoption didn't reach ownership change")
	}
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, false)
	before := readString(t, path)
	cmd := exec.Command(os.Args[0], "-test.run=^TestDirectoryAdoptInterrupted$")
	cmd.Env = append(os.Environ(), "GAP_TEST_INTERRUPTED_ADOPTION="+e.home, "GAP_TEST_ADOPT_REPO="+e.repo, "GAP_TEST_ADOPT_PROJECT="+e.project)
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 72 {
		t.Fatalf("%s: %v", out, err)
	}
	if err := recoverLocalChanges(e.home, false); err != nil {
		t.Fatal(err)
	}
	if readString(t, path) != before || e.exists(".config/gap/gap.toml") || e.exists(".config/gap/gap.lock") || e.exists(".gap/state.json") {
		t.Fatal("partial adoption survived recovery")
	}
	assertAction(t, batchChanges(t, testBatch(t, e, base, directoryOptions{})), "util-skill", "update")
}

func TestDirectoryApplyRename(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, true)
	old := filepath.Join(base, "util-skill")
	hash, err := skillsComputedHash(old)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(base, "alias")
	if err := os.Rename(old, dest); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dest, "SKILL.md")
	write(t, file, setFrontmatterName(readString(t, file), "alias"))
	renamed, err := skillsComputedHash(dest)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(readString(t, path), `"util-skill":{`, `"alias":{"skillName":"util-skill",`, 1)
	write(t, path, strings.Replace(raw, hash, renamed, 1))
	b := testBatch(t, e, base, directoryOptions{})
	changes := batchChanges(t, b)
	b.apply(changes)
	assertAction(t, changes, "alias", "updated")
	got, err := skillsComputedHash(dest)
	if err != nil || !strings.Contains(readString(t, path), got) || !strings.Contains(readString(t, file), "name: alias") {
		t.Fatal("renamed installation or hash lost")
	}
}

func TestDirectoryApplySeparateCopy(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, false)
	before := strings.Replace(readString(t, path), `"util-skill":{`, `"util-skill":{"installMode":"copy",`, 1)
	write(t, path, before)
	write(t, filepath.Join(e.home, ".claude", "skills", "util-skill", "SKILL.md"), dirSkillText)
	for _, opts := range []directoryOptions{{force: true}, {adopt: []string{"util-skill"}, dryRun: true}} {
		c := assertAction(t, batchChanges(t, testBatch(t, e, base, opts)), "util-skill", "skipped")
		if !strings.Contains(c.reason, "shared") || readString(t, path) != before {
			t.Fatal(c.reason)
		}
	}
}

func TestDirectoryApplyRegisteredName(t *testing.T) {
	e := newUtilityEnv(t, "")
	quietStdout(t)
	write(t, filepath.Join(e.remote, "skills", "demo", "SKILL.md"), dirSkillText)
	commitAll(t, e.remote)
	if err := runAdd([]string{e.remote, "-g", "-y", "-a", "codex", "-s", "util-skill"}); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(e.home, ".agents", "skills")
	file := filepath.Join(base, "util-skill", "SKILL.md")
	write(t, file, dirSkillText)
	write(t, filepath.Join(e.remote, "skills", "demo", "SKILL.md"), dirSkillText+"new")
	commitAll(t, e.remote)
	b := testBatch(t, e, base, directoryOptions{})
	changes := batchChanges(t, b)
	b.apply(changes)
	assertAction(t, changes, "util-skill", "skipped")
	if readString(t, file) != dirSkillText {
		t.Fatal("edited skill was replaced by another source")
	}
}
