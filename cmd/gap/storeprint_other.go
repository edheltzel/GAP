//go:build !darwin && !linux

package main

import "io/fs"

func statPrint(fs.FileInfo) (statKey, bool) {
	return statKey{}, false
}
