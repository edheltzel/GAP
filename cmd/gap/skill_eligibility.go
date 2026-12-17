package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func versionRecordName(name string) bool {
	switch strings.ToLower(name) {
	case "gap.lock", ".skill-lock.json", "skills-lock.json":
		return true
	}
	return false
}

func (check treeCheck) sum(path string) (string, error) {
	check.complete = true
	full, _, err := fingerprintTree(context.Background(), path, false, true, 0, 0, check)
	return full, err
}

type skillChange struct {
	*skillOrigin
	before, candidate, action, backup string
	edited                            bool
}

func (b *skillBatch) changes(rows []directorySkill) []*skillChange {
	out := make([]*skillChange, 0, len(rows))
	groups := map[string][]*skillChange{}
	for _, row := range rows {
		if len(b.adopt) > 0 && !slices.Contains(b.adopt, row.path) {
			continue
		}
		c := &skillChange{skillOrigin: b.origin(row)}
		out = append(out, c)
		if c.reason == "" {
			if err := b.prepare(c); err != nil {
				c.reason = err.Error()
			}
		}
		if c.reason != "" {
			c.action = "skipped"
			if c.target != nil && c.target.err != nil && strings.HasPrefix(c.reason, "git ") {
				c.action = "failed"
			}
		}
		if c.manager == "gap" && !b.strict {
			groups[c.key] = append(groups[c.key], c)
		}
	}
	for id, group := range groups {
		if !slices.ContainsFunc(group, func(c *skillChange) bool { return c.action == "update" }) {
			continue
		}
		if err := b.isolated(id, group); err != nil {
			for _, c := range group {
				if c.action == "update" || c.action == "current" {
					c.reason = err.Error()
					c.action = "skipped"
				}
			}
		}
	}
	return out
}

func (b *skillBatch) prepare(c *skillChange) error {
	if c.manager == "gap" {
		if !c.pkg.User && !b.strict {
			return errors.New("default package requires a reviewed lock change")
		}
		pkg, err := applyManifest(c.pkg, c.target.dir)
		if err != nil {
			return err
		}
		found := false
		for _, entry := range selectedEntries(pkg, c.target.dir, b.project) {
			if !slices.Contains(entry.Skills, filepath.Base(c.dest)) {
				continue
			}
			for _, d := range entryDests(b.home, entry, filepath.Base(c.dest)) {
				if realOr(d.Dir) == c.dest {
					found = true
					c.eve = d.Eve
				}
			}
		}
		if !found {
			return errors.New("not selected at this destination")
		}
	}
	if len(b.adopt) > 0 && c.manager != "skills.sh" {
		return errors.New("no transferable skills.sh registration")
	}
	check := treeCheck{noLocks: b.strict, worktree: c.manager == "git"}
	live, err := check.sum(c.dest)
	if err != nil {
		return err
	}
	if live == "absent" {
		return errors.New("installation disappeared")
	}
	c.before = live
	old := c.oldDir
	c.candidate = c.newDir
	if check.worktree {
		if err := os.Chmod(old, 0755); err != nil {
			return err
		}
		c.before, err = (treeCheck{noLocks: b.strict}).sum(c.dest)
		if err != nil {
			return err
		}
		if again, err := check.sum(c.dest); err != nil || again != live {
			return errors.New("worktree changed while checking edits")
		}
		_, err = skillGit(c.dest, "diff-index", "--quiet", "--cached", "HEAD", "--")
		c.edited = err != nil
	} else {
		opts := renderOpts{Eve: c.eve, Quiet: true}
		if c.pkg.SkillSet[filepath.Base(c.dest)].From != "" || c.record.SourceName != "" {
			opts.Rename = filepath.Base(c.dest)
		}
		tmp, err := os.MkdirTemp(b.scratch, "render-")
		if err != nil {
			return err
		}
		old = filepath.Join(tmp, "installed")
		c.candidate = filepath.Join(tmp, "candidate")
		for _, pair := range [][2]string{{c.oldDir, old}, {c.newDir, c.candidate}} {
			if b.strict {
				if _, err := check.sum(pair[0]); err != nil {
					return err
				}
			}
			if err := renderSkill(pair[0], pair[1], opts); err != nil {
				return err
			}
		}
	}
	baseline, err := check.sum(old)
	if err != nil {
		return err
	}
	c.edited = c.edited || baseline != live
	if c.edited && (!b.force || len(b.adopt) > 0) {
		return errors.New("local changes or uncertain baseline")
	}
	if _, err := check.sum(c.candidate); err != nil {
		return err
	}
	candidate, err := os.OpenRoot(c.candidate)
	if err != nil {
		return err
	}
	installed, err := directoryInventory(candidate)
	candidate.Close()
	if err != nil || len(installed) != 1 || installed[0].path != "." || installed[0].reason != "" {
		return errors.New("candidate contains nested or invalid skill boundaries")
	}
	c.action = "update"
	if c.current == c.target.commit && !c.edited {
		c.action = "current"
	}
	if len(b.adopt) > 0 {
		if err := b.gapWrites(nil, []*skillChange{c}, true); err != nil {
			return err
		}
		c.action = "adopt"
	}
	return nil
}

func (b *skillBatch) isolated(id string, group []*skillChange) error {
	selected := map[string]bool{}
	var target *directorySource
	for _, c := range group {
		if c.action == "update" || c.action == "current" {
			target = c.target
			selected[c.dest] = true
		}
	}
	check := func(path string) error {
		if !selected[path] && !selected[realOr(path)] {
			return fmt.Errorf("shared version also controls %s", path)
		}
		return nil
	}
	state := b.state.Components[id]
	for _, skills := range state.Dests {
		for _, dirs := range skills {
			for _, path := range dirs {
				if err := check(path); err != nil {
					return err
				}
			}
		}
	}
	for root, names := range state.ProjectSkills {
		for _, name := range names {
			for _, path := range ownedDests(b.state, id, root, name) {
				if err := check(path); err != nil {
					return err
				}
			}
		}
	}
	for _, name := range state.Skills {
		for _, path := range ownedDests(b.state, id, b.home, name) {
			if err := check(path); err != nil {
				return err
			}
		}
	}
	projects, err := readProjects(b.home)
	if err != nil {
		return err
	}
	projects = append(projects, projectRecord{Root: b.project})
	for _, project := range sortProjects(projects) {
		if !filepath.IsAbs(project.Root) {
			return errors.New("unverified registered project")
		}
		d, err := readDistro(b.repo)
		if err != nil {
			return err
		}
		d, err = mergeOverrides(d, b.home, b.repo, project.Root, "", nil)
		if err != nil {
			return err
		}
		pkg := d.Components[id]
		if pkg.Disabled {
			continue
		}
		pkg, err = applyManifest(pkg, target.dir)
		if err != nil {
			return err
		}
		for _, entry := range selectedEntries(pkg, target.dir, project.Root) {
			for _, name := range entry.Skills {
				for _, dest := range entryDests(b.home, entry, name) {
					if err := check(dest.Dir); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
