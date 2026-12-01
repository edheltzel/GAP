package main

import (
	"os"
	"path/filepath"
	"strings"
)

var commandDirCaseSensitive = func(*os.Root) bool { return false }

func commandNameKey(home string) func(string) string {
	identity := func(name string) string { return name }
	root, err := os.OpenRoot(home)
	if err != nil {
		return strings.ToLower
	}
	defer root.Close()
	for _, dest := range commandDests(home, "command.md") {
		rel, err := gapRelative(home, dest)
		if err != nil {
			return strings.ToLower
		}
		for dir := filepath.Dir(rel); ; dir = filepath.Dir(dir) {
			r, err := root.OpenRoot(dir)
			if err == nil {
				sensitive := commandDirCaseSensitive(r)
				r.Close()
				if !sensitive {
					return strings.ToLower
				}
				break
			}
			if !os.IsNotExist(err) || dir == "." {
				return strings.ToLower
			}
		}
	}
	return identity
}
