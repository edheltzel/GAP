//go:build !unix

package main

import "os"

func gapOwnedFile(os.FileInfo) bool { return false }

func lockGapMutations(string) (func(), error) {
	return nil, errGapLockUnavailable
}

func lockProjects(string) (func(), error) {
	return func() {}, nil
}

func lockPath(string) (func(), error) {
	return func() {}, nil
}
