package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var gapMoveExclusive, gapSwap func(int, string, int, string) error

func gapExclusive(root *os.Root, from, to string) error {
	return gapRenameWith(root, from, to, gapMoveExclusive)
}
func gapRenameWith(root *os.Root, from, to string, move func(int, string, int, string) error) error {
	if move == nil {
		return errGapLockUnavailable
	}
	a, e := root.Open(filepath.Dir(from))
	if e != nil {
		return e
	}
	defer a.Close()
	b, e := root.Open(filepath.Dir(to))
	if e != nil {
		return e
	}
	defer b.Close()
	return move(int(a.Fd()), filepath.Base(from), int(b.Fd()), filepath.Base(to))
}

func (c *gapChanges) rememberFile(path string, b []byte, exists bool) error {
	if c.approved == nil {
		c.approved = map[string]string{}
	}
	if !exists {
		c.approved[path] = "absent"
		return nil
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() {
		return errors.New("approved destination changed")
	}
	h := sha256.New()
	fmt.Fprintf(h, "%q:%d:", ".", st.Mode()&0111)
	sum := sha256.Sum256(b)
	h.Write(sum[:])
	c.approved[path] = hex.EncodeToString(h.Sum(nil))
	return nil
}

type gapChanges struct {
	plan       *gapMutationPlan
	scratch    string
	targets    map[string]bool
	approved   map[string]string
	restore    bool
	commandKey func(string) string
}

func (c *gapChanges) commandNames(home string) func(string) string {
	if c.commandKey == nil {
		c.commandKey = commandNameKey(home)
	}
	return c.commandKey
}

func gapRelative(base, path string) (string, error) {
	rel, e := filepath.Rel(base, path)
	if e != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", &axiError{Code: "PROJECT_BOUNDARY", Message: "A destination is outside the operator directory."}
	}
	return rel, nil
}
func gapSubdirs(root *os.Root, dir string, create bool) (bool, error) {
	changed := false
	path := ""
	for _, c := range strings.Split(dir, string(filepath.Separator)) {
		if c == "." || c == "" {
			continue
		}
		path = filepath.Join(path, c)
		st, e := root.Lstat(path)
		if os.IsNotExist(e) {
			if !create {
				return changed, nil
			}
			if e = root.Mkdir(path, 0700); e == nil {
				changed = true
				if e := syncGapDir(root, filepath.Dir(path)); e != nil {
					return true, e
				}
				continue
			}
		}
		if e != nil {
			return changed, e
		}
		if st == nil || !st.IsDir() {
			return changed, &axiError{Code: "PROJECT_BOUNDARY", Message: "A destination parent is not a directory."}
		}
	}
	return changed, nil
}
func gapFingerprint(ctx context.Context, path string, skillOnly bool) (string, error) {
	full, filtered, e := gapFingerprints(ctx, path, skillOnly, false)
	if skillOnly {
		return filtered, e
	}
	return full, e
}
func gapFingerprints(ctx context.Context, path string, skipExcluded, exactModes bool) (string, string, error) {
	return treeFingerprints(ctx, path, skipExcluded, exactModes, 100000, 256<<20)
}

func treeFingerprints(ctx context.Context, path string, skipExcluded, exactModes bool, maxEntries int, maxBytes int64) (string, string, error) {
	return fingerprintTree(ctx, path, skipExcluded, exactModes, maxEntries, maxBytes, treeCheck{})
}

type treeCheck struct {
	complete, worktree, noLocks bool
}

func fingerprintTree(ctx context.Context, path string, skipExcluded, exactModes bool, maxEntries int, maxBytes int64, check treeCheck) (string, string, error) {
	_, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "absent", "absent", nil
	}
	if err != nil {
		return "", "", err
	}
	all, filtered := sha256.New(), sha256.New()
	var excluded string
	var size int64
	var n int
	err = filepath.WalkDir(path, func(f string, ent fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(path, f)
		if err != nil {
			return err
		}
		if check.worktree && rel == ".git" {
			if ent.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if check.noLocks && rel != "." && versionRecordName(ent.Name()) {
			return errors.New("version record inside skill")
		}
		ignore := rel != "." && skillCopyExcluded(ent.Name(), ent.IsDir())
		if ignore && skipExcluded {
			if ent.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if ignore && ent.IsDir() && !strings.HasPrefix(rel, excluded+string(filepath.Separator)) {
			excluded = rel
		}
		var h io.Writer = all
		if !ignore && (excluded == "" || !strings.HasPrefix(rel, excluded+string(filepath.Separator))) {
			h = io.MultiWriter(all, filtered)
		}
		info, err := ent.Info()
		if err != nil {
			return err
		}
		n++
		if maxEntries > 0 && n > maxEntries {
			return errors.New("tree entry limit exceeded")
		}
		mode := info.Mode() & (os.ModeType | 0111)
		if exactModes && info.Mode().IsRegular() {
			mode = info.Mode().Perm()
		}
		if check.complete {
			mode = info.Mode()
		}
		fmt.Fprintf(h, "%q:%d:", rel, mode)
		switch {
		case info.IsDir():
		case info.Mode()&os.ModeSymlink != 0:
			s, e := os.Readlink(f)
			if e != nil {
				return e
			}
			fmt.Fprintf(h, "%q", s)
		case info.Mode().IsRegular():
			size += info.Size()
			if maxBytes > 0 && size > maxBytes {
				return errors.New("tree byte limit exceeded")
			}
			r, e := os.Open(f)
			if e != nil {
				return e
			}
			one := sha256.New()
			read, e := io.Copy(one, io.LimitReader(r, info.Size()+1))
			r.Close()
			if e != nil || read != info.Size() {
				return errors.New("tree changed while reading")
			}
			h.Write(one.Sum(nil))
		default:
			return errors.New("unexpected special file")
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return hex.EncodeToString(all.Sum(nil)), hex.EncodeToString(filtered.Sum(nil)), nil
}
func (c *gapChanges) add(ctx context.Context, label, base, dest, src string, replace bool, skill ...bool) error {
	rel, e := gapRelative(base, dest)
	if e != nil {
		return e
	}
	key := strings.ToLower(dest)
	if name := filepath.Base(dest); slices.Contains(commandDests(base, name), dest) {
		key = filepath.Join(strings.ToLower(filepath.Dir(dest)), c.commandNames(base)(name))
	}
	if c.targets[key] {
		return &axiError{Code: "MUTATION_CONFLICT", Message: "Two selected steps own the same destination."}
	}
	c.targets[key] = true
	r, e := os.OpenRoot(base)
	if e != nil {
		return e
	}
	anchor, e := r.Stat(".")
	if e != nil {
		r.Close()
		return e
	}
	_, e = gapSubdirs(r, filepath.Dir(rel), false)
	r.Close()
	if e != nil {
		return e
	}
	exact := c.restore && len(skill) > 0 && skill[0]
	fingerprint := func(ctx context.Context, path string) (string, error) {
		full, _, e := gapFingerprints(ctx, path, false, exact)
		return full, e
	}
	before, filtered, e := gapFingerprints(ctx, dest, false, exact)
	if e != nil {
		return e
	}
	if prior, ok := c.approved[dest]; ok && prior != before {
		return &axiError{Code: "MUTATION_CONFLICT", Message: "Destination changed after approval."}
	}
	want, e := fingerprint(ctx, src)
	if e != nil {
		return e
	}
	equal := want == before
	if !equal && len(skill) > 0 && skill[0] {
		equal = filtered == want
	}
	completed := equal
	expected := want
	if equal {
		expected = before
	}
	c.plan.Preconditions = append(c.plan.Preconditions, func(ctx context.Context) error {
		if !completed {
			return nil
		}
		if e := gapKnownParent(base, dest); e != nil {
			return e
		}
		v, e := fingerprint(ctx, dest)
		if e != nil || v != expected {
			return &axiError{Code: "MUTATION_CONFLICT", Message: "A matching destination changed during the operation."}
		}
		return nil
	})
	if equal {
		return nil
	}
	if !replace && before != "absent" {
		return &axiError{Code: codeDrift, Message: "A selected destination has local changes."}
	}
	c.plan.Steps = append(c.plan.Steps, gapMutationStep{Name: label, Apply: func(ctx context.Context) (bool, error) {
		root, e := os.OpenRoot(base)
		if e != nil {
			return false, e
		}
		defer root.Close()
		actualRoot, e := root.Stat(".")
		if e != nil || !os.SameFile(anchor, actualRoot) {
			return false, &axiError{Code: "PROJECT_BOUNDARY", Message: "Operator directory changed."}
		}
		if _, e = gapSubdirs(root, filepath.Dir(rel), false); e != nil {
			return false, e
		}
		actual, e := fingerprint(ctx, dest)
		if e != nil || actual != before {
			return false, &axiError{Code: "MUTATION_CONFLICT", Message: "Destination changed after preflight."}
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		changed, e := gapSubdirs(root, filepath.Dir(rel), true)
		if e != nil {
			return changed, e
		}
		token := rand.Text()
		stage := filepath.Join(filepath.Dir(rel), ".gap-mcp-stage-"+token)
		backup := filepath.Join(".gap", "recovery", "mcp", token, rel)
		defer root.RemoveAll(stage)
		if e = gapCopyInto(ctx, root, stage, src); e != nil {
			return changed, e
		}
		if ctx.Err() != nil {
			return changed, ctx.Err()
		}
		if before != "absent" {
			created, e := gapSubdirs(root, filepath.Dir(backup), true)
			changed = changed || created
			if e != nil {
				return changed, e
			}
		}
		if strings.HasSuffix(label, ":lock") {
			for _, check := range c.plan.Preconditions {
				if e := check(ctx); e != nil {
					return changed, e
				}
			}
		}
		if before != "absent" {
			if e = gapExclusive(root, stage, backup); e != nil {
				return changed, e
			}
			if e = gapRenameWith(root, backup, rel, gapSwap); e != nil {
				return true, e
			}
			changed = true
			if e = syncGapDir(root, filepath.Dir(backup)); e != nil {
				return true, errMutationUncertain
			}
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			savedPath := filepath.Join(base, backup)
			conflict := &gapRecoveryConflict{path: backup}
			uncertain := errors.Join(conflict, errMutationUncertain)
			saved, e := fingerprint(cleanup, savedPath)
			if e != nil {
				return true, uncertain
			}
			if saved != before {
				live, err := fingerprint(cleanup, dest)
				if err != nil {
					return true, uncertain
				}
				if live == want {
					if err := gapRenameWith(root, backup, rel, gapSwap); err != nil {
						return true, uncertain
					}
					if live, e := fingerprint(cleanup, dest); e != nil || live != saved {
						return true, uncertain
					}
					if displaced, e := fingerprint(cleanup, savedPath); e != nil || displaced != want {
						return true, uncertain
					}
				}
				if syncGapDir(root, filepath.Dir(rel)) != nil || syncGapDir(root, filepath.Dir(backup)) != nil {
					return true, uncertain
				}
				return true, conflict
			}
		} else if e = gapExclusive(root, stage, rel); e != nil {
			return changed, e
		}
		if actual, e := fingerprint(ctx, dest); e != nil || actual != want {
			return true, errMutationUncertain
		}

		if e := syncGapDir(root, filepath.Dir(rel)); e != nil {
			return true, errMutationUncertain
		}
		completed = true
		return true, nil
	}})
	return nil
}
func syncGapDir(root *os.Root, path string) error {
	f, e := root.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}

func gapCopyInto(ctx context.Context, r *os.Root, rel, src string) error {
	type folder struct {
		path string
		mode os.FileMode
	}
	var dirs []folder
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sub, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(rel, sub)
		st, e := d.Info()
		if e != nil {
			return e
		}
		switch {
		case st.IsDir():
			dirs = append(dirs, folder{dst, st.Mode() & (os.ModePerm | os.ModeSticky | os.ModeSetgid | os.ModeSetuid)})
			return r.Mkdir(dst, st.Mode().Perm()|0700)
		case st.Mode()&os.ModeSymlink != 0:
			link, e := os.Readlink(path)
			if e != nil {
				return e
			}
			return r.Symlink(link, dst)
		case st.Mode().IsRegular():
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			defer f.Close()
			to, e := r.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			n, e := io.Copy(to, io.LimitReader(f, st.Size()+1))
			if e == nil && n != st.Size() {
				e = errors.New("source changed")
			}
			if e == nil {
				e = to.Chmod(st.Mode().Perm())
			}
			if e == nil {
				e = to.Sync()
			}
			ce := to.Close()
			if e != nil {
				return e
			}
			return ce
		default:
			return errors.New("special file not permitted")
		}
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := r.Chmod(dirs[i].path, dirs[i].mode); err != nil {
			return err
		}
		if err := syncGapDir(r, dirs[i].path); err != nil {
			return err
		}
	}
	return nil
}
func (c *gapChanges) file(ctx context.Context, label, base, dest, text string, replace bool) error {
	if len(text) > 2<<20 {
		return errors.New("planned file exceeds the read limit")
	}
	tmp, e := os.CreateTemp(c.scratch, "payload-")
	if e != nil {
		return e
	}
	_, e = tmp.WriteString(text)
	ce := tmp.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if _, ok := c.plan.Inputs[dest]; ok {
		c.plan.Transitions[label] = [2]string{dest, digest(text)}
	}
	return c.add(ctx, label, base, dest, tmp.Name(), replace)
}
