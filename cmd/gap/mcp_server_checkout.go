package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (p gapProject) publishable(ctx context.Context, publication map[string][]byte) bool {
	primary, e := gapGit(ctx, p.Source, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if e != nil || !strings.HasPrefix(primary, "origin/") {
		return false
	}
	branch, e := gapGit(ctx, p.Source, "symbolic-ref", "--short", "HEAD")
	if e != nil || branch != strings.TrimPrefix(primary, "origin/") {
		return false
	}
	paths := []string{"global", "skills", "gap.toml", "gap.lock"}
	raw, e := gapGit(ctx, p.Source, append([]string{"ls-tree", "-rz", "refs/remotes/origin/HEAD", "--"}, paths...)...)
	if e != nil {
		return false
	}
	expected := map[string][]string{}
	for _, line := range strings.Split(raw, "\x00") {
		if line == "" {
			continue
		}
		h, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(h)
		if !ok || len(f) != 3 || f[1] != "blob" || !filepath.IsLocal(path) {
			return false
		}
		expected[path] = f
	}
	ignoredRaw, e := gapGit(ctx, p.Source, append([]string{"ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--"}, paths...)...)
	if e != nil {
		return false
	}
	ignored := map[string]bool{}
	for _, path := range strings.Split(ignoredRaw, "\x00") {
		ignored[path] = true
	}
	var total int64
	for _, prefix := range paths {
		e := filepath.WalkDir(filepath.Join(p.Source, prefix), func(path string, d fs.DirEntry, e error) error {
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				return nil
			}
			rel, e := filepath.Rel(p.Source, path)
			if e != nil {
				return e
			}
			fields := expected[filepath.ToSlash(rel)]
			if fields == nil && ignored[filepath.ToSlash(rel)] && !ignoredPathBlocks(rel) {
				return nil
			}
			if len(fields) != 3 || !slices.Contains([]string{"100644", "100755"}, fields[0]) {
				return errPolicyChanged
			}
			info, e := d.Info()
			if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 != 0 != (fields[0] == "100755") {
				return errPolicyChanged
			}
			total += info.Size()
			if total > 256<<20 {
				return errPolicyChanged
			}
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			defer f.Close()
			h := sha1.New()
			fmt.Fprintf(h, "blob %d\x00", info.Size())
			var captured bytes.Buffer
			var dst io.Writer = h
			keep := rel == filepath.Join("global", "AGENTS.md") || filepath.Dir(rel) == filepath.Join("global", "commands") && filepath.Ext(rel) == ".md"
			if keep {
				if info.Size() > 2<<20 {
					return errPolicyChanged
				}
				dst = io.MultiWriter(h, &captured)
			}
			n, e := io.Copy(dst, io.LimitReader(f, info.Size()+1))
			if e != nil || n != info.Size() || fmt.Sprintf("%x", h.Sum(nil)) != fields[2] {
				return errPolicyChanged
			}
			if keep {
				publication[filepath.ToSlash(rel)] = captured.Bytes()
			}
			delete(expected, filepath.ToSlash(rel))
			return nil
		})
		if e != nil {
			return false
		}
	}
	return len(expected) == 0
}
