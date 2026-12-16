package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const dirSkillText = "---\nname: demo\ndescription: test\n---\n"

func TestDirectoryInventory(t *testing.T) {
	home, project, custom := t.TempDir(), t.TempDir(), t.TempDir()
	for _, scope := range []struct {
		opts directoryOptions
		path string
	}{
		{directoryOptions{global: true}, filepath.Join(home, ".agents", "skills")},
		{directoryOptions{project: true}, filepath.Join(project, ".agents", "skills")},
		{directoryOptions{path: custom}, custom},
	} {
		dir := scope.path
		outside := filepath.Join(t.TempDir(), "other")
		write(t, filepath.Join(outside, "SKILL.md"), dirSkillText)
		for _, s := range []string{"a/b/c/d/e/f/g", "other", "group", "group/sub"} {
			write(t, filepath.Join(dir, s, "SKILL.md"), dirSkillText)
		}
		for link, target := range map[string]string{"external": outside, "cycle": "cycle", "alias": "other"} {
			if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
				t.Fatal(err)
			}
		}
		path, err := scope.opts.root(home, project)
		if err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := directoryInventory(root)
		root.Close()
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, r := range rows {
			paths = append(paths, r.path)
			if (r.reason == "") != (r.path == "other" || r.path == "a/b/c/d/e/f/g") {
				t.Fatalf("%+v", r)
			}
		}
		if !slices.Equal(paths, []string{"a/b/c/d/e/f/g", "cycle", "external", "group", "group/sub", "other"}) || readString(t, filepath.Join(outside, "SKILL.md")) != dirSkillText {
			t.Fatal(paths)
		}
	}
	one := t.TempDir()
	write(t, filepath.Join(one, "SKILL.md"), dirSkillText)
	r, err := os.OpenRoot(one)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got, err := directoryInventory(r); err != nil || len(got) != 1 || got[0].path != "." || got[0].name != "demo" {
		t.Fatalf("%v: %v", got, err)
	}
	for _, bad := range []string{"missing", "SKILL.md"} {
		path, err := (directoryOptions{path: filepath.Join(one, bad)}).root(home, project)
		if err == nil {
			if r, err := os.OpenRoot(path); err == nil {
				r.Close()
				t.Fatal(bad)
			}
		}
	}
}
