package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const printRace = 100 * time.Millisecond

var errPrintMiss = errors.New("stat fingerprint unavailable")

func printPath(store, key string) string {
	root := filepath.Dir(filepath.Dir(store))
	if filepath.Base(root) != "store" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(filepath.Dir(root), "state", "prints", hex.EncodeToString(sum[:]))
}

func savedPrint(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := strings.TrimSpace(string(data))
	if !isHexLen(sum, 64) {
		return ""
	}
	return sum
}

func writePrint(path, sum string) {
	if path == "" || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".print-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(sum + "\n")
	if errors.Join(err, tmp.Chmod(0o600), tmp.Close()) == nil {
		_ = os.Rename(tmp.Name(), path)
	}
}

func storePrintPath(dir, tree string) string {
	return printPath(dir, "store\x00"+dir+"\x00"+tree)
}

func storePrintMatches(dir, tree string) bool {
	want := savedPrint(storePrintPath(dir, tree))
	if want == "" {
		return false
	}
	got, ok := storePrint(dir)
	return ok && got == want
}

func saveStorePrint(dir, tree, before string, printed bool) {
	if !printed {
		return
	}
	path := storePrintPath(dir, tree)
	if before == savedPrint(path) {
		return
	}
	if after, ok := storePrint(dir); ok && after == before {
		writePrint(path, after)
	}
}

func checkedStore(dir, tree string) bool {
	before, printed := storePrint(dir)
	got, err := worktreeID(dir)
	if err != nil || got != tree {
		return false
	}
	saveStorePrint(dir, tree, before, printed)
	return true
}

var storePrintProbe func()

func storePrint(dir string) (string, bool) {
	if storePrintProbe != nil {
		storePrintProbe()
	}
	start := time.Now()
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return "", false
	}
	if _, ok := statPrint(info); !ok {
		return "", false
	}
	h := sha256.New()
	if !printGitInputs(h, start, filepath.Join(dir, ".git", "config")) {
		return "", false
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git", "config.worktree")); !errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	attributes := filepath.Join(".git", "info", "attributes")
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		inGit := rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator))
		if inGit && (d.Type()&fs.ModeSymlink != 0 || rel == ".git" && !d.IsDir()) {
			return errPrintMiss
		}
		if !printEntry(h, rel, path, false, start) {
			return errPrintMiss
		}
		if (strings.EqualFold(d.Name(), ".gitattributes") || strings.EqualFold(rel, attributes)) && (!d.Type().IsRegular() || namesFilter(path)) {
			return errPrintMiss
		}
		return nil
	})
	if err != nil {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

func printGitInputs(w io.Writer, start time.Time, local ...string) bool {
	if !gitPathsAbsolute() {
		return false
	}
	var env []string
	for _, kv := range slices.Sorted(slices.Values(gitEnv())) {
		if storePrintEnv(kv) {
			env = append(env, kv)
			fmt.Fprintf(w, "env %q\n", kv)
		}
	}
	system, ok := gitSystemFiles(env)
	if !ok {
		return false
	}
	configs, inputs := userGitInputs()
	for _, path := range append(append(system.configs, configs...), local...) {
		if !printConfig(w, path, 0, start) {
			return false
		}
	}
	for _, path := range append(system.inputs, inputs...) {
		if !printEntry(w, "input "+path, path, true, start) {
			return false
		}
	}
	for _, path := range append(system.inputs, inputs...) {
		if (slices.Contains(system.inputs, path) || filepath.Base(path) == "attributes") && namesFilter(path) {
			return false
		}
	}
	return true
}

func gitPathsAbsolute() bool {
	for _, name := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "XDG_CONFIG_HOME", "HOME"} {
		if value := os.Getenv(name); value != "" && !filepath.IsAbs(value) {
			return false
		}
	}
	return true
}

func namesFilter(path string) bool {
	data, err := readAttributes(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || hasFilter(data)
}

func readAttributes(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		info, err = os.Stat(path)
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errPrintMiss
	}
	return readRegular(path)
}

func hasFilter(data []byte) bool {
	return bytes.Contains(data, []byte("filter="))
}

type gitFiles struct {
	configs, inputs []string
}

var (
	gitSystemMu    sync.Mutex
	gitSystemByEnv = map[string]gitFiles{}
)

func gitSystemFiles(env []string) (gitFiles, bool) {
	key := strings.Join(env, "\x00")
	gitSystemMu.Lock()
	defer gitSystemMu.Unlock()
	if files, ok := gitSystemByEnv[key]; ok {
		return files, true
	}
	var files gitFiles
	for _, name := range []string{"GIT_CONFIG_SYSTEM", "GIT_ATTR_SYSTEM"} {
		path, err := git(os.TempDir(), "var", name)
		if err != nil || path == "" {
			if !gitTrue(os.Getenv(strings.Replace(name, "_SYSTEM", "_NOSYSTEM", 1))) {
				return files, false
			}
			continue
		}
		if name == "GIT_CONFIG_SYSTEM" {
			files.configs = append(files.configs, path)
		} else {
			files.inputs = append(files.inputs, path)
		}
	}
	gitSystemByEnv[key] = files
	return files, true
}

func printConfig(w io.Writer, path string, depth int, start time.Time) bool {
	if depth > 10 || !printEntry(w, "config "+path, path, true, start) {
		return false
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, found := strings.Cut(line, "=")
		if i := strings.LastIndex(key, "]"); i >= 0 {
			key = key[i+1:]
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "worktreeconfig" {
			return false
		}
		if !found || !slices.Contains([]string{"path", "excludesfile", "attributesfile"}, key) {
			continue
		}
		ref, ok := configPath(path, value, key == "path")
		if !ok {
			return false
		}
		switch key {
		case "path":
			ok = printConfig(w, ref, depth+1, start)
		case "attributesfile":
			ok = printEntry(w, "input "+ref, ref, true, start) && !namesFilter(ref)
		default:
			ok = printEntry(w, "input "+ref, ref, true, start)
		}
		if !ok {
			return false
		}
	}
	return true
}

func gitTrue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "yes", "on":
		return true
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	return err == nil && n != 0
}

func configPath(config, value string, relative bool) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "\"\\;#%") || slices.Contains(strings.Split(filepath.ToSlash(value), "/"), "..") {
		return "", false
	}
	if rest, ok := strings.CutPrefix(value, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		value = filepath.Join(home, rest)
	} else if strings.HasPrefix(value, "~") {
		return "", false
	}
	if !filepath.IsAbs(value) {
		if !relative {
			return "", false
		}
		value = filepath.Join(filepath.Dir(config), value)
	}
	return value, true
}

func storePrintEnv(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	if !strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "GIT_TRACE") || strings.HasPrefix(name, "GIT_AUTHOR_") || strings.HasPrefix(name, "GIT_COMMITTER_") {
		return false
	}
	return !slices.Contains([]string{"GIT_TERMINAL_PROMPT", "GIT_OPTIONAL_LOCKS", "GIT_PAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_ASKPASS", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_MERGE_AUTOEDIT"}, name)
}

func printEntry(w io.Writer, name, path string, follow bool, start time.Time) bool {
	stat := os.Lstat
	if follow {
		stat = os.Stat
	}
	info, err := stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(w, "%q absent\n", name)
		return true
	}
	if err != nil {
		return false
	}
	return printInfo(w, name, path, info, start)
}

func printInfo(w io.Writer, name, path string, info fs.FileInfo, start time.Time) bool {
	st, ok := statPrint(info)
	if !ok {
		return false
	}
	if info.IsDir() {
		fmt.Fprintf(w, "%q dir %d\n", name, uint32(info.Mode()))
		return true
	}
	race := printRace
	if st.ctimeNsec == 0 && info.ModTime().Nanosecond() == 0 {
		race = 2 * time.Second
	}
	if !time.Unix(st.ctimeSec, st.ctimeNsec).Before(start.Add(-race)) {
		return false
	}
	link := ""
	if info.Mode()&fs.ModeSymlink != 0 {
		var err error
		if link, err = os.Readlink(path); err != nil {
			return false
		}
	}
	fmt.Fprintf(w, "%q %d %d %d %d.%09d %d %d %q\n", name, info.Size(), uint32(info.Mode()), info.ModTime().UnixNano(), st.ctimeSec, st.ctimeNsec, st.ino, st.dev, link)
	return true
}

func userGitInputs() (configs, inputs []string) {
	home, _ := os.UserHomeDir()
	if global := os.Getenv("GIT_CONFIG_GLOBAL"); global != "" {
		configs = append(configs, global)
	} else if home != "" {
		configs = append(configs, filepath.Join(home, ".gitconfig"))
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" && home != "" {
		xdg = filepath.Join(home, ".config")
	}
	if xdg != "" {
		configs = append(configs, filepath.Join(xdg, "git", "config"))
		inputs = append(inputs, filepath.Join(xdg, "git", "ignore"), filepath.Join(xdg, "git", "attributes"))
	}
	return configs, inputs
}

type statKey struct {
	ctimeSec, ctimeNsec int64
	ino, dev            uint64
}
