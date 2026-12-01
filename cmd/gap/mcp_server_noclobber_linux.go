package main

import "golang.org/x/sys/unix"

func init() {
	gapMoveExclusive = func(from int, a string, to int, b string) error {
		return unix.Renameat2(from, a, to, b, unix.RENAME_NOREPLACE)
	}
}
