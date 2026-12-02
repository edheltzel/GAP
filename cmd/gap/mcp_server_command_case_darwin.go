package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func init() {
	commandDirExFAT = func(root *os.Root) bool {
		f, err := root.Open(".")
		if err != nil {
			return false
		}
		defer f.Close()
		var fs unix.Statfs_t
		return unix.Fstatfs(int(f.Fd()), &fs) == nil && unix.ByteSliceToString(fs.Fstypename[:]) == "exfat"
	}
	commandDirNormalizationSensitive = func(root *os.Root) bool {
		f, err := root.Open(".")
		if err != nil {
			return false
		}
		defer f.Close()
		var fs unix.Statfs_t
		if unix.Fstatfs(int(f.Fd()), &fs) == nil {
			switch unix.ByteSliceToString(fs.Fstypename[:]) {
			case "apfs", "hfs":
				return false
			case "exfat":
				return true
			}
		}
		return observedNormalizationSensitivity(root, f)
	}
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
