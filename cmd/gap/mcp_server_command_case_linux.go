package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func init() {
	commandDirNormalizationSensitive = func(root *os.Root) bool {
		f, err := root.Open(".")
		if err != nil {
			return false
		}
		defer f.Close()
		var fs unix.Statfs_t
		if unix.Fstatfs(int(f.Fd()), &fs) == nil {
			switch uint32(fs.Type) {
			case unix.EXT4_SUPER_MAGIC, unix.TMPFS_MAGIC, unix.F2FS_SUPER_MAGIC, unix.XFS_SUPER_MAGIC:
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
		return observedCaseSensitivity(root, f)
	}
}
