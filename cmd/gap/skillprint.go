package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func skillPrintPath(e manifestEntry, src, name string, d skillDest) string {
	return printPath(e.Path, strings.Join([]string{"skill", d.Dir, src, strconv.FormatBool(d.Eve), renamedTo(e, name)}, "\x00"))
}

func skillPrintMatches(e manifestEntry, src, name string, d skillDest, git *gitInitCache) bool {
	want := savedPrint(skillPrintPath(e, src, name, d))
	if want == "" {
		return false
	}
	got, ok := skillPrint(src, d.Dir, git)
	return ok && got == want
}

func destPrints(src string, dests []skillDest, git *gitInitCache) map[string]string {
	prints := map[string]string{}
	for _, d := range dests {
		if sum, ok := skillPrint(src, d.Dir, git); ok {
			prints[d.Dir] = sum
		}
	}
	return prints
}

func checkedDestTree(e manifestEntry, src, name string, d skillDest, before, want string, git *gitInitCache) (string, error) {
	got, err := treeHash(d.Dir)
	if err != nil || got != want || before == "" {
		return got, err
	}
	path := skillPrintPath(e, src, name, d)
	if before != savedPrint(path) {
		if after, ok := skillPrint(src, d.Dir, git); ok && after == before {
			writePrint(path, after)
		}
	}
	return got, nil
}

func realSkillDir(e manifestEntry, name string) string {
	src := entrySkillDir(e, name)
	if src == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(src); err == nil && insideCheckout(e.Path, real) {
		return real
	}
	return ""
}

func skillPrint(src, dest string, git *gitInitCache) (string, bool) {
	start := time.Now()
	if real, err := filepath.EvalSymlinks(src); err != nil || real != src {
		return "", false
	}
	h := sha256.New()
	exe, err := selfPath()
	if err != nil || !printEntry(h, "exe", exe, true, start) || !printGitInputs(h, start) {
		return "", false
	}
	scratch, ok := git.print()
	if !ok {
		return "", false
	}
	fmt.Fprintf(h, "init %s\n", scratch)
	if !printTree(h, "src", src, start) || !printTree(h, "dest", dest, start) {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

type gitInitCache struct {
	once sync.Once
	sum  string
	ok   bool
}

var (
	gitInitProbe = probeGitInit
	runGitInit   = &gitInitCache{}
)

func (c *gitInitCache) print() (string, bool) {
	if c == nil {
		c = runGitInit
	}
	c.once.Do(func() { c.sum, c.ok = gitInitProbe() })
	return c.sum, c.ok
}

func probeGitInit() (string, bool) {
	if !gitPathsAbsolute() {
		return "", false
	}
	tmp, err := os.MkdirTemp("", "gap-tree-")
	if err != nil {
		return "", false
	}
	defer os.RemoveAll(tmp)
	cmd := exec.Command("git", "init", "-q", "--bare", tmp)
	cmd.Dir, cmd.Env = os.TempDir(), gitEnv()
	if cmd.Run() != nil {
		return "", false
	}
	h := sha256.New()
	if !printScratchConfig(h, tmp) || !printScratchAttributes(h, tmp) {
		return "", false
	}
	for _, rel := range []string{"index", filepath.Join("objects", "info", "alternates")} {
		if !printScratchFile(h, tmp, rel) {
			return "", false
		}
	}
	info := filepath.Join(tmp, "info")
	err = filepath.WalkDir(info, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == info {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(tmp, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			fmt.Fprintf(h, "dir %q\n", rel)
			return nil
		}
		if !printScratchFile(h, tmp, rel) {
			return errPrintMiss
		}
		return nil
	})
	if err != nil {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

func printScratchConfig(w io.Writer, tmp string) bool {
	cmd := exec.Command("git", "-C", tmp, "config", "--list", "--show-origin", "-z")
	cmd.Dir, cmd.Env = os.TempDir(), gitEnv()
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	fmt.Fprintf(w, "config %d\n", len(out))
	if _, err := w.Write(out); err != nil {
		return false
	}
	seen := map[string]bool{}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		name, ok := strings.CutPrefix(fields[i], "file:")
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(tmp, path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		fmt.Fprintf(w, "origin %q %d\n", name, len(data))
		if _, err := w.Write(data); err != nil {
			return false
		}
	}
	return true
}

func printScratchAttributes(w io.Writer, tmp string) bool {
	cmd := exec.Command("git", "-C", tmp, "config", "--type=path", "--get", "core.attributesFile")
	cmd.Dir, cmd.Env = os.TempDir(), gitEnv()
	out, err := cmd.Output()
	path := strings.TrimSuffix(string(out), "\n")
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == 1 && path == "":
		path = defaultAttributesFile()
		if path == "" {
			fmt.Fprintln(w, "attributes none")
			return true
		}
		if !filepath.IsAbs(path) {
			return false
		}
	case err != nil || path == "":
		return false
	case !filepath.IsAbs(path):
		if slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "..") {
			return false
		}
		fmt.Fprintf(w, "attributes tree %q\n", path)
		return true
	}
	data, err := readAttributes(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(w, "attributes missing %q\n", path)
		return true
	}
	if err != nil {
		return false
	}
	if hasFilter(data) {
		return false
	}
	fmt.Fprintf(w, "attributes %q %d\n", path, len(data))
	_, err = w.Write(data)
	return err == nil
}

func defaultAttributesFile() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "git", "attributes")
	}
	if home := os.Getenv("HOME"); home != "" {
		return filepath.Join(home, ".config", "git", "attributes")
	}
	return ""
}

func printScratchFile(w io.Writer, root, rel string) bool {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(w, "absent %q\n", rel)
		return true
	}
	if err != nil || rel == filepath.Join("info", "attributes") && hasFilter(data) {
		return false
	}
	fmt.Fprintf(w, "file %q %d\n", rel, len(data))
	_, err = w.Write(data)
	return err == nil
}

func printTree(w io.Writer, label, dir string, start time.Time) bool {
	if !printEntry(w, label, dir, false, start) {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	fmt.Fprintf(w, "%s real %q\n", label, real)
	return filepath.WalkDir(real, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(real, path)
		if err != nil {
			return err
		}
		if !printEntry(w, label+" "+rel, path, false, start) {
			return errPrintMiss
		}
		if strings.EqualFold(d.Name(), ".gitattributes") && !d.IsDir() && (!d.Type().IsRegular() || namesFilter(path)) {
			return errPrintMiss
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(path)
			if err != nil || !withinRoot(real, target) {
				return errPrintMiss
			}
			fmt.Fprintf(w, "%s %q resolves %q\n", label, rel, target)
		}
		return nil
	}) == nil
}
