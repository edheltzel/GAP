package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func gapCaptureStore(ctx context.Context, home, dir, scratch, commit, tree string) (string, string, error) {
	if e := gapKnownParent(home, dir); e != nil {
		return "", "", e
	}
	base, e := os.OpenRoot(home)
	if e != nil {
		return "", "", e
	}
	defer base.Close()
	rel, e := gapRelative(home, dir)
	if e != nil {
		return "", "", e
	}
	st, e := base.Lstat(rel)
	if os.IsNotExist(e) {
		return "", storeMissing, nil
	}
	if e != nil {
		return "", "", e
	}
	if !st.IsDir() || !isHexLen(commit, 40) {
		return "", storeChanged, nil
	}
	src, e := base.OpenRoot(rel)
	if e != nil {
		return "", "", e
	}
	defer src.Close()
	opened, e := src.Stat(".")
	if e != nil || !os.SameFile(st, opened) {
		return "", storeChanged, nil
	}
	for _, name := range []string{".git", ".git/objects"} {
		st, e := src.Lstat(name)
		if e != nil || !st.IsDir() {
			return "", storeChanged, nil
		}
	}
	path, e := os.MkdirTemp(scratch, "verified-")
	if e != nil {
		return "", "", e
	}
	if _, e := gapGit(ctx, path, "init", "-q", "--template="); e != nil {
		return "", "", e
	}
	dst, e := os.OpenRoot(path)
	if e != nil {
		return "", "", e
	}
	defer dst.Close()
	var size int64
	entries := 0
	e = fs.WalkDir(src.FS(), ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		entries++
		if entries > 100000 {
			return errors.New("checkout entry limit exceeded")
		}
		if name == "." || name == ".git" || name == ".git/objects" {
			return nil
		}
		if name == ".git/config" {
			st, e := d.Info()
			if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
				return errors.New("invalid checkout metadata")
			}
			f, e := src.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if e != nil {
				return e
			}
			defer f.Close()
			actual, e := f.Stat()
			if e != nil || !os.SameFile(actual, st) {
				return errors.New("checkout metadata changed")
			}
			b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
			if e != nil || int64(len(b)) != st.Size() {
				return errors.New("checkout metadata changed")
			}
			cfg, e := os.CreateTemp(scratch, "config-")
			if e != nil {
				return e
			}
			defer os.Remove(cfg.Name())
			_, e = cfg.Write(b)
			if e = errors.Join(e, cfg.Close()); e != nil {
				return e
			}
			_, e = gapGit(ctx, path, "config", "--no-includes", "--file", cfg.Name(), "--name-only", "--list")
			return e
		}
		if !strings.HasPrefix(name, ".git/") && gapGitSegment(name) {
			return errors.New("reserved git metadata path")
		}
		if strings.HasPrefix(name, ".git/") && name != ".git/shallow" {
			sub, ok := strings.CutPrefix(name, ".git/objects/")
			if !ok || sub == "info" {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			prefix, _, _ := strings.Cut(sub, "/")
			if prefix != "pack" && !isHexLen(prefix, 2) {
				return errors.New("unexpected object directory")
			}
		}
		name = filepath.FromSlash(name)
		info, e := d.Info()
		if e != nil {
			return e
		}
		switch {
		case info.IsDir():
			return dst.MkdirAll(name, 0700)
		case info.Mode()&fs.ModeSymlink != 0:
			if strings.HasPrefix(filepath.ToSlash(name), ".git/") {
				return errors.New("indirect git metadata")
			}
			link, e := src.Readlink(name)
			if e != nil {
				return e
			}
			return dst.Symlink(link, name)
		case info.Mode().IsRegular():
			size += info.Size()
			if size > 512<<20 {
				return errors.New("checkout byte limit exceeded")
			}
			f, e := src.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if e != nil {
				return e
			}
			defer f.Close()
			actual, e := f.Stat()
			if e != nil || !os.SameFile(actual, info) {
				return errors.New("checkout changed during capture")
			}
			out, e := dst.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			n, e := io.Copy(out, io.LimitReader(f, info.Size()+1))
			if e == nil {
				e = out.Chmod(actual.Mode().Perm())
			}
			e = errors.Join(e, out.Close())
			if e != nil {
				return e
			}
			if n != info.Size() {
				return errors.New("checkout changed during capture")
			}
			return nil
		default:
			return errors.New("unexpected checkout entry")
		}
	})
	if e != nil {
		return "", "", e
	}
	actual, e := gapGit(ctx, path, "rev-parse", "--verify", commit+"^{tree}")
	if e != nil || tree != "" && tree != actual {
		return "", storeChanged, nil
	}
	if _, e := gapGit(ctx, path, "fsck", "--no-reflogs", "--no-dangling", commit); e != nil {
		return "", storeChanged, nil
	}
	state, e := gapStoreCheck(ctx, path, actual)
	if e == nil && state == storeOK {
		live, err := base.Lstat(rel)
		if os.IsNotExist(err) {
			return "", storeMissing, nil
		}
		if err != nil {
			return "", "", err
		}
		if !os.SameFile(opened, live) {
			return "", storeChanged, nil
		}
	}
	return path, state, e
}
