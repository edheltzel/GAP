package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func gapCaptureStore(ctx context.Context, home, dir, scratch, commit, tree string) (checkout, state string, err error) {
	path, state, root, err := gapCaptureCheckout(ctx, home, dir, scratch, commit, tree)
	if root != nil {
		root.Close()
	}
	return path, state, err
}

func gapCaptureCheckout(ctx context.Context, home, dir, scratch, commit, tree string) (checkout, state string, root *os.Root, err error) {
	if e := gapKnownParent(home, dir); e != nil {
		return "", "", nil, e
	}
	base, e := os.OpenRoot(home)
	if e != nil {
		return "", "", nil, e
	}
	defer base.Close()
	rel, e := gapRelative(home, dir)
	if e != nil {
		return "", "", nil, e
	}
	st, e := base.Lstat(rel)
	if os.IsNotExist(e) {
		return "", storeMissing, nil, nil
	}
	if e != nil {
		return "", "", nil, e
	}
	if !st.IsDir() || !isHexLen(commit, 40) {
		return "", storeChanged, nil, nil
	}
	src, e := base.OpenRoot(rel)
	if e != nil {
		fail, failed, cause := captureFailure(captureReadError(e))
		return fail, failed, nil, cause
	}
	defer src.Close()
	opened, e := src.Stat(".")
	if e != nil {
		fail, failed, cause := captureFailure(captureReadError(e))
		return fail, failed, nil, cause
	}
	if !os.SameFile(st, opened) {
		return "", storeChanged, nil, nil
	}
	for _, name := range []string{".git", ".git/objects"} {
		st, e := src.Lstat(name)
		if e != nil && !errors.Is(e, fs.ErrNotExist) {
			return "", "", nil, e
		}
		if e != nil || !st.IsDir() {
			if _, err := base.Lstat(rel); err != nil {
				fail, failed, cause := captureFailure(captureReadError(err))
				return fail, failed, nil, cause
			}
			return "", storeChanged, nil, nil
		}
	}
	path, e := os.MkdirTemp(scratch, "verified-")
	if e != nil {
		return "", "", nil, e
	}
	if _, e := gapGit(ctx, path, "init", "-q", "--template="); e != nil {
		return "", "", nil, e
	}
	dst, e := os.OpenRoot(path)
	if e != nil {
		return "", "", nil, e
	}
	defer dst.Close()
	var entries []captureEntry
	captured, e := gapCaptureEntries(ctx, src, dst, scratch, &entries)
	if e != nil {
		fail, failed, cause := captureFailure(e)
		return fail, failed, nil, cause
	}
	private, e := dst.Stat(".")
	if e != nil {
		return "", "", nil, e
	}
	bound, e := os.OpenRoot(path)
	if e != nil {
		return "", "", nil, e
	}
	openedPrivate, e := bound.Stat(".")
	if e != nil {
		bound.Close()
		return "", "", nil, e
	}
	if !os.SameFile(private, openedPrivate) {
		bound.Close()
		return "", "", nil, errors.New("private checkout replaced during verification")
	}
	defer func() {
		if err != nil || state != storeOK {
			bound.Close()
			root = nil
			return
		}
		current, e := bound.Stat(".")
		if e != nil {
			bound.Close()
			checkout, state, root, err = "", "", nil, e
			return
		}
		if !os.SameFile(openedPrivate, current) {
			bound.Close()
			checkout, state, root, err = "", "", nil, errors.New("private checkout replaced during verification")
		}
	}()
	state, e = verifyCapturedStore(ctx, bound, commit, tree)
	if e != nil {
		return "", "", nil, e
	}
	if state == storeMissing {
		return "", "", nil, errors.New("private checkout changed during verification")
	}
	if state != storeOK {
		return "", state, nil, nil
	}
	current, validation := gapCaptureEntries(ctx, src, nil, scratch, nil)
	if validation == nil {
		validation = validateCaptureEntries(ctx, src, entries)
	}
	if validation != nil && !errors.Is(validation, errCaptureChanged) {
		fail, failed, cause := captureFailure(validation)
		return fail, failed, nil, cause
	}
	live, err := base.Lstat(rel)
	if os.IsNotExist(err) {
		return "", storeMissing, nil, nil
	}
	if err != nil {
		return "", "", nil, err
	}
	if validation != nil || !os.SameFile(opened, live) || !bytes.Equal(captured, current) {
		return "", storeChanged, nil, nil
	}
	return path, storeOK, bound, nil
}

func verifyCapturedStore(ctx context.Context, root *os.Root, commit, tree string) (string, error) {
	if missing, err := privateGitMissing(root); err != nil || missing {
		if missing {
			return "", errors.New("private checkout metadata missing")
		}
		return "", err
	}
	actual, err := gapGitAt(ctx, root, "", "rev-parse", "--verify", commit+"^{tree}")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || tree != "" && tree != actual {
		if missing, e := privateGitMissing(root); e != nil || missing {
			if missing {
				return "", errors.New("private checkout metadata missing")
			}
			return "", e
		}
		return storeChanged, nil
	}
	if _, err := gapGitAt(ctx, root, "", "fsck", "--no-reflogs", "--no-dangling", commit); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if missing, e := privateGitMissing(root); e != nil || missing {
			if missing {
				return "", errors.New("private checkout metadata missing")
			}
			return "", e
		}
		return storeChanged, nil
	}
	return gapStoreCheckRoot(ctx, root, actual)
}

func privateGitMissing(root *os.Root) (bool, error) {
	for _, name := range []string{".git", ".git/objects"} {
		st, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) || err == nil && !st.IsDir() {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	}
	return false, nil
}

var errCaptureChanged = errors.New("checkout changed during capture")
var errCaptureMissing = errors.New("checkout entry disappeared")

func captureReadError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errors.Join(errCaptureMissing, err)
	}
	return err
}

func captureFailure(err error) (string, string, error) {
	switch {
	case errors.Is(err, errCaptureMissing):
		return "", storeMissing, nil
	case errors.Is(err, errCaptureChanged):
		return "", storeChanged, nil
	default:
		return "", "", err
	}
}

type captureEntry struct {
	name string
	info os.FileInfo
}

func sameEntryMetadata(a, b os.FileInfo) bool {
	left, leftOK := statPrint(a)
	right, rightOK := statPrint(b)
	return leftOK == rightOK && left == right && os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func gapCaptureEntries(ctx context.Context, src, dst *os.Root, scratch string, checked *[]captureEntry) ([]byte, error) {
	digest := sha256.New()
	var size int64
	entries := 0

	entryInfo := func(name string, d fs.DirEntry) (os.FileInfo, error) {
		info, err := d.Info()
		if err == nil && checked != nil {
			*checked = append(*checked, captureEntry{name, info})
		}
		return info, captureReadError(err)
	}
	e := fs.WalkDir(src.FS(), ".", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return captureReadError(e)
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		entries++
		if entries > 100000 {
			return errors.New("checkout entry limit exceeded")
		}
		if name == "." || name == ".git" || name == ".git/objects" {
			info, err := entryInfo(name, d)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return errors.New("invalid checkout directory")
			}
			fmt.Fprintf(digest, "dir %q\n", name)
			return nil
		}
		if name == ".git/config" {
			st, e := entryInfo(name, d)
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() || st.Size() > 1<<20 {
				return errors.New("invalid checkout metadata")
			}
			f, e := src.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if e != nil {
				return captureReadError(e)
			}
			defer f.Close()
			actual, e := f.Stat()
			if e != nil {
				return e
			}
			if !sameEntryMetadata(actual, st) {
				return errCaptureChanged
			}
			b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
			if e != nil {
				return e
			}
			if int64(len(b)) != st.Size() {
				return errCaptureChanged
			}
			fmt.Fprintf(digest, "config %d\n", len(b))
			digest.Write(b)
			if dst == nil {
				return nil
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
			_, e = gapGitAt(ctx, dst, "", "config", "--no-includes", "--file", cfg.Name(), "--name-only", "--list")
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
		info, e := entryInfo(name, d)
		if e != nil {
			return e
		}
		switch {
		case info.IsDir():
			fmt.Fprintf(digest, "dir %q\n", name)
			if dst == nil {
				return nil
			}
			return dst.MkdirAll(name, 0700)
		case info.Mode()&fs.ModeSymlink != 0:
			if strings.HasPrefix(filepath.ToSlash(name), ".git/") {
				return errors.New("indirect git metadata")
			}
			link, e := src.Readlink(name)
			if e != nil {
				return captureReadError(e)
			}
			fmt.Fprintf(digest, "link %q %q\n", name, link)
			if dst == nil {
				return nil
			}
			return dst.Symlink(link, name)
		case info.Mode().IsRegular():
			size += info.Size()
			if size > 512<<20 {
				return errors.New("checkout byte limit exceeded")
			}
			f, e := src.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if e != nil {
				return captureReadError(e)
			}
			defer f.Close()
			actual, e := f.Stat()
			if e != nil {
				return e
			}
			if !sameEntryMetadata(actual, info) {
				return errCaptureChanged
			}
			fmt.Fprintf(digest, "file %q %d %d\n", name, actual.Mode().Perm(), info.Size())
			var writer io.Writer = digest
			var out *os.File
			if dst != nil {
				out, e = dst.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if e != nil {
					return e
				}
				writer = io.MultiWriter(out, digest)
			}
			n, e := io.Copy(writer, io.LimitReader(f, info.Size()+1))
			if out != nil {
				if e == nil {
					e = out.Chmod(actual.Mode().Perm())
				}
				e = errors.Join(e, out.Close())
			}
			if e != nil {
				return e
			}
			if n != info.Size() {
				return errCaptureChanged
			}
			return nil
		default:
			return errors.New("unexpected checkout entry")
		}
	})
	if e != nil {
		return nil, e
	}
	return digest.Sum(nil), nil
}

func validateCaptureEntries(ctx context.Context, src *os.Root, entries []captureEntry) error {
	var changed error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := src.Lstat(entry.name)
		if err != nil {
			return captureReadError(err)
		}
		if !sameEntryMetadata(entry.info, info) {
			changed = errCaptureChanged
		}
	}
	return changed
}
