package main

import (
	"os"
	"path/filepath"
	"slices"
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

// localCommandNameKey is the name key for the local owner check. Names keep their exact spelling, and a name
// takes the key of an earlier one only when the filesystem confirms the two alias: for a pair whose folded forms
// match, it creates a temp file named with the earlier name in each resolved command folder, looks it up under
// the new name, and removes it. A folder that cannot be probed cannot be published to, so it confirms nothing.
func localCommandNameKey(home string) func(string) string {
	var dirs []string
	for _, dest := range commandDests(home, "command.md") {
		dir := filepath.Dir(dest)
		for {
			if _, err := os.Lstat(dir); err == nil || dir == home || filepath.Dir(dir) == dir {
				break
			}
			dir = filepath.Dir(dir)
		}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil && !slices.Contains(dirs, resolved) {
			dirs = append(dirs, resolved)
		}
	}
	var seen []string
	return func(name string) string {
		for _, prev := range seen {
			if prev == name {
				return prev
			}
			if foldedCommandName(prev) == foldedCommandName(name) && slices.ContainsFunc(dirs, func(dir string) bool { return probeAlias(dir, prev, name) }) {
				return prev
			}
		}
		seen = append(seen, name)
		return name
	}
}

// probeAlias reports whether dir resolves name b to the file named a. It creates a under its literal name in a
// short temp folder inside dir, so the probe has the same naming rules and length limit as a real command.
func probeAlias(dir, a, b string) bool {
	tmp, err := os.MkdirTemp(dir, ".gap-case-probe-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(tmp)
	f, err := os.OpenFile(filepath.Join(tmp, a), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	f.Close()
	x, err := os.Lstat(filepath.Join(tmp, a))
	if err != nil {
		return false
	}
	y, err := os.Lstat(filepath.Join(tmp, b))
	return err == nil && os.SameFile(x, y)
}
