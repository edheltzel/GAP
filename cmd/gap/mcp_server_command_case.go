package main

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var commandDirCaseSensitive = func(*os.Root) bool { return false }
var commandDirNormalizationSensitive = func(*os.Root) bool { return false }

func observedCaseSensitivity(root *os.Root, f *os.File) bool {
	return observedCommandSpelling(root, f, func(name string) string {
		if other := strings.ToUpper(name); other != name {
			return other
		}
		return strings.ToLower(name)
	})
}

func observedNormalizationSensitivity(root *os.Root, f *os.File) bool {
	return observedCommandSpelling(root, f, func(name string) string {
		if other := norm.NFD.String(name); other != name {
			return other
		}
		return norm.NFC.String(name)
	})
}

func observedCommandSpelling(root *os.Root, f *os.File, alternate func(string) string) bool {
	names, _ := f.Readdirnames(64)
	for _, name := range names {
		other := alternate(name)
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

func foldedCommandName(name string) string {
	return norm.NFD.String(cases.Fold().String(norm.NFD.String(name)))
}

func commandNameKey(home string) func(string) string {
	normalizationSensitive := true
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
				if sensitive && normalizationSensitive {
					normalizationSensitive = commandDirNormalizationSensitive(r)
				}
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
	if !normalizationSensitive {
		return norm.NFD.String
	}
	return func(name string) string { return name }
}

// localCommandNameKey is the case rule for the local owner check: it resolves each command folder through
// links before probing it, since a local publish writes through linked folders, and folds names only when a
// folder is case-insensitive. It never folds by Unicode normalization alone: that probe cannot tell an
// unknown filesystem from a normalization-insensitive one, and a false merge would refuse distinct names.
func localCommandNameKey(home string) func(string) string {
	for _, dest := range commandDests(home, "command.md") {
		dir := filepath.Dir(dest)
		for {
			if _, err := os.Lstat(dir); err == nil || dir == home || filepath.Dir(dir) == dir {
				break
			}
			dir = filepath.Dir(dir)
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return foldedCommandName
		}
		r, err := os.OpenRoot(resolved)
		if err != nil {
			return foldedCommandName
		}
		sensitive := commandDirCaseSensitive(r)
		r.Close()
		if !sensitive {
			return foldedCommandName
		}
	}
	return func(name string) string { return name }
}
