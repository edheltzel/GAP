package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testBatch(t *testing.T, e *utilityEnv, base string, opts directoryOptions) *skillBatch {
	t.Helper()
	b := &skillBatch{home: e.home, project: e.project, repo: e.repo, base: base, scratch: t.TempDir(), directoryOptions: opts}
	if err := b.load(); err != nil {
		t.Fatal(err)
	}
	return b
}
func dirGit(t *testing.T, path string, args ...string) string {
	t.Helper()
	s, err := skillGit(path, args...)
	if err != nil {
		t.Fatal(args, err)
	}
	return s
}
func installedRow(t *testing.T, base, name string) directorySkill {
	t.Helper()
	r, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	rows, err := directoryInventory(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.path == name {
			return row
		}
	}
	t.Fatalf("missing %s in %v", name, rows)
	return directorySkill{}
}
func trackedExample(t *testing.T, base string) (string, string) {
	t.Helper()
	remote := t.TempDir()
	write(t, filepath.Join(remote, "SKILL.md"), dirSkillText)
	commitAll(t, remote)
	dirGit(t, remote, "checkout", "-qb", "release")
	dirGit(t, remote, "clone", "--quiet", "--", remote, filepath.Join(base, "local"))
	write(t, filepath.Join(remote, "SKILL.md"), dirSkillText+"new")
	head, _ := commitAll(t, remote)
	return remote, head
}
func addExternalExample(t *testing.T, e *utilityEnv, project bool) (string, string, string) {
	t.Helper()
	base, path, version, field := e.home, skillLockPath(e.home), 3, "skillFolderHash"
	if project {
		base = e.project
		path = filepath.Join(base, "skills-lock.json")
		version = 2
		field = "computedHash"
	}
	dest := filepath.Join(base, ".agents", "skills")
	dir := filepath.Join(e.remote, "skills", "util-skill")
	write(t, filepath.Join(dest, "util-skill", "SKILL.md"), readString(t, filepath.Join(dir, "SKILL.md")))
	old := dirGit(t, e.remote, "rev-parse", "HEAD")
	hash := dirGit(t, e.remote, "rev-parse", "HEAD:skills/util-skill")
	if project {
		hash, _ = skillsComputedHash(dir)
	}
	raw := fmt.Sprintf(`{"version":%d,"skills":{"util-skill":{"source":%q,"sourceType":"local","skillPath":"skills/util-skill/SKILL.md","commit":%q,"%s":%q},"other": {"source":"x/y"}},"extra":true}`, version, e.remote, old, field, hash)
	write(t, path, raw)
	write(t, filepath.Join(dir, "more"), "v2")
	head, _ := commitAll(t, e.remote)
	return dest, path, head
}
func TestDirectoryOriginExternal(t *testing.T) {
	for _, project := range []bool{false, true} {
		t.Run(fmt.Sprint(project), func(t *testing.T) {
			e := newUtilityEnv(t, "")
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			base, path, head := addExternalExample(t, e, project)
			row := installedRow(t, base, "util-skill")
			raw := readString(t, path)
			o := testBatch(t, e, base, directoryOptions{}).origin(row)
			if o.reason != "" || o.target.commit != head || o.lockPath != path || readString(t, path) != raw {
				t.Fatalf("%+v", o)
			}
			for _, bad := range []string{"{", strings.Replace(raw, `"skills":`, `"skills":{},"skills":`, 1), strings.Replace(raw, "skills/util-skill", "../other", 1)} {
				write(t, path, bad)
				if o := testBatch(t, e, base, directoryOptions{}).origin(row); o.reason == "" {
					t.Fatal(bad)
				}
			}
			if o := testBatch(t, e, base, directoryOptions{strict: true}).origin(row); !strings.Contains(o.reason, "repository") {
				t.Fatal(o.reason)
			}
		})
	}
}
func TestDirectoryOriginTracking(t *testing.T) {
	e := newUtilityEnv(t, "")
	remote, head := trackedExample(t, e.project)
	dest := filepath.Join(e.project, "local")
	old := dirGit(t, dest, "rev-parse", "HEAD")
	b := testBatch(t, e, e.project, directoryOptions{strict: true})
	o := b.origin(installedRow(t, e.project, "local"))
	if o.reason != "" || o.target.commit != head || o.target.ref != "release" || dirGit(t, dest, "rev-parse", "HEAD") != old {
		t.Fatalf("%+v", o)
	}
	write(t, filepath.Join(e.remote, "copy", "SKILL.md"), dirSkillText)
	dirGit(t, e.remote, "remote", "add", "origin", remote)
	b.base = e.remote
	if o := b.origin(installedRow(t, e.remote, "copy")); !strings.Contains(o.reason, "repository") {
		t.Fatal(o.reason)
	}
	dirGit(t, remote, "tag", "release")
	for _, ref := range []string{"release", "refs/tags/release", old, "absent"} {
		if b.fetch(remote, ref).err == nil {
			t.Fatal(ref)
		}
	}
	if b.fetch(filepath.Join(e.project, "nonexistent"), "master").err == nil {
		t.Fatal("accepted missing remote")
	}
}
func TestDirectoryOriginHeldAlias(t *testing.T) {
	e := newUtilityEnv(t, "")
	quietStdout(t)
	dirGit(t, e.remote, "checkout", "-qb", "release")
	if err := runAdd([]string{e.remote, "--rename", "renamed", "-g", "-y", "-a", "codex"}); err != nil {
		t.Fatal(err)
	}
	p := userConfigFile(e.home)
	write(t, p, strings.Replace(readString(t, p), "[components.remote]", "[components.remote]\npin = true", 1))
	base := filepath.Join(e.home, ".agents", "skills")
	row := installedRow(t, base, "renamed")
	if o := testBatch(t, e, base, directoryOptions{}).origin(row); !strings.Contains(o.reason, "held") {
		t.Fatalf("%+v %s", o, readString(t, p))
	}
	o := testBatch(t, e, base, directoryOptions{override: true}).origin(row)
	if o.reason != "" || o.target.ref != "release" || o.sub != "skills/util-skill" {
		t.Fatalf("%+v", o)
	}
}
