//go:build unix

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

func gapOwnedFile(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

const tuiLockFD = "GAP_TUI_MUTATION_LOCK_FD"

func giveTUILock(ctx context.Context, cmd *exec.Cmd, home string) (func(), error) {
	p, err := waitMutationLock(ctx, func() (*os.File, error) { return flockFile(home, syscall.LOCK_EX) })
	if err != nil {
		return nil, err
	}
	if err := recoverRefSave(home); err != nil {
		p.Close()
		return nil, err
	}
	fd := len(cmd.ExtraFiles) + 3
	cmd.ExtraFiles = append(cmd.ExtraFiles, p)
	cmd.Env = append(cmd.Environ(), tuiLockFD+"="+strconv.Itoa(fd))
	return func() { p.Close() }, nil
}
func takeTUILock(home string) (func(), bool) {
	s, ok := os.LookupEnv(tuiLockFD)
	if !ok {
		return nil, false
	}
	os.Unsetenv(tuiLockFD)
	fd, e := strconv.Atoi(s)
	if e != nil || fd < 3 || fd > 256 {
		return nil, false
	}
	var got, want syscall.Stat_t
	if syscall.Fstat(fd, &got) != nil || syscall.Stat(home, &want) != nil || got.Dev != want.Dev || got.Ino != want.Ino || got.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, false
	}
	if syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return nil, false
	}
	syscall.CloseOnExec(fd)
	return func() { syscall.Close(fd) }, true
}

func tryLockGapMutations(home string) (func(), error) {
	release, err := lockMutationDirectories(home)
	if err != nil {
		return nil, err
	}
	if err := recoverRefSave(home); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func lockMutationDirectories(home string) (func(), error) {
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
	f, err := flockFile(path, mode)
	if err != nil {
		return nil, err
	}
	return func() { f.Close() }, nil
}

func flockFile(path string, mode int) (*os.File, error) {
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
	return f, nil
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
