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
	return gapStoreCheckRoot(ctx, dir, root, tree)
}

func gapStoreCheckRoot(ctx context.Context, dir string, root *os.Root, tree string) (string, error) {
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
		if !ok || !filepath.IsLocal(path) || len(fields) != 3 || fields[1] != "blob" || !isHexLen(fields[2], 40) {
			return storeChanged, nil
		}
		files[filepath.FromSlash(path)] = fields
	}
	changed := errors.New("store changed")
	var n int64
	err = walkRoot(root, ".", func(rel string, d fs.DirEntry) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if rel == ".git" {
			return fs.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		fields, ok := files[rel]
		if !ok {
			return changed
		}
		delete(files, rel)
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

func walkRoot(root *os.Root, dir string, fn func(rel string, d fs.DirEntry) error) error {
	f, err := root.Open(dir)
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, d := range entries {
		rel := filepath.Join(dir, d.Name())
		if err := fn(rel, d); errors.Is(err, fs.SkipDir) && d.IsDir() {
			continue
		} else if err != nil {
			return err
		}
		if d.IsDir() {
			if err := walkRoot(root, rel, fn); err != nil {
				return err
			}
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

func gapGitSegment(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}
