package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type distro struct {
	Schema     string
	Name       string
	Profile    string
	Components map[string]component
}

type component struct {
	ID          string
	Repo        string
	Ref         string
	Skills      []string
	SkillSet    map[string]skillSpec
	Doctor      string
	Install     string
	Disabled    bool
	Pin         bool
	RefOverride bool
	RefFrom     string
	RefLayers   []refLayer
	Named       bool
	User        bool
	ProjectOnly bool
	InProject   bool
	Manifest    bool
	Update      string
	Commands    []string
	MCP         []mcpServer
	Store       string
	SkillPath   string
	SkillFrom   map[string]string
	NameFrom    map[string]string
	AliasFrom   map[string]string
	Color       string
	Agents      []string
	Copy        bool
	Subagents   []string
	Config      string
	Overrides   []string
}

// skillSpec is one skill's load level. WhenFiles names the repo files that make a
// project skill install. Empty Load means listed, which is what M1 installed.
type skillSpec struct {
	Load      string
	WhenFiles []string
	From      string
}

type lockFile struct {
	Components map[string]lockEntryM1
}

type lockEntryM1 struct {
	Ref, Commit, Tree string
}

func readDistro(repoRoot string) (distro, error) {
	path := filepath.Join(repoRoot, "gap.toml")
	b, err := readRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return distro{Components: map[string]component{}}, nil
	}
	if err != nil {
		return distro{}, err
	}
	return distroAt(path, b)
}

func distroAt(path string, b []byte) (distro, error) {
	d, err := declaredIn(parseDistroBytes(b))(path)
	var bad *skillSettingError
	var parsed *axiError
	if errors.As(err, &bad) || errors.As(err, &parsed) && strings.HasPrefix(parsed.Message, "gap.toml:") {
		return d, &axiError{Code: codeValidation, Message: path + strings.TrimPrefix(err.Error(), "gap.toml")}
	}
	return d, err
}

func declaredIn(d distro, err error) func(string) (distro, error) {
	return func(path string) (distro, error) {
		for id, c := range d.Components {
			c.Config = path
			d.Components[id] = c
		}
		return d, err
	}
}

func parseDistroBytes(b []byte) (distro, error) {
	doc, err := parseTOML(string(b))
	if err != nil {
		return distro{}, configParseError("gap.toml", err)
	}
	d := distro{Components: map[string]component{}}
	d.Schema, _ = doc["schema"].(string)
	if d.Schema != "2" {
		return distro{}, fmt.Errorf("gap.toml: schema must be \"2\"")
	}
	if raw, exists := doc["name"]; exists {
		var ok bool
		d.Name, ok = raw.(string)
		if !ok {
			return distro{}, fmt.Errorf("gap.toml: name must be a string")
		}
	}
	tables, ok := doc["components"].(map[string]any)
	if _, exists := doc["components"]; exists && !ok {
		return distro{}, fmt.Errorf("gap.toml: components must be a table")
	}
	for id, raw := range tables {
		if strings.HasPrefix(id, "\x00") {
			continue
		}
		table, ok := raw.(map[string]any)
		if !ok {
			return distro{}, fmt.Errorf("gap.toml: [components.%s] must be a table", id)
		}
		c, err := parseComponent(id, table)
		if err != nil {
			return distro{}, fmt.Errorf("gap.toml: %w", err)
		}
		d.Components[id] = c
	}
	return d, nil
}

func parseComponent(id string, table map[string]any) (component, error) {
	if !validID(id) {
		return component{}, fmt.Errorf("invalid package id %q; policy and manifest are reserved sync groups", id)
	}
	c := component{ID: id}
	c.Repo, _ = table["repo"].(string)
	c.Ref, _ = table["ref"].(string)
	c.Doctor, _ = table["doctor"].(string)
	c.Install, _ = table["install"].(string)
	if c.Repo == "" || c.Ref == "" {
		return component{}, fmt.Errorf("package %s needs nonempty string repo and ref", id)
	}
	var err error
	c.Skills, c.SkillSet, err = componentSkills(table)
	if err != nil {
		return component{}, fmt.Errorf("package %s: %w", id, err)
	}
	_, c.Named = table["names"]
	if err := applyTargets(&c, table); err != nil {
		return component{}, fmt.Errorf("package %s: %w", id, err)
	}
	if raw, set := table["pin"]; set {
		pin, ok := raw.(bool)
		if !ok {
			return component{}, fmt.Errorf("package %s: pin must be true or false", id)
		}
		c.Pin = pin
	}
	if raw, set := table["path"]; set {
		path, ok := raw.(string)
		if !ok || path == "" || !filepath.IsLocal(path) {
			return component{}, fmt.Errorf("package %s: path must be a nonempty relative folder inside the repo", id)
		}
		c.SkillPath = filepath.ToSlash(filepath.Clean(path))
	}
	if c.Color, err = componentColor(id, table); err != nil {
		return component{}, err
	}
	sort.Strings(c.Skills)
	return c, nil
}

func componentColor(id string, table map[string]any) (string, error) {
	raw, set := table["color"]
	if !set {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok || !validColor(s) {
		return "", fmt.Errorf("package %s: color must be a hex string like \"#B392D7\"", id)
	}
	return strings.ToUpper(s), nil
}

func applyTargets(c *component, table map[string]any) error {
	if raw, set := table["agents"]; set {
		list, ok := raw.([]string)
		if !ok {
			return fmt.Errorf("agents must be a string array")
		}
		for _, id := range list {
			if _, known := agentByID(id); !known {
				return fmt.Errorf("unknown agent %s", id)
			}
		}
		c.Agents = list
	}
	if raw, set := table["copy"]; set {
		value, ok := raw.(bool)
		if !ok {
			return fmt.Errorf("copy must be true or false")
		}
		c.Copy = value
	}
	if raw, set := table["subagents"]; set {
		list, ok := raw.([]string)
		if !ok {
			return fmt.Errorf("subagents must be a string array")
		}
		c.Subagents = list
	}
	return nil
}

type manifestError struct {
	id, file string
	err      error
}

func (e *manifestError) Error() string { return "package " + e.id + ": " + e.err.Error() }

func (e *manifestError) Unwrap() error { return e.err }

// applyManifest fills a component's skills, commands, and hooks from gap-utility.toml in its pinned store.
// names in the spec narrows the manifest's skills.
func applyManifest(c component, store string) (component, error) {
	if err := validateUtilityLoads(c); err != nil {
		return component{}, err
	}
	if c.Manifest {
		return c, nil
	}
	manifest := hasUtilityManifest(store)
	if (manifest || c.User) && (c.Install != "" || c.Doctor != "") {
		return component{}, fmt.Errorf("package %s: install and doctor belong in the repo's %s, not in its spec", c.ID, utilityManifestName)
	}
	if !manifest {
		if !c.Named && (!c.User || !c.ProjectOnly) {
			return component{}, fmt.Errorf("package %s: no names in its spec and no %s in its repo", c.ID, utilityManifestName)
		}
		return c, nil
	}
	m, err := readUtilityManifest(store)
	if err != nil {
		return component{}, &manifestError{id: c.ID, file: filepath.Join(store, utilityManifestName), err: err}
	}
	if c.Named {
		for _, name := range c.Skills {
			if from := c.SkillSet[name].From; from != "" && !slices.Contains(m.Skills, from) {
				return component{}, fmt.Errorf("package %s: skill %s comes from %s, which its %s does not declare (%s)", c.ID, name, from, utilityManifestName, cmp.Or(c.AliasFrom[name], c.Config, c.Store))
			} else if from == "" && !slices.Contains(m.Skills, name) {
				return component{}, fmt.Errorf("package %s: names lists %s, which its %s does not declare (%s)", c.ID, name, utilityManifestName, cmp.Or(c.NameFrom[name], c.Config, c.Store))
			}
		}
	} else {
		c.Skills = m.Skills
	}
	for name, s := range c.SkillSet {
		if !slices.Contains(c.Skills, name) {
			return component{}, fmt.Errorf("package %s: skill %s is not one of its skills (%s)", c.ID, name, cmp.Or(c.SkillFrom[name], c.Config, c.Store))
		}
		if s.From != "" && !slices.Contains(m.Skills, s.From) {
			return component{}, fmt.Errorf("package %s: skill %s comes from %s, which its %s does not declare (%s)", c.ID, name, s.From, utilityManifestName, cmp.Or(c.AliasFrom[name], c.Config, c.Store))
		}
	}
	c.Manifest = true
	c.Commands = m.Commands
	c.MCP = m.MCP
	c.Install, c.Update, c.Doctor = m.Hooks.Install, m.Hooks.Update, m.Hooks.Doctor
	return c, nil
}

// componentSkills reads an optional names list plus an optional [components.<id>.skills] table.
// names narrows the manifest's skills. The skills table only sets a load level for one of them.
func componentSkills(table map[string]any) ([]string, map[string]skillSpec, error) {
	names, err := componentNames(table)
	if err != nil {
		return nil, nil, err
	}
	set, err := skillSettings(table)
	if err != nil {
		return nil, nil, err
	}
	if names != nil {
		for name := range set {
			if !slices.Contains(names, name) {
				return nil, nil, fmt.Errorf("skill %s is not in names", name)
			}
		}
	}
	return names, set, nil
}

func componentNames(table map[string]any) ([]string, error) {
	raw, named := table["names"]
	names, ok := raw.([]string)
	if named && !ok {
		return nil, errors.New("names must be a string array")
	}
	seen := map[string]bool{}
	for _, name := range names {
		if name == "" || seen[name] {
			return nil, errors.New("names has an empty or repeated entry")
		}
		seen[name] = true
	}
	return slices.Clone(names), nil
}

func skillSettings(table map[string]any) (map[string]skillSpec, error) {
	set := map[string]skillSpec{}
	raw, exists := table["skills"]
	if !exists {
		return set, nil
	}
	skills, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("skills must be a table")
	}
	for name, value := range skills {
		if strings.HasPrefix(name, "\x00") {
			continue
		}
		spec, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("skill %s must be a table", name)
		}
		s := skillSpec{}
		if raw, present := spec["load"]; present {
			load, _ := raw.(string)
			switch load {
			case "always", "listed", "project", "command", "off":
				s.Load = load
			default:
				return nil, &skillSettingError{fmt.Sprintf("skill %s load must be always, listed, project, command, or off", name)}
			}
		}
		if raw, present := spec["when"]; present {
			when, ok := raw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("skill %s when must be a table", name)
			}
			if files, ok := when["files"].([]string); ok {
				s.WhenFiles = files
			} else if _, present := when["files"]; present {
				return nil, fmt.Errorf("skill %s when.files must be a string array", name)
			}
		}
		if raw, set := spec["from"]; set {
			from, ok := raw.(string)
			if !ok || from == "" {
				return nil, fmt.Errorf("skill %s from must be a nonempty string", name)
			}
			s.From = from
		}
		if s.Load == "" && s.WhenFiles == nil && s.From == "" {
			continue
		}
		set[name] = s
	}
	return set, nil
}

func readLock(repoRoot string) (lockFile, error) {
	path := filepath.Join(repoRoot, "gap.lock")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return lockFile{Components: map[string]lockEntryM1{}}, nil
	}
	if err != nil {
		return lockFile{}, err
	}
	return parseLockBytes(b)
}

func parseLockBytes(b []byte) (lockFile, error) {
	doc, err := parseTOML(string(b))
	if err != nil {
		return lockFile{}, fmt.Errorf("gap.lock: %w", err)
	}
	lk := lockFile{Components: map[string]lockEntryM1{}}
	if doc["schema"] != "2" {
		return lockFile{}, fmt.Errorf("gap.lock: schema must be \"2\"")
	}
	tables, ok := doc["components"].(map[string]any)
	if _, exists := doc["components"]; exists && !ok {
		return lockFile{}, fmt.Errorf("gap.lock: components must be a table")
	}
	for id, raw := range tables {
		if strings.HasPrefix(id, "\x00") {
			continue
		}
		table, ok := raw.(map[string]any)
		if !ok {
			return lockFile{}, fmt.Errorf("gap.lock: [components.%s] must be a table", id)
		}
		e := lockEntryM1{}
		e.Ref, _ = table["ref"].(string)
		if e.Ref == "" {
			return lockFile{}, fmt.Errorf("gap.lock: %s ref must be a nonempty string", id)
		}
		e.Commit, _ = table["commit"].(string)
		e.Tree, _ = table["tree"].(string)
		if !isHexLen(e.Commit, 40) {
			return lockFile{}, fmt.Errorf("gap.lock: %s commit must be 40 hex digits", id)
		}
		if !isHexLen(e.Tree, 40) {
			return lockFile{}, fmt.Errorf("gap.lock: %s tree must be 40 hex digits", id)
		}
		lk.Components[id] = e
	}
	return lk, nil
}

func writeLock(repoRoot string, lk lockFile) error {
	if lk.Components == nil {
		lk.Components = map[string]lockEntryM1{}
	}
	return writeAtomic(filepath.Join(repoRoot, "gap.lock"), writeLockTOML(lk.Components))
}

func lockRepair(id string, c component) string {
	if c.User {
		return "gap update " + cliArg(id)
	}
	arg := id + "@" + c.Ref
	word := arg
	if strings.IndexFunc(arg, shellSpecial) >= 0 {
		word = quoteRepairWord(arg)
	}
	if strings.HasPrefix(arg, "-") {
		word = "-- " + word
	}
	return "gap pin " + word
}

type lockRepairError struct {
	reason string
	from   string
	id     string
	c      component
	dir    string
	top    string
}

var repairWordEscapes = strings.NewReplacer("'", `'\''`, `\`, `'\\'`)

func quoteRepairWord(s string) string {
	return "'" + repairWordEscapes.Replace(s) + "'"
}

func (e *lockRepairError) command() string {
	if e.top != "" {
		return ""
	}
	fix := lockRepair(e.id, e.c)
	if e.dir != "" {
		fix = "cd " + quoteRepairWord(e.dir) + " && " + fix
	}
	return fix
}

func (e *lockRepairError) Error() string {
	reason := e.reason
	if e.from != "" {
		reason += " (" + e.from + ")"
	}
	if e.top != "" {
		return fmt.Sprintf("%s; this folder is inside the Git repo %s, and gap uses that root's settings, so check the ref with gap status there", reason, e.top)
	}
	return fmt.Sprintf("%s; run `%s`", reason, e.command())
}

func shellSpecial(r rune) bool {
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("@%+=:,./_-", r))
}

func cliArg(arg string) string {
	if strings.HasPrefix(arg, "-") {
		return "-- " + arg
	}
	return arg
}

// lockFor reports the pin for every distro component. A missing pin names `gap pin`.
func lockFor(d distro, lk lockFile) (map[string]lockEntryM1, error) {
	out := map[string]lockEntryM1{}
	for id := range d.Components {
		e, ok := lk.Components[id]
		if !ok {
			return nil, fmt.Errorf("package %s has no locked version; run `%s`", id, lockRepair(id, d.Components[id]))
		}
		out[id] = e
	}
	return out, nil
}

// cloneURL turns a component repo into something git can fetch.
// github.com/owner/repo becomes https://github.com/owner/repo.git.
// A git URL, a file:// URL, and an absolute path are kept as written.
func cloneURL(repo string) (string, error) {
	for _, prefix := range []string{"file://", "https://", "http://", "ssh://"} {
		if strings.HasPrefix(repo, prefix) {
			return repo, nil
		}
	}
	if filepath.IsAbs(repo) || scpRemotePattern.MatchString(repo) {
		return repo, nil
	}
	owner, _, ok := githubIdentity(repo)
	if !ok || !strings.HasPrefix(repo, "github.com/") {
		return "", fmt.Errorf("package repo must be github.com/owner/repo, a git URL, a file:// URL, or an absolute path: %s", repo)
	}
	return "https://github.com/" + owner + ".git", nil
}

func userConfigDir(home string) string {
	return filepath.Join(home, ".config", "gap")
}

func storePath(home, id, commit string) string {
	return filepath.Join(home, ".gap", "store", id, commit)
}

// componentSource supplies a label for migration reports; skill lookup uses the pinned store.
func componentSource(repo string) string {
	owner, _, ok := githubIdentity(repo)
	if ok && strings.HasPrefix(repo, "github.com/") {
		return owner
	}
	return "."
}

// ensureStore returns a verified checkout of l.Commit. A dir whose tree matches is reused with no fetch.
func ensureStore(home string, c component, l lockEntryM1) (string, error) {
	if !isHexLen(l.Commit, 40) || !isHexLen(l.Tree, 40) {
		return "", fmt.Errorf("package %s: commit and tree must be 40 hex digits", c.ID)
	}
	dest := storePath(home, c.ID, l.Commit)
	if checkedStore(dest, l.Tree) && (!c.User || !eckoRepo(c.Repo) || eckoSourceMatches(dest, c.Repo)) {
		return dest, nil
	}
	tmp, err := fetchCommit(home, c, l)
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(tmp)
		}
	}()
	tree, err := git(tmp, "rev-parse", "HEAD^{tree}")
	if err != nil || tree != l.Tree {
		return "", fmt.Errorf("package %s: tree %s does not match lock %s", c.ID, tree, l.Tree)
	}
	if err := placeStore(tmp, dest); err != nil {
		return "", err
	}
	keep = true
	got, err := git(dest, "rev-parse", "HEAD^{tree}")
	if err != nil || got != l.Tree {
		return "", fmt.Errorf("package %s: store tree does not match lock", c.ID)
	}
	return dest, nil
}

var storeRename = os.Rename

// placeStore moves a verified fetch into dest. A previous dest is set aside first and put back if the move fails.
func placeStore(tmp, dest string) error {
	aside := ""
	if _, err := os.Lstat(dest); err == nil {
		aside = fmt.Sprintf("%s.old-%d", dest, time.Now().UnixNano())
		if err := os.Rename(dest, aside); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := storeRename(tmp, dest); err != nil {
		if aside != "" {
			if rerr := os.Rename(aside, dest); rerr != nil {
				return fmt.Errorf("%w; restore %s: %v", err, aside, rerr)
			}
		}
		return err
	}
	if aside != "" {
		os.RemoveAll(aside)
	}
	return nil
}

// worktreeID hashes tracked files and non-ignored additions, not just HEAD.
var errStoreSubmoduleDrift = errors.New("store submodules differ from the pinned checkout")

func worktreeID(dir string) (string, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err == nil {
		status, err := git(dir, "submodule", "status", "--recursive")
		if err != nil {
			return "", fmt.Errorf("checking store submodules: %w", err)
		}
		for _, line := range strings.Split(status, "\n") {
			if strings.HasPrefix(line, "-") || strings.HasPrefix(line, "+") || strings.HasPrefix(line, "U") {
				return "", fmt.Errorf("%w: %s", errStoreSubmoduleDrift, strings.TrimSpace(line))
			}
		}
	}
	tmp, err := os.MkdirTemp("", "gap-store-index-")
	if err != nil {
		return "", fmt.Errorf("creating store index: %w", err)
	}
	defer os.RemoveAll(tmp)
	objectDir := filepath.Join(tmp, "objects")
	if err := os.Mkdir(objectDir, 0o700); err != nil {
		return "", fmt.Errorf("creating store objects: %w", err)
	}
	env := append(gitEnv(), "GIT_INDEX_FILE="+filepath.Join(tmp, "index"))
	var tree string
	for _, args := range [][]string{{"read-tree", "HEAD"}, {"add", "-A", "--", "."}, {"write-tree"}} {
		cmd := exec.Command("git", append([]string{"-c", "core.autocrlf=false", "-c", "core.safecrlf=false", "-c", "core.eol=lf"}, args...)...)
		cmd.Dir, cmd.Env = dir, env
		if args[0] != "read-tree" {
			cmd.Env = append(cmd.Env, "GIT_OBJECT_DIRECTORY="+objectDir)
		}
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("hashing store %s: git %s: %w", dir, args[0], err)
		}
		tree = strings.TrimSpace(string(out))
	}
	return tree, nil
}

const (
	storeOK       = "ok"
	storeMissing  = "missing"
	storeChanged  = "changed"
	storeUnpinned = "unpinned"
)

// storeState names why a pinned checkout does not match its lock. A directory
// that is not there is missing; one whose files differ from the locked tree is
// changed. ok means the checkout matches.
func storeState(dir, tree string) (string, error) {
	if storePrintMatches(dir, tree) {
		return storeOK, nil
	}
	return fullStoreState(dir, tree)
}

func fullStoreState(dir, tree string) (string, error) {
	return verifyTree(dir, tree)
}

func recordStoreState(dir, tree string) (string, error) {
	saved := savedPrint(storePrintPath(dir, tree))
	var before string
	printed := false
	if saved != "" {
		before, printed = storePrint(dir)
		if printed && before == saved {
			return storeOK, nil
		}
	}
	storeCheckSlots <- struct{}{}
	defer func() { <-storeCheckSlots }()
	if saved == "" {
		before, printed = storePrint(dir)
	}
	state, err := verifyTree(dir, tree)
	if err == nil && state == storeOK {
		saveStorePrint(dir, tree, before, printed)
	}
	return state, err
}

func verifyTree(dir, tree string) (string, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return storeMissing, nil
	} else if err != nil {
		return "", err
	}
	got, err := worktreeID(dir)
	if errors.Is(err, errStoreSubmoduleDrift) {
		return storeChanged, nil
	}
	if err != nil {
		return "", fmt.Errorf("reading store %s: %w", dir, err)
	}
	if got != tree {
		return storeChanged, nil
	}
	return storeOK, nil
}

// resolveRef returns the commit a ref names. A 40-hex ref is that commit.
func resolveRef(url, ref string) (string, error) {
	if isHexLen(ref, 40) {
		return ref, nil
	}
	refs := []string{ref}
	if ref != "HEAD" && !strings.HasPrefix(ref, "refs/") {
		refs = []string{"refs/heads/" + ref, "refs/tags/" + ref}
	}
	args := []string{"ls-remote", "--", url}
	for _, name := range refs {
		args = append(args, name, name+"^{}")
	}
	out, err := spin("Resolving "+ref+" on "+url, func() (string, error) { return git(".", args...) })
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", ref, err)
	}
	commits := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || !isHexLen(fields[0], 40) {
			continue
		}
		name := strings.TrimSuffix(fields[1], "^{}")
		if !slices.Contains(refs, name) {
			continue
		}
		if _, found := commits[name]; !found || fields[1] != name {
			commits[name] = fields[0]
		}
	}
	if len(commits) > 1 {
		return "", fmt.Errorf("resolve %s: ambiguous ref; use refs/heads/ or refs/tags/", ref)
	}
	for _, commit := range commits {
		return commit, nil
	}
	return "", fmt.Errorf("resolve %s: no matching ref", ref)
}

func effectivePins(repoRoot, home, projectRoot, profile string) (distro, lockFile, error) {
	return effectivePinsWith(repoRoot, home, projectRoot, profile, nil)
}

func effectivePinsWith(repoRoot, home, projectRoot, profile string, stores *storeCache) (distro, lockFile, error) {
	return resolveEffectivePins(repoRoot, home, projectRoot, profile, stores, nil, nil)
}

func resolveEffectivePins(repoRoot, home, projectRoot, profile string, stores *storeCache, files map[string]string, candidate *addCandidate) (distro, lockFile, error) {
	d, lk, err := readPins(repoRoot)
	if err != nil {
		return distro{}, lockFile{}, err
	}
	d, err = mergeOverrideFile(d, userConfigFile(home), true, files)
	if err != nil {
		return distro{}, lockFile{}, err
	}
	if candidate != nil {
		if c := d.Components[candidate.id]; !c.ProjectOnly && !c.Disabled {
			if _, err := candidate.validate(c, home, ""); err != nil {
				return distro{}, lockFile{}, err
			}
		}
	}
	d, err = mergeProjectOverrides(d, repoRoot, projectRoot, profile, files)
	if err != nil {
		return distro{}, lockFile{}, err
	}
	if candidate != nil {
		id := candidate.id
		c, err := candidate.validate(d.Components[id], home, projectRoot)
		if err != nil {
			return distro{}, lockFile{}, err
		}
		if c.Disabled {
			return distro{}, lockFile{}, disabledPackage(id)
		}
		d.Components[id] = c
	}
	dropDisabled(d)
	userLk, err := readLock(userConfigDir(home))
	if err != nil {
		return distro{}, lockFile{}, fmt.Errorf("%s: %w", filepath.Join(userConfigDir(home), "gap.lock"), err)
	}
	if candidate != nil {
		userLk.Components[candidate.id] = candidate.pin
	}
	for id, c := range d.Components {
		if !c.User {
			continue
		}
		delete(lk.Components, id)
		if pin, ok := userLk.Components[id]; ok {
			if pin.Ref != c.Ref {
				return distro{}, lockFile{}, &lockRepairError{reason: fmt.Sprintf("package %s requests ref %s but the user lock has %s", id, c.Ref, pin.Ref), from: cmp.Or(c.RefFrom, c.Config), id: id, c: c}
			}
			c.RefOverride = false
			d.Components[id] = c
			lk.Components[id] = pin
		}
	}
	for id, c := range d.Components {
		pin, exists := lk.Components[id]
		if exists && c.RefOverride && c.Ref != pin.Ref && !c.User {
			return distro{}, lockFile{}, &lockRepairError{reason: fmt.Sprintf("package %s requests ref %s but gap.lock has %s", id, c.Ref, pin.Ref), from: cmp.Or(c.RefFrom, c.Config), id: id, c: c}
		}
		d.Components[id] = settleRef(c, pin, exists)
	}
	if err := loadLocalManifests(home, d, lk, stores); err != nil {
		return distro{}, lockFile{}, err
	}
	return d, lk, nil
}

type addCandidate struct {
	id     string
	pin    lockEntryM1
	owners skillOwners
}

func (p addCandidate) validate(c component, home, projectRoot string) (component, error) {
	return validateAddSelection(c, storePath(home, p.id, p.pin.Commit), projectRoot, p.owners)
}

func validateAddSelection(c component, store, projectRoot string, owners skillOwners) (component, error) {
	c, err := applyManifest(c, store)
	if err != nil || c.Disabled {
		return c, err
	}
	for _, entry := range selectedEntries(c, store, projectRoot) {
		for _, name := range entry.Skills {
			if err := owners.check(name, &entry); err != nil {
				return component{}, err
			}
			if entrySkillDir(entry, name) == "" {
				return component{}, fmt.Errorf("package %s: no source for selected skill %s under %s", c.ID, name, filepath.Join(store, c.SkillPath))
			}
		}
	}
	return c, nil
}

func loadLocalManifests(home string, d distro, lk lockFile, stores *storeCache) error {
	ids := sortedIDs(d.Components)
	states := make([]string, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		pin, pinned := lk.Components[id]
		if !pinned {
			continue
		}
		wg.Go(func() {
			if state, err := stores.state(storePath(home, id, pin.Commit), pin.Tree); err == nil {
				states[i] = state
			}
		})
	}
	wg.Wait()
	for i, id := range ids {
		if states[i] != storeOK {
			continue
		}
		dir := storePath(home, id, lk.Components[id].Commit)
		resolved, err := applyManifest(d.Components[id], dir)
		if err != nil {
			return err
		}
		resolved.Store = dir
		d.Components[id] = resolved
	}
	return nil
}

func registeredPins(repoRoot, home string) (distro, lockFile, error) {
	d, lk, err := readPins(repoRoot)
	if err != nil {
		return distro{}, lockFile{}, err
	}
	d, err = mergeOverride(d, userConfigFile(home), true)
	if err != nil {
		return distro{}, lockFile{}, err
	}
	userLk, err := readLock(userConfigDir(home))
	if err != nil {
		return distro{}, lockFile{}, err
	}
	for id, c := range d.Components {
		if c.User {
			delete(lk.Components, id)
			if pin, ok := userLk.Components[id]; ok {
				lk.Components[id] = pin
			}
		}
	}
	return d, lk, nil
}

func prepareComponentSources(home string, d distro, pins map[string]lockEntryM1) error {
	return prepareComponentSourcesItems(home, d, pins, false)
}

func prepareComponentSourcesProgress(home string, d distro, pins map[string]lockEntryM1) error {
	return prepareComponentSourcesItems(home, d, pins, true)
}

func prepareComponentSourcesItems(home string, d distro, pins map[string]lockEntryM1, reportItems bool) error {
	ids := sortedIDs(d.Components)
	for i, id := range ids {
		c := d.Components[id]
		if reportItems {
			activeProgress.item(i+1, len(ids), id)
		}
		dir, err := ensureStore(home, c, pins[id])
		if err != nil {
			return err
		}
		c, err = applyManifest(c, dir)
		if err != nil {
			return err
		}
		c.Store = dir
		d.Components[id] = c
	}
	return nil
}

func invokingProjectRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return projectRootFrom(cwd), nil
}

func projectRootFrom(dir string) string {
	if root, err := gitRoot(dir); err == nil {
		return root
	}
	return dir
}

// errCrew ends status for a crew project, which never reads machine-local tools such as Recall.
var errCrew = errors.New("crew profile")

func statusAll() error {
	work := beginWorking("Reading gap.toml and verifying stores")
	defer work.end()
	home, repoRoot, err := gapHomes()
	if err != nil {
		return err
	}
	projectRoot, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	stores := newStoreCache()
	d, lk, err := effectivePinsWith(repoRoot, home, projectRoot, "", stores)
	if err != nil {
		return err
	}
	out := newReport(os.Stdout)
	if d.Profile == "crew" {
		work.end()
		noteStatus("crew", nil)
		out.heading("crew: project files only")
		return errCrew
	}
	checks, err := readChecks(home)
	if err != nil {
		return err
	}
	bad := false
	var missing, changed []string
	behind := false
	var pinSteps []string
	var rows []statusRow
	ids := sortedIDs(d.Components)
	for i, id := range ids {
		c := d.Components[id]
		e, pinned := lk.Components[id]
		work.set(fmt.Sprintf("Checking %s for drift (%d/%d)", id, i+1, len(ids)))
		row, err := componentStatus(home, projectRoot, id, c, e, pinned, checks, stores)
		if err != nil {
			return err
		}
		if !pinned {
			pinSteps = append(pinSteps, lockRepair(id, c)+"    create the missing lock entry")
		}
		bad = bad || row.store != storeOK || row.drifted > 0
		if row.store == storeChanged {
			changed = append(changed, id)
			storeChangedIssue(id)
		}
		if row.store == storeMissing {
			missing = append(missing, id)
		}
		behind = behind || row.pending > 0
		if !out.tty {
			work.end()
			out.statusLine(id, row.ref, row.commit, row.store, row.pending)
			var drifted [][]string
			for _, s := range row.skills {
				if s[1] != "drift=0" {
					drifted = append(drifted, s)
				}
			}
			if len(drifted) > 0 {
				out.driftTable(drifted)
			}
		}
		rows = append(rows, row)
	}
	if out.tty {
		work.set("Reading harness policy files")
		states := harnessReport(home, repoRoot)
		work.end()
		out.statusSummary(rows)
		out.harnessTable(states)
	}
	work.end()
	var steps []string
	steps = append(steps, pinSteps...)
	if behind {
		steps = append(steps, "gap update    move the packages with new commits, as of the last gap check")
	}
	if len(missing) > 0 {
		steps = append(steps, syncStep(missing, "fetch each missing source checkout and install it"))
	}
	if len(changed) > 0 && !agentMode() {
		steps = append(steps, syncStep(changed, "replace changed source checkouts from the lock; inspect local changes first"))
	}
	noteStatus(d.Profile, rows)
	out.next(steps...)
	if bad {
		return errSkipped
	}
	return nil
}

func restoreAll(id string) error {
	work := beginWorking("Reading gap.toml and verifying stores")
	defer work.end()
	home, repoRoot, err := gapHomes()
	if err != nil {
		return err
	}
	projectRoot, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	d, lk, err := effectivePins(repoRoot, home, projectRoot, "")
	if err != nil {
		return err
	}
	out := newReport(os.Stdout)
	if id != "" {
		if _, ok := d.Components[id]; !ok {
			return missingPackage(home, repoRoot, projectRoot, id, "package %s is not in gap.toml")
		}
	}
	if d.Profile == "crew" {
		work.end()
		out.done(true, "Crew profile: no package skills are managed here, so there is nothing to restore.")
		return nil
	}
	ok := true
	restored := 0
	checked := 0
	for _, cid := range sortedIDs(d.Components) {
		if id != "" && cid != id {
			continue
		}
		work.set("Checking " + cid + " skills for drift")
		c := d.Components[cid]
		e, pinned := lk.Components[cid]
		if !pinned {
			return fmt.Errorf("package %s has no locked version; run `%s`", cid, lockRepair(cid, c))
		}
		dir, err := ensureStore(home, c, e)
		if err != nil {
			return err
		}
		if c, err = applyManifest(c, dir); err != nil {
			return err
		}
		for _, entry := range selectedEntries(c, dir, projectRoot) {
			target := entryHome(home, entry)
			for _, name := range entry.Skills {
				checked++
				if checkedDriftCount(entry, target, name) == 0 {
					continue
				}
				work.end()
				if _, err := replaceSkill(target, entry, name); err != nil {
					fmt.Fprintf(os.Stderr, "Restoring %s: %v\n", name, err)
					ok = false
					continue
				}
				restored++
				out.done(true, "restored "+name+" from "+cid+pinLabel(e))
			}
		}
	}
	work.end()
	if !ok {
		return errSkipped
	}
	if restored == 0 {
		scope := ""
		if id != "" {
			scope = " for " + id
		}
		if checked == 0 {
			out.done(true, "Nothing to restore: no package skills selected"+scope+".")
		} else {
			out.done(true, "Nothing to restore: checked "+plural(checked, "selected skill")+scope+"; each matches its locked version.")
		}
		return nil
	}
	out.done(true, "Restored "+plural(restored, "skill")+".")
	return nil
}

func pinComponent(spec string) error {
	id, ref, ok := strings.Cut(spec, "@")
	if !ok || id == "" || ref == "" {
		return fmt.Errorf("usage: gap pin <id>@<ref>")
	}
	home, repoRoot, err := gapHomes()
	if err != nil {
		return err
	}
	d, err := readDistro(repoRoot)
	if err != nil {
		return err
	}
	c, found := d.Components[id]
	if !found {
		return notFoundf("package %s is not in gap.toml; move a package added with gap add using `gap update %s`", id, cliArg(id))
	}
	url, err := cloneURL(c.Repo)
	if err != nil {
		return err
	}
	commit, err := resolveRef(url, ref)
	if err != nil {
		return err
	}
	lk, err := readLock(repoRoot)
	if err != nil {
		return err
	}
	pin, err := pinCommit(home, c, ref, commit, lk.Components[id])
	if err != nil {
		return err
	}
	prev, pinned := lk.Components[id]
	lk.Components[id] = pin
	if err := writeLock(repoRoot, lk); err != nil {
		return err
	}
	setResult(&pinData{ID: id, Ref: pin.Ref, Commit: pin.Commit, Previous: prev.Commit, Changed: !pinned || prev.Commit != pin.Commit || prev.Ref != pin.Ref})
	out := newReport(os.Stdout)
	switch {
	case pinned && prev.Commit == pin.Commit && prev.Ref == pin.Ref:
		out.done(true, id+" is already locked"+pinLabel(pin)+"; gap.lock unchanged")
	case pinned:
		out.done(true, fmt.Sprintf("%s lock moved from %s to %s @ %s in gap.lock; run gap sync to install it", id, prev.Commit[:min(7, len(prev.Commit))], pin.Commit[:7], pin.Ref))
	default:
		out.done(true, id+" locked"+pinLabel(pin)+" in gap.lock; run gap sync to install it")
	}
	if !pinned || prev.Commit != pin.Commit || prev.Ref != pin.Ref {
		noteNext([]string{"commit gap.lock in " + repoRoot + " and merge it    gap sync installs a lock only from origin/HEAD", syncStep([]string{id}, "install "+id+" at the new lock after the merge")})
	}
	return nil
}

func pinCommit(home string, c component, ref, commit string, prev lockEntryM1) (lockEntryM1, error) {
	if prev.Commit == commit && isHexLen(prev.Tree, 40) {
		return lockEntryM1{Ref: ref, Commit: commit, Tree: prev.Tree}, nil
	}
	dest := storePath(home, c.ID, commit)
	if tree, err := git(dest, "rev-parse", "--verify", commit+"^{tree}"); err == nil && isHexLen(tree, 40) {
		if got, err := worktreeID(dest); err == nil && got == tree {
			return lockEntryM1{Ref: ref, Commit: commit, Tree: tree}, nil
		}
	}
	probe := lockEntryM1{Ref: ref, Commit: commit, Tree: strings.Repeat("0", 40)}
	dir, err := fetchCommit(home, c, probe)
	if err != nil {
		return lockEntryM1{}, err
	}
	tree, err := git(dir, "rev-parse", "HEAD^{tree}")
	if err != nil || !isHexLen(tree, 40) {
		os.RemoveAll(dir)
		return lockEntryM1{}, fmt.Errorf("package %s: no tree for %s", c.ID, commit)
	}
	if err := placeStore(dir, dest); err != nil {
		os.RemoveAll(dir)
		return lockEntryM1{}, err
	}
	return lockEntryM1{Ref: ref, Commit: commit, Tree: tree}, nil
}

func gapHomes() (home, repoRoot string, err error) {
	home, err = os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	repoRoot, err = sourceRoot()
	return home, repoRoot, err
}

func readPins(repoRoot string) (distro, lockFile, error) {
	d, err := readDistro(repoRoot)
	if err != nil {
		return distro{}, lockFile{}, err
	}
	lk, err := readLock(repoRoot)
	return d, lk, err
}

func sortedIDs(components map[string]component) []string {
	ids := make([]string, 0, len(components))
	for id := range components {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// fetchCommit checks out commit without knowing its tree. pin uses it, then records the tree.
func fetchCommit(home string, c component, l lockEntryM1) (string, error) {
	url, err := cloneURL(c.Repo)
	if err != nil {
		return "", err
	}
	parent := filepath.Join(home, ".gap", "store", c.ID)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(parent, "fetch-")
	if err != nil {
		return "", err
	}
	if _, err := git(tmp, "init", "-q"); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	if _, err := git(tmp, "remote", "add", "origin", url); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	if _, err := spin("Fetching "+c.ID+" "+l.Commit[:min(7, len(l.Commit))], func() (string, error) {
		if _, err := git(tmp, "fetch", "--depth", "1", url, l.Commit); err != nil {
			if _, err2 := git(tmp, "fetch", url, l.Commit); err2 != nil {
				return "", fmt.Errorf("package %s: fetch %s: %w", c.ID, l.Commit, err2)
			}
		}
		return "", nil
	}); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	if _, err := git(tmp, "checkout", "--detach", "FETCH_HEAD"); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	head, err := git(tmp, "rev-parse", "HEAD")
	if err != nil || head != l.Commit {
		os.RemoveAll(tmp)
		return "", fmt.Errorf("package %s: fetched %s, want %s", c.ID, head, l.Commit)
	}
	if fileExists(filepath.Join(tmp, ".gitmodules")) {
		if _, err := spin("Fetching submodules of "+c.ID, func() (string, error) {
			return git(tmp, "submodule", "update", "--init", "--recursive", "--depth", "1")
		}); err != nil {
			os.RemoveAll(tmp)
			return "", fmt.Errorf("package %s: initialize submodules for %s: %w", c.ID, l.Commit, err)
		}
	}
	return tmp, nil
}

// componentEntries turns pinned components into manifest entries installed from the store.
// It resolves each component's manifest into d, runs an install or update hook once per pin, and reports false when a hook was not approved.
func componentEntries(home, projectRoot string, d distro, pins map[string]lockEntryM1) ([]manifestEntry, bool, error) {
	if err := checkEckoLifecycle(home, d.Components); err != nil {
		return nil, false, err
	}
	gate, err := newHookGate(home)
	if err != nil {
		return nil, false, err
	}
	var entries []manifestEntry
	ok := true
	for _, id := range sortedIDs(d.Components) {
		c := d.Components[id]
		activeProgress.step(id, activeProgress.groupHue(c))
		dir, err := ensureStore(home, c, pins[id])
		if err != nil {
			return nil, false, err
		}
		if c, err = applyManifest(c, dir); err != nil {
			return nil, false, err
		}
		c.Store = dir
		d.Components[id] = c
		state := gate.state.Components[id]
		if state.Installed != "" && state.Service == "" && eckoRepo(c.Repo) {
			if err := gate.recordInstalled(home, c, state.Installed); err != nil {
				return nil, false, err
			}
		}
		hook, command := installHook(c, state)
		if command != "" && state.Installed != pins[id].Commit {
			if !gate.approve(c, hook, command) {
				ok = false
				activeProgress.mark(false)
			} else {
				out := newReport(os.Stdout)
				out.section(id, "run its "+hook+" hook"+pinLabel(pins[id]))
				start := time.Now()
				if err := runComponentCommand(dir, command); err != nil {
					out.result(false, id+" "+hook+" hook failed")
					return nil, false, fmt.Errorf("package %s %s: %w", id, hook, err)
				}
				out.result(true, fmt.Sprintf("%s %s hook finished in %s", id, hook, time.Since(start).Round(100*time.Millisecond)))
				if err := gate.recordInstalled(home, c, pins[id].Commit); err != nil {
					return nil, false, err
				}
			}
		}
		entries = append(entries, selectedEntries(c, dir, projectRoot)...)
	}
	return entries, ok, nil
}

func componentEntry(c component, store string) manifestEntry {
	e := manifestEntry{Source: componentSource(c.Repo), Path: store, SkillPath: c.SkillPath, ID: c.ID, Agents: c.Agents, Copy: c.Copy, Subagents: c.Subagents}
	if c.User && !c.Manifest {
		e.discovery = skillDiscovery{}
	}
	for name, spec := range c.SkillSet {
		if spec.From != "" {
			if e.From == nil {
				e.From = map[string]string{}
			}
			e.From[name] = spec.From
		}
	}
	return e
}

func selectedEntries(c component, store, projectRoot string) []manifestEntry {
	if c.ProjectOnly && (!c.InProject || projectRoot == "") {
		return nil
	}
	global, project := componentEntry(c, store), componentEntry(c, store)
	global.Owner, project.Project = c.ID, projectRoot
	for _, name := range c.Skills {
		if !renderLoad(c, name, projectRoot) || c.SkillSet[name].Load == "off" {
			continue
		}
		if c.ProjectOnly || c.SkillSet[name].Load == "project" {
			project.Skills = append(project.Skills, name)
		} else {
			global.Skills = append(global.Skills, name)
		}
	}
	var entries []manifestEntry
	for _, entry := range []manifestEntry{global, project} {
		if len(entry.Skills) > 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}
