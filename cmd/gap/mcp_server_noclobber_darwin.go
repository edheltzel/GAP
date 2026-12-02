package main

import "golang.org/x/sys/unix"

func init() {
	gapSwap = func(from int, a string, to int, b string) error {
		return unix.RenameatxNp(from, a, to, b, unix.RENAME_SWAP)
	}
	gapMoveExclusive = func(from int, a string, to int, b string) error {
		return unix.RenameatxNp(from, a, to, b, unix.RENAME_EXCL)
	}
}
