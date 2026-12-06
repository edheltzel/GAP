package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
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
	Skills        []string                       `json:"skills,omitempty"`
	Commands      []string                       `json:"commands,omitempty"`
	SkillCopies   map[string]string              `json:"skillCopies,omitempty"`
	ProjectSkills map[string][]string            `json:"projectSkills,omitempty"`
	MCP           map[string]mcpRegistration     `json:"mcp,omitempty"`
	Dests         map[string]map[string][]string `json:"dests,omitempty"`
	DestTrees     map[string]string              `json:"destTrees,omitempty"`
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
	r := strings.ToLower(strings.TrimRight(repo, "/"))
	r = strings.TrimSuffix(r, ".git")
	for _, prefix := range []string{"https://", "http://", "ssh://", "git@"} {
		r = strings.TrimPrefix(r, prefix)
	}
	r = strings.Replace(r, "github.com:", "github.com/", 1)
	return r == "github.com/edheltzel/ecko" || r == "github.com/edheltzel/echo"
}

func eckoOwner(components map[string]component, id, repo string) string {
	if !eckoRepo(repo) {
		return ""
	}
	for _, oid := range sortedIDs(components) {
		if oid != id && eckoRepo(components[oid].Repo) {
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
	script := filepath.Join(dir, eckoInstaller)
	cmd := exec.Command(script, eckoReportFlag)
	cmd.Dir = dir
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
