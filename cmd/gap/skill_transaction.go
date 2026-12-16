package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type skillWrite struct {
	Path, Stage, Before, After string
	src                        string
	parent                     os.FileInfo
}

type skillTransaction struct {
	Writes           []skillWrite
	Committed        bool
	Staged, Cleaning bool
	Strict           bool
	after            func(int)
}

func skillJournal(home string) string { return filepath.Join(userConfigDir(home), ".skill-update") }
func pendingSkills(home string) bool {
	_, err := os.Lstat(skillJournal(home))
	return !os.IsNotExist(err)
}

func syncSkillParent(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func makeSkillParent(dir string) error {
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot use directory %s", dir)
	}
	if err := makeSkillParent(filepath.Dir(dir)); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	return syncSkillParent(dir)
}

func (tx *skillTransaction) add(path, src, before string) error {
	if tx.Strict && versionRecordName(filepath.Base(path)) {
		return errors.New("strict mode cannot publish a lock")
	}
	parent := filepath.Dir(path)
	if err := makeSkillParent(parent); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	path = filepath.Join(real, filepath.Base(path))
	check := treeCheck{noLocks: tx.Strict}
	after, err := check.sum(src)
	if err != nil {
		return err
	}
	if after == "absent" {
		return errors.New("missing staged replacement")
	}
	if before == after {
		return nil
	}
	for _, w := range tx.Writes {
		if withinRoot(w.Path, path) || withinRoot(path, w.Path) {
			return errors.New("overlapping replacements")
		}
	}
	tx.Writes = append(tx.Writes, skillWrite{Path: path, Stage: ".gap-skill-" + rand.Text(), Before: before, After: after, src: src, parent: info})
	return nil
}

func (w skillWrite) stagePath() string { return filepath.Join(filepath.Dir(w.Path), w.Stage) }
func (w skillWrite) root() (*os.Root, error) {
	parent := filepath.Dir(w.Path)
	real, err := filepath.EvalSymlinks(parent)
	if err != nil || !filepath.IsAbs(w.Path) || real != parent || filepath.Clean(w.Path) != w.Path || filepath.Base(w.Stage) != w.Stage || !strings.HasPrefix(w.Stage, ".gap-skill-") || !isHexLen(w.After, 64) || w.Before != "absent" && !isHexLen(w.Before, 64) {
		return nil, fmt.Errorf("invalid recovery target %s", w.Path)
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	if w.parent != nil {
		info, err := root.Stat(".")
		if err != nil || !os.SameFile(info, w.parent) {
			root.Close()
			return nil, fmt.Errorf("parent changed: %s", parent)
		}
	}
	return root, nil
}

func (w skillWrite) swap(reverse bool) error {
	root, err := w.root()
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(w.Path)
	switch {
	case w.Before != "absent":
		err = gapRenameWith(root, w.Stage, name, gapSwap)
	case reverse:
		err = gapExclusive(root, name, w.Stage)
	default:
		err = gapExclusive(root, w.Stage, name)
	}
	if err != nil {
		return err
	}
	return syncGapDir(root, ".")
}

func (tx *skillTransaction) save(home string) error {
	dir := skillJournal(home)
	data, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "record-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = os.Rename(file.Name(), filepath.Join(dir, "record")); err != nil {
		return err
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	return syncGapDir(r, ".")
}

func (tx *skillTransaction) publish(home string) (err error) {
	if len(tx.Writes) == 0 {
		return nil
	}
	check := treeCheck{noLocks: tx.Strict}
	for _, w := range tx.Writes {
		if err := w.verify(check, w.Before, "absent"); err != nil {
			return err
		}
	}
	dir := skillJournal(home)
	if err = makeSkillParent(filepath.Dir(dir)); err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, recoverSkillTransaction(home, tx.Strict)) }()
	if err = syncSkillParent(dir); err != nil {
		return err
	}
	if err = tx.save(home); err != nil {
		return err
	}
	for _, w := range tx.Writes {
		root, err := w.root()
		if err != nil {
			return err
		}
		err = gapCopyInto(context.Background(), root, w.Stage, w.src)
		if err == nil {
			err = syncGapDir(root, ".")
		}
		root.Close()
		if err != nil {
			return err
		}
	}
	tx.Staged = true
	if err := tx.save(home); err != nil {
		return err
	}
	for i, w := range tx.Writes {
		if err := w.verify(check, w.Before, w.After); err != nil {
			return err
		}
		if err := w.swap(false); err != nil {
			return err
		}
		markMutated()
		if tx.after != nil {
			tx.after(i)
		}
		if err := w.verify(check, w.After, w.Before); err != nil {
			return err
		}
	}
	for _, w := range tx.Writes {
		if err := w.verify(check, w.After, w.Before); err != nil {
			return err
		}
	}
	tx.Committed = true
	if err = tx.save(home); err != nil {
		return err
	}
	if tx.after != nil {
		tx.after(len(tx.Writes))
	}
	return nil
}

func (w skillWrite) verify(check treeCheck, live, saved string) error {
	for path, want := range map[string]string{w.Path: live, w.stagePath(): saved} {
		got, err := check.sum(path)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("changed during update: %s", path)
		}
	}
	return nil
}

func finishSkillJournal(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || e.Name() != "record" && !strings.HasPrefix(e.Name(), "record-") {
			return fmt.Errorf("unexpected recovery file: %s", filepath.Join(dir, e.Name()))
		}
	}
	for _, e := range entries {
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	if err := syncSkillParent(filepath.Join(dir, "record")); err != nil {
		return err
	}
	if err := os.Remove(dir); err != nil {
		return err
	}
	return syncSkillParent(dir)
}

func recoverSkillTransaction(home string, strict bool) error {
	dir := skillJournal(home)
	st, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 || !gapOwnedFile(st) {
		return fmt.Errorf("invalid recovery directory %s", dir)
	}
	data, err := readRegular(filepath.Join(dir, "record"))
	if os.IsNotExist(err) {
		return finishSkillJournal(dir)
	}
	if err != nil {
		return err
	}
	var tx skillTransaction
	if err = json.Unmarshal(data, &tx); err != nil {
		return err
	}
	if strict && !tx.Strict {
		return fmt.Errorf("pending version changes in %s require normal recovery", dir)
	}
	check := treeCheck{noLocks: tx.Strict}
	if tx.Staged && !tx.Cleaning {
		for i := len(tx.Writes) - 1; i >= 0; i-- {
			w := tx.Writes[i]
			root, err := w.root()
			if err != nil {
				return err
			}
			root.Close()
			if strict && versionRecordName(filepath.Base(w.Path)) {
				return errors.New("version change needs normal recovery")
			}
			live, err := check.sum(w.Path)
			if err != nil {
				return err
			}
			saved, err := check.sum(w.stagePath())
			if err != nil {
				return err
			}
			if !tx.Committed && live == w.After && saved == w.Before {
				if err := w.swap(true); err != nil {
					return err
				}
				if err := w.verify(check, w.Before, w.After); err != nil {
					return err
				}
				continue
			}
			if tx.Committed && live == w.After && (saved == w.Before || saved == "absent") {
				continue
			}
			if !tx.Committed && live == w.Before && (saved == w.After || saved == "absent") {
				continue
			}
			return fmt.Errorf("manual recovery required for %s; preserved %s and %s", w.Path, w.stagePath(), dir)
		}
	}
	if !tx.Cleaning {
		tx.Cleaning = true
		if err := tx.save(home); err != nil {
			return err
		}
	}
	for _, w := range tx.Writes {
		root, err := w.root()
		if err != nil {
			return err
		}
		if err := filepath.WalkDir(w.stagePath(), func(path string, d os.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.IsDir() {
				info, err := d.Info()
				if err != nil {
					return err
				}
				if info.Mode().Perm()&0700 != 0700 {
					rel, err := filepath.Rel(filepath.Dir(w.Path), path)
					if err != nil {
						return err
					}
					return root.Chmod(rel, 0700)
				}
			}
			return nil
		}); err != nil {
			root.Close()
			return err
		}
		err = root.RemoveAll(w.Stage)
		if err == nil {
			err = syncGapDir(root, ".")
		}
		root.Close()
		if err != nil {
			return err
		}
	}
	return finishSkillJournal(dir)
}
