package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPServerCachedReadOnlyAlias(t *testing.T) {
	for _, spelling := range []string{"SKILL.md", "skill.md"} {
		t.Run(spelling, func(t *testing.T) {
			a, scratch := mcpReadFixture(t)
			dir := filepath.Join(a.Project.Home, "checkout")
			file := filepath.Join(dir, "skill", spelling)
			write(t, file, "---\nname: original\n---\nbody\n")
			if err := os.Chmod(file, 0444); err != nil {
				t.Fatal(err)
			}
			commit, tree := commitAll(t, dir)
			cached, state, err := gapCaptureStore(t.Context(), a.Project.Home, dir, scratch, commit, tree)
			if err != nil || state != storeOK {
				t.Fatal(state, err)
			}
			stage, err := gapRendered(t.Context(), scratch, filepath.Join(cached, "skill"), manifestEntry{From: map[string]string{"alias": "original"}}, "alias", skillDest{})
			if err != nil {
				t.Fatal(err)
			}
			_, canonicalErr := os.Stat(filepath.Join(dir, "skill", "SKILL.md"))
			file = filepath.Join(stage, spelling)
			info, err := os.Stat(file)
			if err != nil || info.Mode().Perm() != 0444 || strings.Contains(readString(t, file), "name: alias\n") != (canonicalErr == nil) {
				t.Fatal(info, err, readString(t, file))
			}
		})
	}
}

func TestMCPServerReusedStoreBeforeLock(t *testing.T) {
	for _, when := range []string{"before lock", "in flight", "after lock"} {
		t.Run(when, func(t *testing.T) {
			a, base := mcpReadFixture(t)
			p := a.Project
			write(t, filepath.Join(p.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
			remote := filepath.Join(base, "remote")
			writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n")
			commit, tree := commitAll(t, remote)
			store := storePath(p.Home, "demo", commit)
			if err := os.CopyFS(store, os.DirFS(remote)); err != nil {
				t.Fatal(err)
			}
			a.fetch = func(ctx context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
				return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, os.CopyFS(dir, os.DirFS(remote))
			}
			r := executeGapMutation(t.Context(), gapMutationRequest{Home: p.Home, ID: "reused-store-before-lock", Operation: "update", Allowed: true, Confirm: true}, func(ctx context.Context) (gapMutationPlan, error) {
				plan, err := a.manage(ctx, gapManageInput{Operation: "update", PackageID: "demo"}, false)
				if err != nil {
					t.Fatal(err)
				}
				barrier := gapMutationStep{Name: "fixture barrier", Apply: func(context.Context) (bool, error) {
					if when != "after lock" {
						return false, os.Rename(store, filepath.Join(base, "removed"))
					}
					write(t, filepath.Join(store, "skills", "util-skill", "SKILL.md"), "changed")
					return false, nil
				}}
				if when == "before lock" {
					plan.Steps = append([]gapMutationStep{barrier}, plan.Steps...)
				} else if when == "in flight" {
					lock := &plan.Steps[len(plan.Steps)-1]
					apply := lock.Apply
					lock.Apply = func(ctx context.Context) (bool, error) {
						if _, err := barrier.Apply(ctx); err != nil {
							t.Fatal(err)
						}
						return apply(ctx)
					}
				} else {
					plan.Steps = append(plan.Steps, barrier)
				}
				return plan, nil
			})
			if when == "after lock" {
				if r.State != "partial" || !r.Mutated {
					t.Fatalf("changed store at finalization: %+v", r)
				}
				return
			}
			if r.Code != codeChanged || r.Mutated {
				t.Fatalf("lock accepted missing store: %+v", r)
			}
			if _, err := os.Stat(filepath.Join(p.Source, "gap.lock")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}

func TestMCPServerCapturedCommandOwner(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := a.Project
	global := filepath.Join(p.Source, "global", "commands", "util-cmd.md")
	write(t, global, "policy command")
	write(t, filepath.Join(p.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\ncommands = [\"commands/util-cmd.md\"]\n")
	commit, tree := commitAll(t, remote)
	pin := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
	if err := writeLock(p.Source, lockFile{Components: map[string]lockEntryM1{"demo": pin}}); err != nil {
		t.Fatal(err)
	}
	head, _ := commitAll(t, p.Source)
	for _, args := range [][]string{{"update-ref", "refs/remotes/origin/master", head}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}} {
		if _, err := gapGit(t.Context(), p.Source, args...); err != nil {
			t.Fatal(err)
		}
	}
	a.fetch = func(ctx context.Context, dir string, _ component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		if err := os.Remove(global); err != nil {
			t.Fatal(err)
		}
		return pin, os.CopyFS(dir, os.DirFS(remote))
	}
	plan, err := a.manage(t.Context(), gapManageInput{Operation: "sync", Only: []string{"demo"}}, false)
	if plan.Cleanup != nil {
		defer plan.Cleanup()
	}
	if err == nil || !strings.Contains(err.Error(), "published by both") {
		t.Fatalf("captured command conflict: %v", err)
	}
}

func TestMCPServerPinOnlyCommandCase(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := a.Project
	write(t, filepath.Join(p.Source, "gap.toml"), "schema = \"2\"\n[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
	write(t, filepath.Join(p.Source, "global", "commands", "Guide.md"), "global")
	dest := commandDests(p.Home, "probe.md")[0]
	write(t, dest, "fixture")
	_, statErr := os.Stat(filepath.Join(filepath.Dir(dest), "PROBE.md"))
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\ncommands = [\"commands/guide.md\"]\n")
	write(t, filepath.Join(remote, "commands", "guide.md"), "package")
	commit, tree := commitAll(t, remote)
	a.fetch = func(ctx context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		return lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}, os.CopyFS(dir, os.DirFS(remote))
	}
	plan, err := a.manage(t.Context(), gapManageInput{Operation: "update", PackageID: "demo"}, false)
	if plan.Cleanup != nil {
		defer plan.Cleanup()
	}
	if statErr == nil && (err == nil || !strings.Contains(err.Error(), "published by both")) || os.IsNotExist(statErr) && err != nil {
		t.Fatal("case comparison", statErr, err)
	}
}

func TestMCPServerSharedRefChecksRegisteredProject(t *testing.T) {
	for _, timing := range []string{"before", "during fetch", "source changed"} {
		t.Run(timing, func(t *testing.T) {
			a, base := mcpReadFixture(t)
			p := a.Project
			remote := filepath.Join(base, "remote")
			writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"fixture\"\nskills = [\"util-skill\"]\n")
			commit, tree := commitAll(t, remote)
			if _, err := gapGit(t.Context(), remote, "branch", "next", commit); err != nil {
				t.Fatal(err)
			}
			cfg := userConfigFile(p.Home)
			original := fmt.Sprintf("[components.fixture]\nrepo = %q\nref = \"master\"\nload = \"project\"\n", remote)
			write(t, cfg, original)
			pin := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
			if err := writeLock(userConfigDir(p.Home), lockFile{Components: map[string]lockEntryM1{"fixture": pin}}); err != nil {
				t.Fatal(err)
			}
			other := filepath.Join(base, "other")
			override := "[components.fixture]\nref = \"master\"\n"
			wantConfig, wantError := original, other
			if timing == "before" {
				write(t, projectConfigFile(other), override)
			} else {
				write(t, projectConfigFile(other), "")
				realGit, err := exec.LookPath("git")
				if err != nil {
					t.Fatal(err)
				}
				shim := filepath.Join(base, "bin", "git")
				write(t, shim, "#!/bin/sh\nfor arg do\n if [ \"$arg\" = ls-remote ]; then printf '%s' \"$FIXTURE_OVERRIDE\" > \"$FIXTURE_CONFIG\"; fi\ndone\nexec \"$FIXTURE_GIT\" \"$@\"\n")
				if err := os.Chmod(shim, 0700); err != nil {
					t.Fatal(err)
				}
				if timing == "source changed" {
					wantConfig, wantError = strings.ReplaceAll(original, remote, filepath.Join(base, "replacement")), "source"
					t.Setenv("FIXTURE_OVERRIDE", wantConfig)
					t.Setenv("FIXTURE_CONFIG", cfg)
				} else {
					t.Setenv("FIXTURE_OVERRIDE", override)
					t.Setenv("FIXTURE_CONFIG", projectConfigFile(other))
				}
				t.Setenv("FIXTURE_GIT", realGit)
				t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
			}
			if err := writeProjects(p.Home, []projectRecord{{Root: other}}); err != nil {
				t.Fatal(err)
			}
			err := updateSelectedRef("fixture", "master", "next")
			if err == nil || !strings.Contains(err.Error(), wantError) {
				t.Fatalf("conflicting project not identified: %v", err)
			}
			lk, err := readLock(userConfigDir(p.Home))
			if err != nil || lk.Components["fixture"] != pin || readString(t, cfg) != wantConfig {
				t.Fatal(lk, err)
			}
		})
	}
}

func TestMCPManageUpgradeRecordsSkillTrees(t *testing.T) {
	a, base := mcpReadFixture(t)
	p := a.Project
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n")
	write(t, filepath.Join(remote, "skills", "util-skill", "nested", "child", "SKILL.md"), "---\nname: child\ndescription: nested\n---\nchild\n")
	first, firstTree := commitAll(t, remote)
	write(t, filepath.Join(remote, "skills", "util-skill", "SKILL.md"), "---\nname: util-skill\ndescription: test\n---\nupdated\n")
	second, secondTree := commitAll(t, remote)
	write(t, userConfigFile(p.Home), "[components.demo]\nrepo = \""+remote+"\"\nref = \"master\"\n")
	old := lockEntryM1{Ref: "master", Commit: first, Tree: firstTree}
	if err := writeLock(userConfigDir(p.Home), lockFile{Components: map[string]lockEntryM1{"demo": old}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureStore(p.Home, component{ID: "demo", Repo: remote, Ref: "master"}, old); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(p.Home, ".agents", "skills", "util-skill")
	if err := os.CopyFS(dest, os.DirFS(filepath.Join(storePath(p.Home, "demo", first), "skills", "util-skill"))); err != nil {
		t.Fatal(err)
	}
	if err := writeState(p.Home, stateFile{Components: map[string]stateEntry{"demo": {Installed: first, Skills: []string{"util-skill"}, SkillCopies: map[string]string{"util-skill": first}}}}); err != nil {
		t.Fatal(err)
	}
	a.fetch = func(ctx context.Context, dir string, _ component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
		return lockEntryM1{Ref: "master", Commit: second, Tree: secondTree}, os.CopyFS(dir, os.DirFS(remote))
	}
	r := executeGapMutation(t.Context(), gapMutationRequest{Home: p.Home, ID: "manage-upgrade-trees", Operation: "update", Allowed: true, Confirm: true}, func(ctx context.Context) (gapMutationPlan, error) {
		return a.manage(ctx, gapManageInput{Operation: "update", PackageID: "demo"}, false)
	})
	if r.Code != "" || r.State != "committed" {
		t.Fatalf("manage upgrade: %+v", r)
	}
	state, err := readState(p.Home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["demo"]
	for _, dir := range skillDirs(p.Home, "util-skill") {
		key := realOr(dir)
		tree, err := treeHash(dir)
		if err != nil {
			t.Fatal(err)
		}
		if entry.DestTrees[key] != tree {
			t.Fatalf("destTrees[%s] = %q, want %q", key, entry.DestTrees[key], tree)
		}
		nested, err := nestedTrees(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(nested) == 0 || !reflect.DeepEqual(entry.DestNested[key], nested) {
			t.Fatalf("destNested[%s] = %v, want %v", key, entry.DestNested[key], nested)
		}
	}
}

func TestMCPDestKeyMatchesTheInstalledPath(t *testing.T) {
	real := canonicalRoot(t.TempDir())
	linked := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(linked, "skills", "util-skill")
	if got, want := gapDestKey(dest), filepath.Join(real, "skills", "util-skill"); got != want {
		t.Fatalf("key for a missing destination = %q, want %q", got, want)
	}
	if err := os.MkdirAll(filepath.Join(real, "elsewhere"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(real, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(real, "elsewhere"), filepath.Join(real, "skills", "util-skill")); err != nil {
		t.Fatal(err)
	}
	if got, want := gapDestKey(dest), filepath.Join(real, "skills", "util-skill"); got != want {
		t.Fatalf("key for a linked destination = %q, want %q", got, want)
	}
	if err := os.Remove(filepath.Join(real, "skills", "util-skill")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(real, "skills", "util-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := gapDestKey(dest), realOr(dest); got != want {
		t.Fatalf("key for an installed destination = %q, want %q", got, want)
	}
}

func TestMCPServerFixturesIgnoreSystemGit(t *testing.T) {
	a, base := mcpReadFixture(t)
	cfg := filepath.Join(base, "system.gitconfig")
	write(t, cfg, "[fixture]\n\tleaked = yes\n")
	t.Setenv("GIT_CONFIG_SYSTEM", cfg)
	if got, _ := git(a.Project.Root, "config", "--get", "fixture.leaked"); got != "" {
		t.Fatalf("system git config leaked: %s", got)
	}
}
