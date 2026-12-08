package main

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func gapStoreCheck(ctx context.Context, dir, tree string) (string, error) {
	st, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return storeMissing, nil
	}
	if err != nil {
		return "", err
	}
	if !st.IsDir() || !isHexLen(tree, 40) {
		return storeChanged, nil
	}
	meta, e := os.Lstat(filepath.Join(dir, ".git"))
	if e != nil || !meta.IsDir() {
		return storeChanged, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	return gapStoreCheckRoot(ctx, dir, root, tree, true)
}

func gapStoreCheckRoot(ctx context.Context, dir string, root *os.Root, tree string, gitlinks bool) (string, error) {
	ignored, err := gapIgnoredExtras(ctx, dir)
	if err != nil {
		return "", err
	}
	raw, err := gapGit(ctx, dir, "ls-tree", "-rz", tree)
	if err != nil {
		return "", err
	}
	files := map[string][]string{}

	for _, line := range strings.Split(raw, "\x00") {
		if line == "" {
			continue
		}
		header, path, ok := strings.Cut(line, "\t")
		fields := strings.Fields(header)
		if !ok || !filepath.IsLocal(path) || len(fields) != 3 || fields[1] != "blob" && (!gitlinks || fields[1] != "commit") || !isHexLen(fields[2], 40) {
			return storeChanged, nil
		}
		files[filepath.FromSlash(path)] = fields
	}
	opened, err := root.Stat(".")
	if err != nil {
		return "", err
	}
	if current, err := os.Stat(dir); err != nil || !os.SameFile(opened, current) {
		return storeChanged, nil
	}
	changed := errors.New("store changed")
	var n int64
	err = walkRoot(root, func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel := filepath.FromSlash(name)
		if rel == ".git" {
			if !d.IsDir() {
				return errors.New("checkout metadata: .git is not a directory")
			}
			return fs.SkipDir
		}
		fields, ok := files[rel]
		if !ok {
			if ignored[rel] && d.IsDir() {
				return fs.SkipDir
			}
			if ignored[rel] || d.IsDir() {
				return nil
			}
			return changed
		}
		delete(files, rel)
		if fields[1] == "commit" {
			if !d.IsDir() {
				return changed
			}
			matches, err := gapStoreGitlinkMatches(ctx, dir, root, rel, fields[2])
			if err != nil {
				return err
			}
			if !matches {
				return changed
			}
			return fs.SkipDir
		}
		if d.IsDir() {
			return changed
		}
		st, e := d.Info()
		if e != nil {
			return e
		}
		h := sha1.New()
		switch {
		case st.Mode().IsRegular():
			ex := st.Mode().Perm()&0111 != 0
			if fields[0] != "100644" && fields[0] != "100755" || ex != (fields[0] == "100755") {
				return changed
			}
			n += st.Size()
			if n > 256<<20 {
				return errors.New("store byte limit exceeded")
			}
			fmt.Fprintf(h, "blob %d\x00", st.Size())
			f, e := root.Open(rel)
			if e != nil {
				return e
			}
			nr, e := io.Copy(h, io.LimitReader(f, st.Size()+1))
			f.Close()
			if e != nil || nr != st.Size() {
				return changed
			}
		case st.Mode()&os.ModeSymlink != 0:
			if fields[0] != "120000" {
				return changed
			}
			target, e := root.Readlink(rel)
			if e != nil {
				return e
			}
			if !gapContainedLink(ctx, root, rel, target) {
				return changed
			}

			fmt.Fprintf(h, "blob %d\x00%s", len(target), target)
		default:
			return changed
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != fields[2] {
			return changed
		}
		return nil
	})
	if errors.Is(err, changed) || err == nil && len(files) != 0 {
		return storeChanged, nil
	}
	if err != nil {
		return "", err
	}
	return storeOK, nil
}

func gapStoreGitlinkMatches(ctx context.Context, dir string, root *os.Root, rel, commit string) (bool, error) {
	for path := rel; path != "."; path = filepath.Dir(path) {
		st, err := root.Lstat(path)
		if os.IsNotExist(err) || err == nil && !st.IsDir() {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	meta, err := root.Lstat(filepath.Join(rel, ".git"))
	if os.IsNotExist(err) || err == nil && !meta.IsDir() && !meta.Mode().IsRegular() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	path := filepath.Join(dir, rel)
	head, err := gapGit(ctx, path, "--git-dir=.git", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || head != commit {
		return false, err
	}
	raw, err := gapGit(ctx, path, "--git-dir=.git", "ls-tree", "-rz", commit)
	if err != nil {
		return false, err
	}
	for _, entry := range strings.Split(raw, "\x00") {
		header, child, ok := strings.Cut(entry, "\t")
		pin, gitlink := strings.CutPrefix(header, "160000 commit ")
		if !gitlink {
			continue
		}
		if !ok || !filepath.IsLocal(child) || gapGitSegment(child) || !isHexLen(pin, 40) {
			return false, nil
		}
		matches, err := gapStoreGitlinkMatches(ctx, dir, root, filepath.Join(rel, child), pin)
		if err != nil || !matches {
			return false, err
		}
	}
	return true, nil
}

func walkRoot(root *os.Root, fn fs.WalkDirFunc) error {
	st, err := root.Stat(".")
	if err != nil {
		return fn(".", nil, err)
	}
	err = walkRootDir(root, ".", fs.FileInfoToDirEntry(st), fn)
	if errors.Is(err, fs.SkipDir) || errors.Is(err, fs.SkipAll) {
		return nil
	}
	return err
}

func walkRootDir(root *os.Root, name string, d fs.DirEntry, fn fs.WalkDirFunc) error {
	if err := fn(name, d, nil); err != nil || !d.IsDir() {
		if errors.Is(err, fs.SkipDir) && d.IsDir() {
			err = nil
		}
		return err
	}
	f, err := root.Open(name)
	var entries []fs.DirEntry
	if err == nil {
		entries, err = f.ReadDir(-1)
		f.Close()
	}
	if err != nil {
		if err = fn(name, d, err); err != nil {
			if errors.Is(err, fs.SkipDir) {
				err = nil
			}
			return err
		}
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		child := entry.Name()
		if name != "." {
			child = name + "/" + child
		}
		if err := walkRootDir(root, child, entry, fn); err != nil {
			if errors.Is(err, fs.SkipDir) {
				break
			}
			return err
		}
	}
	return nil
}

func gapContainedLink(ctx context.Context, root *os.Root, rel, target string) bool {
	parent := filepath.Dir(rel)
	parts := strings.Split(filepath.ToSlash(target), "/")
	if filepath.IsAbs(target) || filepath.VolumeName(target) != "" {
		return false
	}
	links := 0
	for len(parts) > 0 {
		if ctx.Err() != nil {
			return false
		}
		part := parts[0]
		parts = parts[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if parent == "." {
				return false
			}
			parent = filepath.Dir(parent)
			continue
		}
		if strings.EqualFold(part, ".git") {
			return false
		}
		name := filepath.Join(parent, part)
		st, e := root.Lstat(name)
		if os.IsNotExist(e) {
			parent = name
			continue
		}
		if e != nil {
			return false
		}
		if st.Mode()&os.ModeSymlink == 0 {
			parent = name
			continue
		}
		links++
		if links > 40 {
			return false
		}
		target, e = root.Readlink(name)
		if e != nil || filepath.IsAbs(target) || filepath.VolumeName(target) != "" {
			return false
		}
		parts = append(strings.Split(filepath.ToSlash(target), "/"), parts...)
	}
	return true
}

func gapIgnoredExtras(ctx context.Context, dir string) (map[string]bool, error) {
	raw, err := gapGit(ctx, dir, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, path := range strings.Split(raw, "\x00") {
		path = strings.TrimSuffix(path, "/")
		if path != "" && filepath.IsLocal(path) {
			out[filepath.FromSlash(path)] = true
		}
	}
	return out, nil
}

func gapGitSegment(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}
