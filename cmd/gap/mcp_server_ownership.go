package main

import (
	"path/filepath"
	"strings"
)

func gapLegacyOwner(rec stateEntry, home, dest string) bool {
	same := func(dir string) bool { return strings.EqualFold(filepath.Clean(dir), filepath.Clean(dest)) }
	check := func(root string, names []string) bool {
		for _, name := range names {
			for _, path := range skillDirs(root, name) {
				if same(path) {
					return true
				}
			}
		}
		return false
	}
	if check(home, rec.Skills) {
		return true
	}
	for root, names := range rec.ProjectSkills {
		if check(root, names) {
			return true
		}
	}
	for _, byName := range rec.Dests {
		for _, dirs := range byName {
			for _, dir := range dirs {
				if same(dir) {
					return true
				}
			}
		}
	}
	return false
}
