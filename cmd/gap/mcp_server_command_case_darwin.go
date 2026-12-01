package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func init() {
	commandDirCaseSensitive = func(root *os.Root) bool {
		f, err := root.Open(".")
		if err != nil {
			return false
		}
		defer f.Close()
		const pcCaseSensitive = 11
		v, err := unix.Fpathconf(int(f.Fd()), pcCaseSensitive)
		return err == nil && v == 1
	}
}
