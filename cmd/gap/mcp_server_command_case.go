package main

import (
	"os"
	"path/filepath"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var commandDirCaseSensitive = func(*os.Root) bool { return false }

func foldedCommandName(name string) string {
	return norm.NFD.String(cases.Fold().String(norm.NFD.String(name)))
}

func commandNameKey(home string) func(string) string {
	identity := func(name string) string { return name }
	root, err := os.OpenRoot(home)
	if err != nil {
		return foldedCommandName
	}
	defer root.Close()
	for _, dest := range commandDests(home, "command.md") {
		rel, err := gapRelative(home, dest)
		if err != nil {
			return foldedCommandName
		}
		for dir := filepath.Dir(rel); ; dir = filepath.Dir(dir) {
			r, err := root.OpenRoot(dir)
			if err == nil {
				sensitive := commandDirCaseSensitive(r)
				r.Close()
				if !sensitive {
					return foldedCommandName
				}
				break
			}
			if !os.IsNotExist(err) || dir == "." {
				return foldedCommandName
			}
		}
	}
	return identity
}
