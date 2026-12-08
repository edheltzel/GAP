//go:build unix

package find

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

func Lock(dir string) (func(), error) {
	return lock(dir, syscall.LOCK_EX)
}

// RLock holds a shared lock until the returned function runs. Writers wait, so a
// reader that has opened the manifest keeps every segment it names until it finishes.
func RLock(dir string) (func(), error) {
	return lock(dir, syscall.LOCK_SH)
}

func lock(dir string, mode int) (func(), error) {
	path := filepath.Join(dir, "lock")
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if mode == syscall.LOCK_EX {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		flags = os.O_RDWR | os.O_CREATE | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is not a plain directory; remove it and run gap reindex --keywords", dir)
	}
	if mode == syscall.LOCK_EX {
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := lockFile(f, path, mode == syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), mode)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	unlock := func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
	if mode == syscall.LOCK_EX {
		if err := tighten(dir); err != nil {
			unlock()
			return nil, err
		}
	}
	return unlock, nil
}

func nlink(info fs.FileInfo) (uint64, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Nlink), true
}

func linked(path string, info fs.FileInfo) bool {
	n, ok := nlink(info)
	return ok && n > 1
}

func lockFile(f *os.File, path string, private bool) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; remove it and run gap reindex", path)
	}
	if !private {
		return nil
	}
	if linked(path, info) {
		return fmt.Errorf("%s has another name; remove the extra link and run gap reindex", path)
	}
	return f.Chmod(0o600)
}

func copyPrivate(path string) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; remove it and run gap reindex", path)
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".copy-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if _, err := io.Copy(f, in); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func tighten(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a link; remove it and run gap reindex --keywords", path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(path, 0o700)
		}
		if !d.Type().IsRegular() || path == filepath.Join(dir, "lock") {
			return nil
		}
		if linked(path, info) {
			return copyPrivate(path)
		}
		return os.Chmod(path, 0o600)
	})
}
