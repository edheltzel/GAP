package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type stateFile struct {
	Components         map[string]stateEntry `json:"components"`
	LastSelectedAgents []string              `json:"lastSelectedAgents,omitempty"`
}

type stateEntry struct {
	Commit        string                         `json:"commit"`
	Adapters      []string                       `json:"adapters"`
	Installed     string                         `json:"installed,omitempty"`
	Service       string                         `json:"service,omitempty"`
	Skills        []string                       `json:"skills,omitempty"`
	Commands      []string                       `json:"commands,omitempty"`
	SkillCopies   map[string]string              `json:"skillCopies,omitempty"`
	ProjectSkills map[string][]string            `json:"projectSkills,omitempty"`
	MCP           map[string]mcpRegistration     `json:"mcp,omitempty"`
	Dests         map[string]map[string][]string `json:"dests,omitempty"`
	DestTrees     map[string]string              `json:"destTrees,omitempty"`
	DestNested    map[string]map[string]string   `json:"destNested,omitempty"`
}

func statePath(home string) string {
	return filepath.Join(home, ".gap", "state.json")
}

func readState(home string) (stateFile, error) {
	path := statePath(home)
	state := stateFile{Components: map[string]stateEntry{}}
	b, err := readRegular(path)
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return stateFile{}, err
	}
	if err := json.Unmarshal(b, &state); err != nil {
		return stateFile{}, fmt.Errorf("%s: %w", path, err)
	}
	if state.Components == nil {
		state.Components = map[string]stateEntry{}
	}
	return state, nil
}

func recordDeclarativeInstalls(home, projectRoot string, d distro, commands map[string][]string, mcpFailures map[string]bool) error {
	if !slices.ContainsFunc(sortedIDs(d.Components), func(id string) bool { return d.Components[id].Store != "" }) {
		return nil
	}
	state, err := readState(home)
	if err != nil {
		return err
	}
	for _, id := range sortedIDs(d.Components) {
		c := d.Components[id]
		if c.Store == "" {
			continue
		}
		entry := state.Components[id]
		complete := !mcpFailures[id]
		for _, selected := range selectedEntries(c, c.Store, projectRoot) {
			for _, name := range selected.Skills {
				target := entryHome(home, selected)
				matches := installed(target, selected, name) && entryDriftCount(selected, target, name) == 0
				complete = matches && complete
				if matches && (len(selected.Agents) > 0 || len(entry.Dests[target][name]) > 0) {
					dirs := destDirs(entryDests(target, selected, name))
					backfillLegacyTrees(&entry, selected, target, name)
					addInstalledDests(&entry, target, name, selected.Project != "", dirs)
					noteTrees(&entry, dirs)
				}
				if matches && selected.Project == "" {
					if entry.SkillCopies == nil {
						entry.SkillCopies = map[string]string{}
					}
					entry.SkillCopies[name] = filepath.Base(c.Store)
				}
				if matches && selected.Project != "" && c.ProjectOnly {
					addProjectSkill(&entry, selected.Project, name)
				}
			}
		}
		_, command := installHook(c, entry)
		if command == "" && len(commands[id]) == len(commandDests(home, ""))*len(c.Commands) && complete {
			entry.Installed = filepath.Base(c.Store)
		}
		state.Components[id] = entry
	}
	return writeState(home, state)
}

func recordOwnership(home, id string, skills, commands []string, store string) error {
	if id == "" {
		return nil
	}
	state, err := readState(home)
	if err != nil {
		return err
	}
	entry := state.Components[id]
	entry.Skills = append(entry.Skills, skills...)
	slices.Sort(entry.Skills)
	entry.Skills = slices.Compact(entry.Skills)
	if store != "" {
		if entry.SkillCopies == nil {
			entry.SkillCopies = map[string]string{}
		}
		for _, name := range skills {
			entry.SkillCopies[name] = filepath.Base(store)
		}
	}
	entry.Commands = append(entry.Commands, commands...)
	slices.Sort(entry.Commands)
	entry.Commands = slices.Compact(entry.Commands)
	state.Components[id] = entry
	return writeState(home, state)
}

func writeState(home string, state stateFile) error {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	text := string(b) + "\n"
	if old, err := os.ReadFile(statePath(home)); err == nil && string(old) == text {
		return nil
	}
	return writeAtomic(statePath(home), text)
}

const (
	eckoInstaller   = "scripts/install.sh"
	eckoReportFlag  = "--list-installed"
	eckoServiceNote = "Echo was renamed to Ecko; both install the same voice service"
)

func eckoRepo(repo string) bool {
	if filepath.IsAbs(repo) {
		origins, err := gitOutput(repo, "config", "--local", "--includes", "--null", "--get-all", "remote.origin.url")
		origin := strings.Split(origins, "\x00")[0]
		if err != nil || origin == "" || filepath.IsAbs(origin) {
			return false
		}
		repo = origin
	}
	identity := eckoSourceIdentity(repo)
	return identity == "edheltzel/ecko" || identity == "edheltzel/echo"
}

func eckoSourceIdentity(repo string) string {
	r := strings.ToLower(strings.TrimRight(repo, "/"))
	if strings.HasPrefix(r, "git@github.com:") {
		r = "ssh://git@github.com/" + strings.TrimPrefix(r, "git@github.com:")
	}
	if strings.HasPrefix(r, "github.com/") {
		r = "https://" + r
	}
	u, ok := webURL(r)
	if !ok || u.Hostname() != "github.com" || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	if u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" {
		return ""
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		defaults := map[string]int{"http": 80, "https": 443, "ssh": 22}
		if err != nil || port != defaults[u.Scheme] {
			return ""
		}
	}
	p := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if strings.Count(p, "/") != 1 {
		return ""
	}
	return p
}

func identifiedEcko(repo string, entry stateEntry) bool {
	return entry.Installed != "" && entry.Service == "ecko" || eckoRepo(repo)
}

func unavailableLegacySource(repo string, entry stateEntry) bool {
	if entry.Installed == "" || entry.Service != "" || !filepath.IsAbs(repo) {
		return false
	}
	info, err := os.Stat(repo)
	if err != nil || !info.IsDir() {
		return true
	}
	root, err := gitRoot(repo)
	if err != nil {
		bare, bareErr := git(repo, "rev-parse", "--is-bare-repository")
		if bareErr != nil || bare != "true" {
			return true
		}
		root, err = gitOutput(repo, "rev-parse", "--absolute-git-dir")
		root = strings.TrimSuffix(root, "\n")
		if err != nil {
			return true
		}
	}
	rootInfo, err := os.Stat(root)
	return err != nil || !os.SameFile(info, rootInfo)
}

func managesEcko(id, repo string, entry stateEntry) bool {
	return identifiedEcko(repo, entry) || (id == "echo" || id == "ecko") && unavailableLegacySource(repo, entry)
}

func checkEckoRecovery(components map[string]component, state stateFile, id, repo string) error {
	unknown := unavailableLegacySource(repo, state.Components[id])
	if !unknown && !managesEcko(id, repo, state.Components[id]) {
		return nil
	}
	for _, oid := range sortedIDs(components) {
		if oid == id || state.Components[oid].Installed == "" {
			continue
		}
		unverified := ""
		if unavailableLegacySource(components[oid].Repo, state.Components[oid]) {
			unverified = oid
		} else if unknown && identifiedEcko(components[oid].Repo, state.Components[oid]) {
			unverified = id
		}
		if unverified != "" {
			source := components[unverified].Repo
			if unverified == id {
				source = repo
			}
			return fmt.Errorf("cannot verify whether %s owns the Ecko service; restore its local source at %q and retry; nothing changed", unverified, source)
		}
	}
	return nil
}

func eckoInstalledOwner(components map[string]component, state stateFile, id, repo string) string {
	if !identifiedEcko(repo, state.Components[id]) {
		return ""
	}
	for _, oid := range sortedIDs(components) {
		if oid != id && state.Components[oid].Installed != "" && identifiedEcko(components[oid].Repo, state.Components[oid]) {
			return oid
		}
	}
	return ""
}

func checkEckoLifecycle(home string, components map[string]component, ids ...string) error {
	state, err := readState(home)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		ids = sortedIDs(components)
	}
	for _, id := range ids {
		if err := checkEckoRecovery(components, state, id, components[id].Repo); err != nil {
			return err
		}
		if owner := eckoOwner(components, state, id, components[id].Repo); owner != "" {
			return fmt.Errorf("%s and %s both manage the Ecko service; retire the redundant user package with gap remove before installing or updating", id, owner)
		}
	}
	return nil
}

func eckoOrigin(dir string) (string, bool) {
	out, err := gitOutput(dir, "config", "--local", "--null", "--get-all", "remote.origin.url")
	origins := strings.Split(out, "\x00")
	if err != nil || len(origins) != 2 || origins[0] == "" || origins[1] != "" {
		return "", false
	}
	return origins[0], true
}

func eckoSourceMatches(dir, repo string) bool {
	origin, ok := eckoOrigin(dir)
	if !ok {
		return false
	}
	want, err := cloneURL(repo)
	if err != nil {
		return false
	}
	if origin == want {
		return true
	}
	identity := eckoSourceIdentity(want)
	return identity != "" && identity == eckoSourceIdentity(origin)
}

func eckoSafeSource(source string) string {
	if u, err := url.Parse(source); err == nil && u.Host != "" {
		u.User = nil
		return u.String()
	}
	return source
}

func eckoOwner(components map[string]component, state stateFile, id, repo string) string {
	if !managesEcko(id, repo, state.Components[id]) {
		return ""
	}
	for _, oid := range sortedIDs(components) {
		if oid != id && managesEcko(oid, components[oid].Repo, state.Components[oid]) {
			return oid
		}
	}
	return ""
}

func probesEckoAdapters(gate *hookGate, id string, c component) bool {
	if !c.User {
		return id == "ecko" || id == "echo"
	}
	return eckoRepo(c.Repo) && c.Install == eckoInstaller && gate.approve(c, "install", eckoInstaller+" "+eckoReportFlag)
}

func recordEckoAdapters(home, id, dir string, lk lockFile) error {
	if dir == "" {
		fmt.Printf("%s: no locked store; no adapters recorded\n", id)
		return nil
	}
	pin := lk.Components[id]
	tracked, err := git(dir, "ls-tree", pin.Commit, "--", eckoInstaller)
	if err != nil || !strings.HasPrefix(tracked, "100755 blob ") {
		return fmt.Errorf("%s: adapter report requires a tracked regular executable", id)
	}
	scratch, err := os.MkdirTemp(filepath.Join(home, ".gap"), "ecko-report-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	verified, state, err := gapCaptureStore(context.Background(), home, dir, scratch, pin.Commit, pin.Tree)
	if err != nil {
		return err
	}
	if state != storeOK {
		return fmt.Errorf("%s: source changed before adapter report", id)
	}
	script := filepath.Join(verified, eckoInstaller)
	cmd := exec.Command(script, eckoReportFlag)
	cmd.Dir = verified
	out, err := cmd.Output()
	if err != nil {
		fmt.Printf("%s reported nothing; no adapters recorded\n", id)
		return nil
	}
	var adapters []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			adapters = append(adapters, line)
		}
	}
	sort.Strings(adapters)
	return writeEckoState(home, id, lk.Components[id].Commit, adapters)
}

func writeEckoState(home, id, commit string, adapters []string) error {
	state, err := readState(home)
	if err != nil {
		return err
	}
	entry := state.Components[id]
	entry.Commit, entry.Adapters = commit, adapters
	state.Components[id] = entry
	return writeState(home, state)
}
