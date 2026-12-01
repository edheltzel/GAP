//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func gapOwnedFile(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

func lockGapMutations(home string) (func(), error) {
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	mode := syscall.LOCK_SH
	if _, err := os.Stat(home); os.IsNotExist(err) {
		mode = syscall.LOCK_EX
	}
	parent, err := flockDirectory(filepath.Dir(home), mode)
	if mode == syscall.LOCK_SH && os.IsPermission(err) {
		return flockDirectory(home, syscall.LOCK_EX)
	}
	if err != nil {
		return nil, err
	}
	if mode == syscall.LOCK_EX {
		return parent, nil
	}
	own, err := flockDirectory(home, syscall.LOCK_EX)
	if err != nil {
		parent()
		return nil, err
	}
	return func() { own(); parent() }, nil
}

func flockDirectory(path string, mode int) (func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, errGapMutationBusy
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

func lockProjects(home string) (func(), error) {
	return lockPath(projectsPath(home) + ".lock")
}

func lockPath(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
