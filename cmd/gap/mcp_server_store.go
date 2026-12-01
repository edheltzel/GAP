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
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == ".git" {
			return filepath.SkipDir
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
			f, e := os.Open(path)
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
			target, e := os.Readlink(path)
			if e != nil {
				return e
			}
			if filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), target)) || gapGitSegment(target) {
				return changed
			}
			real, e := filepath.EvalSymlinks(path)
			if os.IsNotExist(e) && filepath.Clean(target) == target {
				parent := filepath.Join(filepath.Dir(path), target)
				for {
					_, err := os.Lstat(parent)
					if !os.IsNotExist(err) {
						break
					}
					parent = filepath.Dir(parent)
				}
				real, e = filepath.EvalSymlinks(parent)
			}
			if e != nil {
				return changed
			}
			resolved, e := filepath.Rel(dir, real)
			if e != nil || !filepath.IsLocal(resolved) || gapGitSegment(resolved) {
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

func gapGitSegment(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}
