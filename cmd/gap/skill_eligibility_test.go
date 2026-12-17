package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func batchChanges(t *testing.T, b *skillBatch) []*skillChange {
	t.Helper()
	r, err := os.OpenRoot(b.base)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	rows, err := directoryInventory(r)
	if err != nil {
		t.Fatal(err)
	}
	return b.changes(rows)
}
func assertAction(t *testing.T, changes []*skillChange, path, want string) *skillChange {
	t.Helper()
	for _, c := range changes {
		if c.path == path {
			if c.action != want {
				t.Fatalf("%s: got %s %s, want %s", path, c.action, c.reason, want)
			}
			return c
		}
	}
	t.Fatalf("missing %s", path)
	return nil
}
func TestDirectoryEligibilityChanges(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, _, _ := addExternalExample(t, e, false)
	dest := filepath.Join(base, "util-skill")
	b := testBatch(t, e, base, directoryOptions{override: true})
	assertAction(t, batchChanges(t, b), "util-skill", "update")
	for _, file := range []string{"node_modules/a", "note", "extra/SKILL.md"} {
		write(t, filepath.Join(dest, file), dirSkillText)
		assertAction(t, batchChanges(t, b), "util-skill", "skipped")
		if err := os.RemoveAll(filepath.Join(dest, strings.Split(file, "/")[0])); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{dest, filepath.Join(dest, "SKILL.md")} {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, st.Mode().Perm()^0020); err != nil {
			t.Fatal(err)
		}
		assertAction(t, batchChanges(t, b), "util-skill", "skipped")
		if err := os.Chmod(path, st.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("SKILL.md", filepath.Join(dest, "link")); err != nil {
		t.Fatal(err)
	}
	assertAction(t, batchChanges(t, b), "util-skill", "skipped")
	b.force = true
	assertAction(t, batchChanges(t, b), "util-skill", "update")
	write(t, filepath.Join(dest, "child", "SKILL.md"), dirSkillText)
	assertAction(t, batchChanges(t, b), "util-skill", "skipped")
}
func TestDirectoryEligibilityStaged(t *testing.T) {
	e := newUtilityEnv(t, "")
	trackedExample(t, e.project)
	b := testBatch(t, e, e.project, directoryOptions{strict: true})
	assertAction(t, batchChanges(t, b), "local", "update")
	dir := filepath.Join(e.project, "local")
	write(t, filepath.Join(dir, "SKILL.md"), dirSkillText+"edit")
	dirGit(t, dir, "add", "SKILL.md")
	write(t, filepath.Join(dir, "SKILL.md"), dirSkillText)
	assertAction(t, batchChanges(t, b), "local", "skipped")
}
func TestDirectoryEligibilityScope(t *testing.T) {
	for _, scope := range []string{"linked", "copies", "projects", "sibling", "registry"} {
		t.Run(scope, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			quietStdout(t)
			args := []string{e.remote, "-g", "-y", "-a", "codex"}
			root := e.home
			if scope == "copies" {
				args = addGlobalArgs(e.remote)
			}
			if scope == "projects" {
				args = []string{e.remote, "-p", "-y", "-a", "codex"}
				root = e.project
			}
			if scope == "sibling" {
				write(t, filepath.Join(e.remote, "skills", "demo", "SKILL.md"), dirSkillText)
				commitAll(t, e.remote)
			}
			if err := runAdd(args); err != nil {
				t.Fatal(err)
			}
			if scope == "projects" {
				t.Chdir(t.TempDir())
				if err := runAdd(args); err != nil {
					t.Fatal(err)
				}
				t.Chdir(e.project)
			}
			if scope == "registry" {
				write(t, filepath.Join(e.home, ".gap", "projects.json"), "malformed")
			}
			base := filepath.Join(root, ".agents", "skills")
			if scope == "sibling" {
				write(t, filepath.Join(base, "demo", "more"), "local")
			}
			write(t, filepath.Join(e.remote, "skills", "util-skill", "more"), "update")
			commitAll(t, e.remote)
			want := "skipped"
			if scope == "linked" {
				want = "update"
			}
			b := testBatch(t, e, base, directoryOptions{force: scope != "sibling", override: true})
			changes := batchChanges(t, b)
			c := assertAction(t, changes, "util-skill", want)
			if scope == "sibling" {
				assertAction(t, changes, "demo", "skipped")
				b.force = true
				changes = batchChanges(t, b)
				assertAction(t, changes, "demo", "update")
				assertAction(t, changes, "util-skill", "update")
			}
			if want == "skipped" && scope != "registry" && !strings.Contains(c.reason, "shared") {
				t.Fatal(c.reason)
			}
		})
	}
}
