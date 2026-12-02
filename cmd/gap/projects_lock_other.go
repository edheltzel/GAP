//go:build !unix

package main

import (
	"context"
	"os"
	"os/exec"
)

func giveTUILock(_ context.Context, cmd *exec.Cmd, _ string) (func(), error) {
	if isRefHandoff(cmd) {
		return nil, errGapLockUnavailable
	}
	return func() {}, nil
}
func takeTUILock(string) (func(), bool) { return nil, false }

func gapOwnedFile(os.FileInfo) bool { return false }

func tryLockGapMutations(string) (func(), error) {
	return nil, errGapLockUnavailable
}

func lockProjects(string) (func(), error) {
	return func() {}, nil
}

func lockPath(string) (func(), error) {
	return func() {}, nil
}
