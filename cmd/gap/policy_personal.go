package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const personalLabel = "Personal policy for this machine. The project's AGENTS.md still wins."

const (
	personalOn        = "on"
	personalOff       = "off"
	personalStoredOff = "stored-off"
)

// personalPolicy is the personal layer one run publishes: the policy folder and its entry file, or nothing.
type personalPolicy struct {
	home, dir string
	entry     []byte
	stored    bool
}

func (p personalPolicy) enabled() bool { return p.entry != nil }

func (p personalPolicy) entryPath() string { return filepath.Join(p.dir, "AGENTS.md") }

func (p personalPolicy) state() string {
	switch {
	case p.enabled():
		return personalOn
	case p.stored:
		return personalStoredOff
	}
	return personalOff
}

func defaultPersonalDir(home string) string { return filepath.Join(userConfigDir(home), "policy") }

// Keys in published.json beside the destination paths: the personal folder this machine published from, and
// each personal-only command copy with the digest GAP wrote there.
const (
	ledgerPersonalSource  = "personal:source"
	ledgerPersonalCommand = "personal:command:"
)

func publishedPath(home string) string { return filepath.Join(home, ".gap", "published.json") }

// rememberedPersonal is the personal folder published.json records, or "" when none was published.
func rememberedPersonal(home string) (string, error) {
	path := publishedPath(home)
	b, err := readRegularBounded(context.Background(), path, personalReadLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	ledger := map[string]string{}
	if err := json.Unmarshal(b, &ledger); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return ledger[ledgerPersonalSource], nil
}

// personalReadLimit is the largest personal file or ledger GAP reads, the same limit MCP apply uses.
const personalReadLimit = 2 << 20

// recordPersonalSource notes the personal folder in published.json before any destination takes its
// fragment, so a later run refuses when the folder is gone even if this run stops part way.
func recordPersonalSource(ledger map[string]string, path string, p personalPolicy) error {
	if ledger[ledgerPersonalSource] == p.dir {
		return nil
	}
	ledger[ledgerPersonalSource] = p.dir
	return writeLedger(path, ledger)
}

// retirePersonalCommands handles the personal-only command copies published.json records that this run does
// not publish, as after an opt-out. It never removes or moves a file, and it names no file: a recorded path
// cannot prove the file there is GAP's old copy rather than the user's own command, moved or linked into
// place. GAP stops tracking each copy and says how many personal commands it stopped publishing, counted by
// exact name from the dropped keys whatever is on disk, and which harness command folders still hold a file at
// a retired path. A copy that is the same file as one this run publishes, as after a case-only rename, is
// dropped from the record without counting.
func retirePersonalCommands(ledger map[string]string, path string, keep map[string]bool) error {
	var published []os.FileInfo
	for dest := range keep {
		if info, err := os.Lstat(dest); err == nil {
			published = append(published, info)
		}
	}
	retired, folders := map[string]bool{}, map[string]bool{}
	changed := false
	for _, key := range slices.Sorted(maps.Keys(ledger)) {
		dest, ok := strings.CutPrefix(key, ledgerPersonalCommand)
		if !ok || keep[dest] {
			continue
		}
		name := filepath.Base(dest)
		info, err := os.Lstat(dest)
		switch {
		case err == nil && slices.ContainsFunc(published, func(o os.FileInfo) bool { return os.SameFile(info, o) }):
		case err == nil:
			retired[name] = true
			folders[filepath.Dir(dest)] = true
		default:
			retired[name] = true
		}
		delete(ledger, key)
		delete(ledger, dest)
		changed = true
	}
	if !changed {
		return nil
	}
	if len(retired) > 0 {
		noun := "commands"
		if len(retired) == 1 {
			noun = "command"
		}
		fmt.Printf("GAP no longer publishes %d personal %s. It removed nothing and no longer manages them.\n", len(retired), noun)
		if len(folders) > 0 {
			fmt.Println("Any copies may still be in these command folders, so check them yourself:")
			for _, dir := range slices.Sorted(maps.Keys(folders)) {
				fmt.Println("  " + dir)
			}
		}
	}
	return writeLedger(path, ledger)
}

// policyOverlay reads [policy] overlay from ~/.config/gap/gap.toml: a folder path, false, or unset.
func policyOverlay(home string) (dir string, off, set bool, err error) {
	path := userConfigFile(home)
	b, err := readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	doc, err := parseTOML(string(b))
	if err != nil {
		return "", false, false, fmt.Errorf("%s: %w", path, err)
	}
	raw, ok := doc["policy"]
	if !ok {
		return "", false, false, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return "", false, false, fmt.Errorf("%s: policy must be a table", path)
	}
	for key := range table {
		if key != "overlay" && !strings.HasPrefix(key, "\x00") {
			return "", false, false, fmt.Errorf("%s: policy: unknown key %q", path, key)
		}
	}
	switch v := table["overlay"].(type) {
	case nil:
		return "", false, false, nil
	case bool:
		if v {
			return "", false, false, fmt.Errorf("%s: policy.overlay is a folder path or false", path)
		}
		return "", true, true, nil
	case string:
		if rest, ok := strings.CutPrefix(v, "~/"); ok {
			v = filepath.Join(home, rest)
		}
		if !filepath.IsAbs(v) {
			return "", false, false, fmt.Errorf("%s: policy.overlay must be an absolute path or start with ~/: %s", path, v)
		}
		return filepath.Clean(v), false, true, nil
	}
	return "", false, false, fmt.Errorf("%s: policy.overlay is a folder path or false", path)
}

// resolvePersonal finds the personal layer for this run. It writes nothing and refuses before any publish
// when a configured or remembered source is missing, or when the source resolves into the GAP checkout or a templates folder.
func resolvePersonal(home, repoRoot string, noOverlay bool) (personalPolicy, error) {
	overlay, off, explicit, err := policyOverlay(home)
	if err != nil {
		return personalPolicy{}, err
	}
	dir := defaultPersonalDir(home)
	if explicit && !off {
		dir = overlay
	}
	stored := fileExists(filepath.Join(dir, "AGENTS.md"))
	if off || noOverlay {
		return personalPolicy{home: home, dir: dir, stored: stored}, nil
	}
	if explicit && !stored {
		return personalPolicy{}, fmt.Errorf("[policy] overlay %s has no AGENTS.md; fix the path, or set overlay = false", dir)
	}
	if !explicit {
		remembered, err := rememberedPersonal(home)
		if err != nil {
			return personalPolicy{}, err
		}
		if remembered != "" && !fileExists(filepath.Join(remembered, "AGENTS.md")) {
			return personalPolicy{}, fmt.Errorf("personal policy %s no longer exists; restore it, name the folder to use with [policy] overlay in %s, set overlay = false, or pass --no-overlay", filepath.Join(remembered, "AGENTS.md"), userConfigFile(home))
		}
	}
	if !stored {
		return personalPolicy{home: home, dir: dir}, nil
	}
	if err := isolatePersonal(dir, repoRoot); err != nil {
		return personalPolicy{}, err
	}
	entry, err := readPersonalFile(filepath.Join(dir, "AGENTS.md"), repoRoot)
	if err != nil {
		return personalPolicy{}, err
	}
	if strings.Contains(string(entry), "<!-- gap:") {
		return personalPolicy{}, fmt.Errorf("%s contains a gap: marker; remove it, GAP writes its own markers", filepath.Join(dir, "AGENTS.md"))
	}
	return personalPolicy{home: home, dir: dir, entry: entry, stored: true}, nil
}

func canonicalPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

// sameDirOrBelow reports whether path, or any folder above it, is the same directory as root. It compares
// file identity, not spelling, so a case-insensitive volume cannot hide the checkout under another case.
func sameDirOrBelow(path, root string) bool {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return false
	}
	for p := path; ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(info, rootInfo) {
			return true
		}
		if filepath.Dir(p) == p {
			return false
		}
	}
}

// inTemplates reports whether any folder in path is named templates, in any case.
func inTemplates(path string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(path), "/"), func(s string) bool { return strings.EqualFold(s, "templates") })
}

func isolatePersonal(dir, repoRoot string) error {
	canon, err := canonicalPath(dir)
	if err != nil {
		return err
	}
	if sameDirOrBelow(canon, repoRoot) {
		return fmt.Errorf("personal policy %s is inside the GAP checkout %s; copy the starter with gap policy init instead", dir, repoRoot)
	}
	if inTemplates(canon) {
		return fmt.Errorf("personal policy %s is inside a templates folder; copy the starter with gap policy init instead", dir)
	}
	if _, err := os.Lstat(filepath.Join(dir, "MANIFEST.tsv")); err == nil {
		return fmt.Errorf("personal policy %s holds a template MANIFEST.tsv; copy the starter with gap policy init instead", dir)
	}
	return nil
}

// readPersonalFile reads one personal file, refusing a link that resolves into the GAP checkout.
func readPersonalFile(path, repoRoot string) ([]byte, error) {
	canon, err := canonicalPath(path)
	if err != nil {
		return nil, err
	}
	if sameDirOrBelow(canon, repoRoot) || inTemplates(canon) {
		return nil, fmt.Errorf("personal file %s resolves inside the GAP checkout or a templates folder %s; personal files must be your own copies", path, repoRoot)
	}
	b, err := readRegularBounded(context.Background(), path, personalReadLimit)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("personal file %s: %w (the limit is 2 MiB)", path, err)
	}
	if err == nil && b == nil {
		b = []byte{}
	}
	return b, err
}

func homeLabel(home, path string) string {
	if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}

func personalFragment(p personalPolicy) string {
	text := strings.ReplaceAll(string(p.entry), "](docs/", "]("+filepath.Join(p.dir, "docs")+"/")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return "<!-- gap:personal:begin source=" + homeLabel(p.home, p.entryPath()) + " sha256=" + digest(string(p.entry)) + " -->\n" +
		personalLabel + "\n" + text + "<!-- gap:personal:end -->\n"
}

type policyCommand struct {
	name, owner string
	body        []byte
}

// policyCommands is the command set the policy group publishes: global/commands plus personal commands.
// The same name with the same bytes is one command owned by personal; different bytes refuse.
func policyCommands(repoRoot string, p personalPolicy) ([]policyCommand, error) {
	names, err := globalCommandNames(repoRoot)
	if err != nil {
		return nil, err
	}
	var out []policyCommand
	index := map[string]int{}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(repoRoot, "global", "commands", name))
		if err != nil {
			return nil, err
		}
		index[name] = len(out)
		out = append(out, policyCommand{name: name, owner: "global/commands", body: b})
	}
	if !p.enabled() {
		return out, nil
	}
	dir := filepath.Join(p.dir, "commands")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		b, err := readPersonalFile(filepath.Join(dir, name), repoRoot)
		if err != nil {
			return nil, err
		}
		if i, ok := index[name]; ok {
			if string(out[i].body) != string(b) {
				return nil, fmt.Errorf("command %s differs between global/commands and %s; keep one copy", name, dir)
			}
			out[i].owner = "personal"
			continue
		}
		index[name] = len(out)
		out = append(out, policyCommand{name: name, owner: "personal", body: b})
	}
	return out, nil
}
