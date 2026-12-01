package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerTUIRefEditConcurrentConfig(t *testing.T) {
	a, _ := mcpReadFixture(t)
	home := a.Project.Home
	path := userConfigFile(home)
	prior := "[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n"
	write(t, path, prior)
	pin := lockEntryM1{Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}
	lk := lockFile{Components: map[string]lockEntryM1{"demo": pin}}
	if err := writeLock(userConfigDir(home), lk); err != nil {
		t.Fatal(err)
	}
	next := pin
	next.Ref = "next"
	edited := strings.ReplaceAll(prior, "master", "manual")
	err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error { write(t, path, edited); return nil })
	if err == nil || readString(t, path) != edited {
		t.Fatal("concurrent ref edit not preserved", err)
	}
	after, err := readLock(userConfigDir(home))
	if err != nil || after.Components["demo"] != pin {
		t.Fatal(after, err)
	}
}

func TestMCPServerTUIRefEditPreservesConcurrentPins(t *testing.T) {
	for _, changed := range []string{"other", "demo"} {
		t.Run(changed, func(t *testing.T) {
			a, _ := mcpReadFixture(t)
			home := a.Project.Home
			cfg, dir := userConfigFile(home), userConfigDir(home)
			prior := "[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n"
			write(t, cfg, prior)
			pin := lockEntryM1{Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}
			lk := lockFile{Components: map[string]lockEntryM1{"demo": pin}}
			if err := writeLock(dir, lk); err != nil {
				t.Fatal(err)
			}
			next, manual := pin, pin
			next.Ref, manual.Commit = "next", strings.Repeat("c", 40)
			err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
				current, err := readLock(dir)
				if err != nil {
					return err
				}
				current.Components[changed] = manual
				write(t, filepath.Join(dir, "gap.lock"), writeLockTOML(current.Components))
				return nil
			})
			after, readErr := readLock(dir)
			if readErr != nil || after.Components[changed] != manual {
				t.Fatalf("concurrent pin %s was lost: %+v, read: %v, save: %v", changed, after, readErr, err)
			}
			if changed == "demo" {
				if err == nil || readString(t, cfg) != prior {
					t.Fatalf("expected conflict and config rollback, got %v", err)
				}
			} else if err != nil || after.Components["demo"] != next {
				t.Fatalf("selected pin not committed: %+v, %v", after, err)
			}
		})
	}
}

func TestMCPServerTUIRefEditKeepsMatchingConcurrentPair(t *testing.T) {
	a, _ := mcpReadFixture(t)
	home := a.Project.Home
	cfg, dir := userConfigFile(home), userConfigDir(home)
	write(t, cfg, "[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
	pin := lockEntryM1{Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}
	lk := lockFile{Components: map[string]lockEntryM1{"demo": pin}}
	if err := writeLock(dir, lk); err != nil {
		t.Fatal(err)
	}
	next := pin
	next.Ref = "next"
	manual := next
	manual.Commit = strings.Repeat("c", 40)
	err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
		lk.Components["demo"] = manual
		write(t, filepath.Join(dir, "gap.lock"), writeLockTOML(lk.Components))
		return nil
	})
	current, ok, ce := readComponentConfig(readString(t, cfg), "demo")
	after, le := readLock(dir)
	if err == nil || ce != nil || le != nil || !ok || current.Ref != manual.Ref || after.Components["demo"] != manual {
		t.Fatalf("concurrent config/lock pair split: ref=%q lock=%+v errors=%v,%v,%v", current.Ref, after, err, ce, le)
	}
}

func TestMCPServerTUIRefEditChecksOverridesAfterStaging(t *testing.T) {
	a, _ := mcpReadFixture(t)
	home := a.Project.Home
	cfg, dir := userConfigFile(home), userConfigDir(home)
	prior := "[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n"
	write(t, cfg, prior)
	pin := lockEntryM1{Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}
	if err := writeLock(dir, lockFile{Components: map[string]lockEntryM1{"demo": pin}}); err != nil {
		t.Fatal(err)
	}
	registered := t.TempDir()
	if err := recordProject(home, registered); err != nil {
		t.Fatal(err)
	}
	override := projectConfigFile(registered)
	next := pin
	next.Ref = "next"
	err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("gap.lock.%d.tmp", os.Getpid()))); err == nil {
			write(t, override, "[components.demo]\nref = \"manual\"\n")
		}
		return checkSharedRef(home, a.Project.Source, a.Project.Root, "demo", "next")
	})
	if err == nil || !strings.Contains(err.Error(), "selects ref manual") || readString(t, cfg) != prior {
		t.Fatalf("staged lock did not honor override and restore config: %v", err)
	}
	if after, err := readLock(dir); err != nil || after.Components["demo"] != pin {
		t.Fatalf("changed prior pin: %+v, %v", after, err)
	}
}

func TestMCPServerTUIRefRollbackPreservesReplacementRepo(t *testing.T) {
	a, _ := mcpReadFixture(t)
	home := a.Project.Home
	cfg := userConfigFile(home)
	write(t, cfg, "[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n")
	pin := lockEntryM1{Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}
	lk := lockFile{Components: map[string]lockEntryM1{"demo": pin}}
	if err := writeLock(userConfigDir(home), lk); err != nil {
		t.Fatal(err)
	}
	next := pin
	next.Ref = "next"
	replacement := "[components.demo]\nrepo = \"replacement/demo\"\nref = \"next\"\n"
	err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
		write(t, cfg, replacement)
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "left the newer config untouched") || readString(t, cfg) != replacement {
		t.Fatalf("replacement registration not preserved: %s, save: %v", readString(t, cfg), err)
	}
	after, err := readLock(userConfigDir(home))
	if err != nil || after.Components["demo"] != pin {
		t.Fatal(after, err)
	}
}

func TestMCPServerTUIRefEditTransaction(t *testing.T) {
	a, base := mcpReadFixture(t)
	remote := filepath.Join(base, "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"fixture\"\nskills = [\"util-skill\"]\n")
	commit, tree := commitAll(t, remote)
	if _, e := gapGit(t.Context(), remote, "branch", "next", commit); e != nil {
		t.Fatal(e)
	}
	cfg := userConfigFile(a.Project.Home)
	write(t, cfg, fmt.Sprintf("[components.fixture]\nrepo = %q\nref = \"master\"\n", remote))
	if e := writeLock(userConfigDir(a.Project.Home), lockFile{Components: map[string]lockEntryM1{"fixture": {Ref: "master", Commit: commit, Tree: tree}}}); e != nil {
		t.Fatal(e)
	}
	if _, e := gapGit(t.Context(), remote, "pack-refs", "--all"); e != nil {
		t.Fatal(e)
	}
	if got, e := gapGit(t.Context(), remote, "rev-parse", "--verify", "refs/heads/next"); e != nil || got != commit {
		t.Fatal(got, e)
	}
	update := func(ref string) int {
		return run([]string{"update", "--tui-from-ref=master", "--tui-to-ref=" + ref, "--", "fixture"})
	}
	if code := update("missing"); code != 1 {
		t.Fatal("nonexistent ref was accepted")
	}
	cc, _, e := readComponentConfig(readString(t, cfg), "fixture")
	if e != nil || cc.Ref != "master" {
		t.Fatal("rollback", cc, e)
	}
	override := projectConfigFile(a.Project.Root)
	write(t, override, "[components.fixture]\nref = \"master\"\n")
	if code := update("next"); code != 1 {
		t.Fatal("project override accepted")
	}
	after, _, _ := readComponentConfig(readString(t, cfg), "fixture")
	locks, err := readLock(userConfigDir(a.Project.Home))
	if err != nil || after.Ref != "master" || locks.Components["fixture"].Ref != "master" {
		t.Fatal("ref edit changed a pin behind a project override")
	}
	write(t, override, "profile = \"crew\"\n[components.fixture]\nref = \"master\"\n")
	write(t, filepath.Join(a.Project.Source, "profiles", "crew.toml"), "[components.fixture]\nref = \"next\"\n")
	if code := update("next"); code != 0 {
		t.Fatalf("update next: exit %d", code)
	}
	cc, _, e = readComponentConfig(readString(t, cfg), "fixture")
	lk, le := readLock(userConfigDir(a.Project.Home))
	if e != nil || le != nil || cc.Ref != "next" || lk.Components["fixture"].Ref != "next" {
		t.Fatal("commit", cc, lk, e, le)
	}
}
