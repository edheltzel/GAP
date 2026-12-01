package main

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func init() {
	commandDirCaseSensitive = func(root *os.Root) bool {
		f, err := root.Open(".")
		if err != nil {
			return false
		}
		defer f.Close()
		var fs unix.Statfs_t
		fd := int(f.Fd())
		if unix.Fstatfs(fd, &fs) == nil {
			switch uint32(fs.Type) {
			case unix.EXT4_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.OVERLAYFS_SUPER_MAGIC, unix.F2FS_SUPER_MAGIC:
				const fsCasefold = 0x40000000
				if flags, err := unix.IoctlGetInt(fd, unix.FS_IOC_GETFLAGS); err == nil {
					return flags&fsCasefold == 0
				}
			}
		}
		names, _ := f.Readdirnames(64)
		for _, name := range names {
			other := strings.ToUpper(name)
			if other == name {
				other = strings.ToLower(name)
			}
			if other == name {
				continue
			}
			a, err := root.Lstat(name)
			if err != nil {
				continue
			}
			b, err := root.Lstat(other)
			if os.IsNotExist(err) {
				return true
			}
			if err == nil {
				return !os.SameFile(a, b)
			}
		}
		return false
	}
}
