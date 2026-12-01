//go:build !unix

package main

import (
	"os"
	"os/exec"
)

func giveTUILock(*exec.Cmd, string) (func(), error) { return func() {}, nil }
func takeTUILock(string) (func(), bool)             { return nil, false }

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
