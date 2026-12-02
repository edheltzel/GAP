package main

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var commandDirCaseSensitive = func(*os.Root) bool { return false }
var commandDirNormalizationSensitive = func(*os.Root) bool { return false }
var commandDirExFAT = func(*os.Root) bool { return false }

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

func commandNameKey(home string, subdir ...string) func(string) string {
	root, err := os.OpenRoot(home)
	if err != nil {
		return foldedCommandName
	}
	defer root.Close()
	for dir := filepath.Clean(filepath.Join(subdir...)); ; dir = filepath.Dir(dir) {
		r, err := root.OpenRoot(dir)
		if err != nil {
			if !os.IsNotExist(err) || dir == "." {
				return foldedCommandName
			}
			continue
		}
		defer r.Close()
		caseSensitive, normalizationSensitive := commandDirCaseSensitive(r), commandDirNormalizationSensitive(r)
		switch {
		case caseSensitive && normalizationSensitive:
			return func(name string) string { return name }
		case caseSensitive:
			return norm.NFD.String
		case normalizationSensitive && commandDirExFAT(r):
			return func(name string) string {
				return strings.Map(func(r rune) rune {
					if r > 0xffff {
						return r
					}
					return unicode.ToUpper(r)
				}, name)
			}
		case normalizationSensitive:
			return func(name string) string { return cases.Fold().String(name) }
		default:
			return foldedCommandName
		}
	}
}
