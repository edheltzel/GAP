package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (b *skillBatch) apply(changes []*skillChange) {
	for _, c := range changes {
		if c.action != "update" && c.action != "adopt" {
			continue
		}
		group := []*skillChange{c}
		if c.manager == "gap" && !b.strict {
			for _, x := range changes {
				if x != c && x.manager == "gap" && x.key == c.key && (x.action == "update" || x.action == "current") {
					group = append(group, x)
				}
			}
		}
		err := b.applyGroup(group)
		for _, x := range group {
			switch {
			case err != nil:
				x.action = "failed"
				x.reason = err.Error()
			case x.action == "adopt":
				x.action = "adopted"
			case x.action == "update":
				x.action = "updated"
			}
		}
	}
}

func (b *skillBatch) applyGroup(group []*skillChange) error {
	if pendingSkills(b.home) {
		return errors.New("pending recovery; no changes made")
	}
	tx := skillTransaction{Strict: b.strict, after: b.afterWrite}
	first := group[0]
	if err := b.load(); err != nil {
		return err
	}
	if first.manager == "gap" && !b.strict {
		if err := b.isolated(first.key, group); err != nil {
			return err
		}
	}
	for _, c := range group {
		if c.manager == "skills.sh" {
			if err := b.externalIsolation(c.skillOrigin); err != nil {
				return err
			}
		}
		info, err := os.Lstat(c.dest)
		if err != nil || !os.SameFile(c.info, info) || realOr(c.dest) != c.dest {
			return fmt.Errorf("installation changed: %s", c.dest)
		}
		check := treeCheck{noLocks: b.strict}
		got, err := check.sum(c.dest)
		if err != nil || got != c.before {
			return fmt.Errorf("changed since preview: %s", c.dest)
		}
		if c.action == "adopt" || c.action == "current" {
			continue
		}
		if c.edited {
			dir := filepath.Join(b.home, ".gap", "backups")
			if err := os.MkdirAll(dir, 0700); err != nil {
				return err
			}
			tmp, err := os.MkdirTemp(dir, "skill-")
			if err != nil {
				return err
			}
			saved := filepath.Join(tmp, filepath.Base(c.dest))
			if err := copySkillTree(c.dest, saved); err != nil {
				return err
			}
			if got, err := check.sum(saved); err != nil || got != c.before {
				return errors.New("could not verify backup")
			}
			c.backup = saved
		}
		src := c.candidate
		if c.manager == "git" {
			src, err = b.stageCheckout(c)
			if err != nil {
				return err
			}
		}
		if err := tx.add(c.dest, src, c.before); err != nil {
			return err
		}
	}
	if !b.strict {
		switch first.manager {
		case "gap":
			if err := b.gapWrites(&tx, group, false); err != nil {
				return err
			}
		case "skills.sh":
			if first.action == "adopt" {
				if err := b.gapWrites(&tx, group, true); err != nil {
					return err
				}
			}
			if err := b.externalWrite(&tx, first); err != nil {
				return err
			}
		}
	}
	for _, c := range group {
		if now, err := (treeCheck{noLocks: b.strict}).sum(c.dest); err != nil || now != c.before {
			return fmt.Errorf("installation changed before publication: %s", c.dest)
		}
	}
	return tx.publish(b.home)
}

func copySkillTree(src, dest string) error {
	r, err := os.OpenRoot(filepath.Dir(dest))
	if err != nil {
		return err
	}
	defer r.Close()
	return gapCopyInto(context.Background(), r, filepath.Base(dest), src)
}

func (b *skillBatch) stageCheckout(c *skillChange) (string, error) {
	gitDir := filepath.Join(c.dest, ".git")
	err := filepath.WalkDir(gitDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 || d.Name() == "worktrees" || d.Name() == "commondir" || d.Name() == "index.lock" || d.Name() == "alternates" {
			return errors.New("checkout has shared or busy Git metadata")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(b.scratch, "checkout-")
	if err != nil {
		return "", err
	}
	dest := filepath.Join(tmp, "skill")
	if err := os.Mkdir(dest, c.info.Mode().Perm()); err != nil {
		return "", err
	}
	if err := copySkillTree(gitDir, filepath.Join(dest, ".git")); err != nil {
		return "", err
	}
	run := func(args ...string) error {
		_, err := skillGit(dest, append([]string{"--git-dir=" + filepath.Join(dest, ".git"), "--work-tree=" + dest}, args...)...)
		return err
	}
	if err = run("fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--", c.target.dir, c.target.commit); err != nil {
		return "", err
	}
	if err = run("update-ref", "HEAD", c.target.commit, c.current); err != nil {
		return "", err
	}
	if err = run("update-ref", "--no-deref", c.upstream, c.target.commit); err != nil {
		return "", err
	}
	if err = run("read-tree", c.target.commit); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(c.candidate)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Name() != ".git" {
			if err = copySkillTree(filepath.Join(c.candidate, entry.Name()), filepath.Join(dest, entry.Name())); err != nil {
				return "", err
			}
		}
	}
	return dest, nil
}

func (b *skillBatch) recordWrite(tx *skillTransaction, path string, old, next []byte) error {
	before, err := (treeCheck{}).sum(path)
	if err != nil {
		return err
	}
	mode := os.FileMode(0600)
	if before != "absent" {
		data, err := readRegular(path)
		if err != nil || !bytes.Equal(data, old) {
			return fmt.Errorf("record changed: %s", path)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	} else if old != nil {
		return fmt.Errorf("record disappeared: %s", path)
	}
	f, err := os.CreateTemp(b.scratch, "record-")
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(next); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	return tx.add(path, f.Name(), before)
}

func (b *skillBatch) externalWrite(tx *skillTransaction, c *skillChange) error {
	raw, err := b.version(c.lockPath)
	if err != nil {
		return err
	}
	rec, found, err := readDirectoryRecord(raw, c.key, c.lockPath != skillLockPath(b.home))
	if err != nil || !found || rec != c.record {
		return errors.New("skills.sh ownership changed")
	}
	var next []byte
	if c.action == "adopt" {
		next, err = dropSkillObject(raw, c.key)
		if err != nil {
			return err
		}
	} else {
		hash, err := c.digest(c.target.commit, c.newDir)
		if err != nil {
			return err
		}
		field := "skillFolderHash"
		if rec.ComputedHash != "" {
			field = "computedHash"
		}
		next = bytes.Clone(raw)
		for k, v := range map[string]string{field: hash, "commit": c.target.commit} {
			if k == "commit" && rec.Commit == "" {
				continue
			}
			value := next
			for _, part := range []string{"skills", c.key, k} {
				value, err = recordField(value, part)
				if err != nil || value == nil {
					return errors.New("incompatible lock field")
				}
			}
			if len(value) != len(v)+2 {
				return errors.New("incompatible lock digest")
			}
			copy(value[1:], v)
		}
	}
	return b.recordWrite(tx, c.lockPath, raw, next)
}

func (b *skillBatch) stageJSON(tx *skillTransaction, path string, value any) error {
	raw, err := readRegular(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	next, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return b.recordWrite(tx, path, raw, append(next, '\n'))
}

func (b *skillBatch) gapWrites(tx *skillTransaction, group []*skillChange, adopt bool) error {
	c := group[0]
	id := c.key
	ref := c.ref
	commit := c.target.commit
	if adopt {
		id = "adopt-" + c.key
		if ref == "" {
			ref = c.target.ref
		}
		commit = c.current
	}
	tree := c.target.tree
	if commit != c.target.commit {
		var err error
		tree, err = skillGit(c.target.dir, "rev-parse", commit+"^{tree}")
		if err != nil {
			return err
		}
	}
	pin := lockEntryM1{Ref: ref, Commit: commit, Tree: tree}
	lockPath := filepath.Join(userConfigDir(b.home), "gap.lock")
	raw, err := b.version(lockPath)
	if err != nil {
		return err
	}
	lk := lockFile{Components: map[string]lockEntryM1{}}
	if raw != nil {
		lk, err = parseLockBytes(raw)
		if err != nil {
			return err
		}
	}
	prev, exists := lk.Components[id]
	if adopt {
		if !validID(id) || exists || b.config.Components[id].ID != "" {
			return errors.New("adoption conflicts with an existing package")
		}
		if err := b.adoptionConfig(tx, c, id, ref); err != nil {
			return err
		}
		if tx == nil {
			return nil
		}
	} else {
		pkg := b.config.Components[id]
		if pkg.Repo != c.remote || pkg.Disabled || pkg.Pin && !b.override || pkg.Ref != c.pkg.Ref || exists && (prev.Ref != ref || prev.Commit != c.current) {
			return errors.New("package selection or version changed")
		}
	}
	pkg := component{ID: id, Repo: c.remote, User: true}
	if _, err := ensureStore(b.home, pkg, pin); err != nil {
		return err
	}
	entry := b.state.Components[id]
	entry.Commit = commit
	for _, x := range group {
		name := filepath.Base(x.dest)
		src := x.candidate
		if adopt {
			src = x.dest
			root := b.home
			if c.projectCopy {
				root = b.project
				addProjectSkill(&entry, root, name)
			} else {
				entry.Skills = appendMissing(entry.Skills, name)
			}
			addDests(&entry, root, name, append([]string{x.dest}, c.aliasPaths...))
		}
		if !x.projectCopy {
			if entry.SkillCopies == nil {
				entry.SkillCopies = map[string]string{}
			}
			entry.SkillCopies[name] = commit
		}
		if err := noteTree(&entry, x.dest, src); err != nil {
			return err
		}
	}
	b.state.Components[id] = entry
	if err = b.stageJSON(tx, statePath(b.home), b.state); err != nil {
		return err
	}
	lk.Components[id] = pin
	return b.recordWrite(tx, lockPath, raw, []byte(writeLockTOML(lk.Components)))
}

func (b *skillBatch) adoptionConfig(tx *skillTransaction, c *skillChange, id, ref string) error {
	project := c.projectCopy
	root := b.home
	if project {
		root = b.project
	}
	owners := recordedSkillOwners(b.state, "", b.home, root)
	for _, pkg := range b.config.Components {
		owners.claimSelected(pkg, b.home, b.project, root)
	}
	if err := owners.check(c.key, nil); err != nil {
		return err
	}
	sel := addSelection{names: []string{c.key}, agents: append([]string{"codex"}, c.aliasAgents...)}
	if c.record.SourceName != "" {
		sel.from = map[string]string{c.key: c.record.SourceName}
	}
	if c.name != c.key || hasUtilityManifest(c.oldRoot) || strings.ContainsAny(c.key, "/\\") {
		return errors.New("cannot represent this installation without changing its layout or lifecycle")
	}
	adopted := component{ID: id, User: true, Named: true, Skills: sel.names, Agents: sel.agents, SkillPath: c.sub, SkillSet: map[string]skillSpec{c.key: {From: c.record.SourceName}}, ProjectOnly: project, InProject: project}
	entries := selectedEntries(adopted, c.oldRoot, b.project)
	if len(entries) != 1 || entrySkillDir(entries[0], c.key) != c.oldDir {
		return errors.New("cannot resolve skill at installed version")
	}
	pathsWanted := append([]string{c.dest}, c.aliasPaths...)
	dests := entryDests(b.home, entries[0], c.key)
	if len(dests) != len(pathsWanted) {
		return errors.New("cannot represent all installed aliases")
	}
	for _, d := range dests {
		if !slices.ContainsFunc(pathsWanted, func(p string) bool {
			return canonicalRoot(filepath.Dir(p)) == canonicalRoot(filepath.Dir(d.Dir)) && filepath.Base(p) == filepath.Base(d.Dir)
		}) {
			return errors.New("alias destination mismatch")
		}
	}
	paths := []string{userConfigFile(b.home)}
	if project {
		paths = append(paths, projectConfigFile(root))
	}
	for _, path := range paths {
		raw, err := readRegular(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		projectRoot := ""
		if path != paths[0] {
			projectRoot = root
		}
		next, err := updatedConfigText(string(raw), path, projectRoot, "project", id, func(cc componentConfig, _ bool) componentConfig {
			if project {
				cc.Load = "project"
			}
			if projectRoot == "" {
				cc.Repo = c.remote
				cc.Ref = ref
				cc.Path = c.sub
				if project {
					return cc
				}
			}
			return mergeSelection(cc, false, sel)
		})
		if err != nil {
			return err
		}
		if tx != nil {
			if err = b.recordWrite(tx, path, raw, []byte(next)); err != nil {
				return err
			}
		}
	}
	if project {
		projects, err := readProjects(b.home)
		if err != nil {
			return err
		}
		if tx != nil && !slices.ContainsFunc(projects, func(p projectRecord) bool { return p.Root == root }) {
			projects = append(projects, projectRecord{Root: root, Added: time.Now().Format(time.DateOnly)})
			return b.stageJSON(tx, projectsPath(b.home), projectsFile{Projects: sortProjects(projects)})
		}
	}
	return nil
}
