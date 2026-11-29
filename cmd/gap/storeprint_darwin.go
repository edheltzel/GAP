package main

import (
	"io/fs"
	"syscall"
)

func statPrint(info fs.FileInfo) (statKey, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return statKey{}, false
	}
	return statKey{int64(st.Ctimespec.Sec), int64(st.Ctimespec.Nsec), uint64(st.Ino), uint64(st.Dev)}, true
}
