package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

func personalMemoryPath(home string) string {
	return filepath.Join(home, ".gap", "policy-sources.json")
}

type personalMemory struct {
	Personal string `json:"personal"`
}

func rememberedPersonal(home string) (string, error) {
	b, err := os.ReadFile(personalMemoryPath(home))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var m personalMemory
	if err := json.Unmarshal(b, &m); err != nil {
		return "", fmt.Errorf("%s: %w", personalMemoryPath(home), err)
	}
	return m.Personal, nil
}

// rememberPersonal records the personal folder a publish used, so a later run refuses when it is gone.
func rememberPersonal(home, dir string) error {
	if err := os.MkdirAll(filepath.Dir(personalMemoryPath(home)), 0o755); err != nil {
		return err
	}
	return writeAtomic(personalMemoryPath(home), personalMemoryText(dir))
}

func personalMemoryText(dir string) string {
	b, _ := json.MarshalIndent(personalMemory{Personal: dir}, "", "  ")
	return string(b) + "\n"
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

func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func isolatePersonal(dir, repoRoot string) error {
	canon, err := canonicalPath(dir)
	if err != nil {
		return err
	}
	if root, err := canonicalPath(repoRoot); err == nil && within(canon, root) {
		return fmt.Errorf("personal policy %s is inside the GAP checkout %s; copy the starter with gap policy init instead", dir, repoRoot)
	}
	if slices.Contains(strings.Split(filepath.ToSlash(canon), "/"), "templates") {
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
	if root, err := canonicalPath(repoRoot); err == nil && within(canon, root) {
		return nil, fmt.Errorf("personal file %s resolves inside the GAP checkout %s; personal files must be your own copies", path, repoRoot)
	}
	return readRegular(path)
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
