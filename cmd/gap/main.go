// Command gap publishes global/AGENTS.md and global/commands/*.md into the files each agent harness already reads.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	trustLine = "Trust both GAP hooks (SessionStart and SubagentStart) in Codex with /hooks, confirm a session and a subagent both get the policy, then run: gap sync --remove-codex-legacy"
	// Ledger value for Codex AGENTS.md once its legacy GAP prefix is stripped; never a sha256 digest.
	cleaned = "cleaned"
)

// docsDir is the absolute global/docs/agents path that adapt writes into every policy link.
var docsDir string

// errSkipped means at least one destination was refused; the reason is already on stderr.
var errSkipped = errors.New("skipped")

var errPolicyChanged = errors.New("policy destination changed during sync")

func run(args []string) int {
	cmd := rootCmd()
	cmd.SetArgs(args)
	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	cmd.SilenceErrors = true
	exitCode = 0
	if err := cmd.Execute(); err != nil {
		writeHumanError(os.Stderr, err)
		return 1
	}
	return exitCode
}

func syncAll(opts syncOptions) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	repoRoot, err := sourceRoot()
	if err != nil {
		return err
	}
	projectRoot, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	stopWorking := startWorking("Checking packages and stores")
	defer stopWorking()
	d, lk, err := effectivePins(repoRoot, home, projectRoot, opts.Profile)
	if err != nil {
		return err
	}
	if d.Profile == "crew" {
		stopWorking()
		if opts.RemoveLegacy {
			return errors.New("crew sync cannot remove home-directory Codex policy")
		}
		if agentMode() && !opts.Yes {
			return crewInteraction(projectRoot)
		}
		return initProject(projectRoot, "crew", false)
	}
	_, statErr := os.Stat(projectConfigFile(projectRoot))
	configured := statErr == nil
	pins, err := lockFor(d, lk)
	if err != nil {
		return err
	}
	codexHome, err := resolveCodexHome(os.Getenv("CODEX_HOME"), home)
	if err != nil {
		return err
	}
	codexPolicy := filepath.Join(codexHome, "gap", "global-agent-policy.md")
	dests, err := policyDests(home, codexPolicy)
	if err != nil {
		return err
	}
	docsDir = filepath.Join(repoRoot, "global", "docs", "agents")
	co, err := readCheckout(repoRoot)
	if err != nil {
		return err
	}
	if refusal := refuseCheckout(co); refusal != "" {
		return errors.New(refusal)
	}

	personal, personalErr := resolvePersonal(home, repoRoot, opts.NoOverlay)
	policy, err := effectivePolicy(policyInput{read: repoReader(repoRoot), docs: docsDir, personal: personal})
	if err != nil {
		return err
	}
	cmds, err := policyCommands(repoRoot, personal)
	if err != nil && personalErr == nil {
		personalErr = err
	}
	groups := syncGroups(d, pins, projectRoot, len(dests), len(cmds))
	switch personal.state() {
	case personalOn:
		groups[0].Summary += "; personal " + homeLabel(home, personal.entryPath())
	case personalStoredOff:
		groups[0].Summary += "; personal " + homeLabel(home, personal.entryPath()) + " left out (overlay off)"
	}
	stopWorking()
	sel, err := chooseGroups(groups, opts.Only, opts.Skip, opts.Yes)
	if err != nil {
		return err
	}
	if sel["policy"] && personalErr != nil {
		return personalErr
	}
	if opts.RemoveLegacy && !sel["policy"] {
		return errors.New("--remove-codex-legacy needs the policy group")
	}
	registered, _, err := registeredPins(repoRoot, home)
	if err != nil {
		return err
	}
	state, err := readState(home)
	if err != nil {
		return err
	}
	for id, c := range d.Components {
		if sel[id] && managesEcko(id, c.Repo, state.Components[id]) {
			if err := checkEckoLifecycle(home, registered.Components, id); err != nil {
				return err
			}
		}
	}
	if configured {
		noteProject(projectRoot)
	}
	full := len(opts.Only) == 0 && len(opts.Skip) == 0 && len(skippedIDs(groups, sel)) == 0
	maps.DeleteFunc(d.Components, func(id string, _ component) bool { return !sel[id] })
	bar := startProgress("sync", 0)
	defer bar.stop()
	var planSteps []progressStep
	if len(d.Components) > 0 {
		planSteps = append(planSteps, progressStep{Label: "fetch sources"})
	}
	if sel["policy"] {
		planSteps = append(planSteps, progressStep{Label: "policy"})
	}
	for _, id := range sortedIDs(d.Components) {
		planSteps = append(planSteps, progressStep{Label: id, Hue: bar.groupHue(d.Components[id])})
	}
	if len(d.Components) > 0 {
		planSteps = append(planSteps,
			progressStep{Label: "commands and MCP"},
			progressStep{Label: "skills: upgrade unedited"},
			progressStep{Label: "skills: install missing"},
			progressStep{Label: "skills: check drift"},
		)
	}
	if len(d.Components) > 0 || full {
		planSteps = append(planSteps, progressStep{Label: "search index"})
	}
	bar.plan(planSteps)
	if len(d.Components) > 0 {
		bar.step("fetch sources", nil)
	}
	if err := prepareComponentSourcesProgress(home, d, pins); err != nil {
		return err
	}
	if err := checkCommandOwners(repoRoot, home, d, personal); err != nil {
		return err
	}
	ledgerPath := filepath.Join(home, ".gap", "published.json")
	ledger, err := readLedger(ledgerPath)
	if err != nil {
		return err
	}

	out := newReport(os.Stdout)
	skipped, ok := false, true
	if sel["policy"] {
		bar.step("policy", nil)
		out.section("policy", groups[0].Summary)
		policyTotal := len(dests) + len(cmds)
		policyOK := true
		codexWrote := false
		if personal.enabled() {
			if err := recordPersonalSource(ledger, ledgerPath, personal); err != nil {
				return err
			}
		}
		for i, c := range dests {
			bar.item(i+1, policyTotal, tildePath(c.dest))
			wrote, err := publishPolicy(policy.body, c.dest, c.cursor, ledger, ledgerPath, true, home)
			if err != nil {
				return err
			}
			if !wrote {
				skipped = true
				policyOK = false
			}
			if c.dest == codexPolicy && wrote {
				codexWrote = true
			}
		}

		commandsOK, err := publishCommandsWithProgress(repoRoot, home, personal, ledger, ledgerPath, len(dests), policyTotal)
		if err != nil {
			return err
		}
		if !commandsOK {
			skipped = true
			policyOK = false
		}

		payload := policy.body
		// Cleanup runs before this run's hook install, so a hook added just now (not yet trusted in /hooks) never counts.
		if opts.RemoveLegacy {
			if !codexWrote {
				fmt.Fprintf(os.Stderr, "Refusing to strip unmarked Codex policy; this run did not publish the GAP policy file: %s\n", codexPolicy)
				skipped = true
				policyOK = false
			} else if stripped, err := cleanupLegacyCodex(codexHome, codexPolicy, payload, ledger, home, ledgerPath); err != nil {
				return err
			} else if !stripped {
				skipped = true
				policyOK = false
			}
		}
		if ok, err = afterCodexPublish(codexWrote, codexPolicy, payload, codexHome, home); err != nil {
			return err
		}
		if !personal.enabled() && policyOK && ledger[ledgerPersonalSource] != "" {
			delete(ledger, ledgerPersonalSource)
			if err := writeLedger(ledgerPath, ledger); err != nil {
				return err
			}
		}
		bar.mark(policyOK && ok)
	}
	entries, hooksOK, err := componentEntries(home, projectRoot, d, pins)
	if err != nil {
		return err
	}
	skipped = skipped || !hooksOK
	if len(d.Components) > 0 {
		bar.step("commands and MCP", nil)
	}
	ownedCommands, commandsOK, err := publishComponentCommands(repoRoot, home, d, personal, ledger, ledgerPath)
	if err != nil {
		return err
	}
	skipped = skipped || !commandsOK
	mcpFailures, err := publishComponentMCP(home, d, mcpInventory{})
	if err != nil {
		return err
	}
	skipped = skipped || len(mcpFailures) > 0
	if len(d.Components) > 0 {
		bar.mark(commandsOK && len(mcpFailures) == 0)
	}
	skillsOK, driftOK := true, true
	if len(entries) > 0 {
		bar.step("skills: upgrade unedited", nil)
		out.section("skills", fmt.Sprintf("install missing skills, then check drift (%d skills)", skillCount(entries)))
		upgradeOK := upgradeUntouched(home, entries)
		bar.mark(upgradeOK)
		skillsOK = upgradeOK
		bar.step("skills: install missing", nil)
		installOK := installSkills(home, entries)
		bar.mark(installOK)
		skillsOK = installOK && skillsOK
		bar.step("skills: check drift", nil)
		driftOK, err = checkDrift(home, entries)
		if err == nil {
			bar.mark(driftOK)
		}
	} else if len(d.Components) > 0 {
		bar.add(-3)
	}
	if !configured && slices.ContainsFunc(entries, projectSkillInPlace) {
		noteProject(projectRoot)
	}
	if err != nil {
		return err
	}
	if len(d.Components) > 0 || full {
		bar.step("search index", nil)
		bar.mark(indexAfterSync(home, projectRoot, opts.Profile, d, pins))
	}
	if skillsOK {
		if err := recordDeclarativeInstalls(home, projectRoot, d, ownedCommands, mcpFailures); err != nil {
			return err
		}
	}
	bar.step("", nil)
	bar.stop()
	if len(entries) > 0 && skillsOK && driftOK {
		out.result(true, "skill installation and drift review complete")
	}
	config := empryoConfig(home)
	for _, advice := range []string{empryoPinAdviceFrom(config, empryoPinsFor(home)), empryoInstructionAdviceFrom(config, empryoWorkingConfig(home))} {
		if advice != "" {
			fmt.Println(advice)
		}
	}
	if left := skippedIDs(groups, sel); len(left) > 0 && out.tty {
		out.println()
		out.printf("  %s %s\n", out.tone("○", colorDim), out.tone("skipped this run: "+strings.Join(left, ", "), colorDim))
		out.printf("    %s\n", out.tone("set enabled = false under [components.<id>] in ~/.config/gap/gap.toml to skip it every time", colorDim))
	} else if len(left) > 0 {
		fmt.Printf("Skipped this run: %s. To leave a package out of every sync, set enabled = false under [components.<id>] in ~/.config/gap/gap.toml.\n", strings.Join(left, ", "))
	}
	if !ok || skipped || !skillsOK || !driftOK {
		if out.tty {
			out.println()
			out.result(false, "Sync finished with items left over. Run gap status for detail.")
		}
		return errSkipped
	}
	if out.tty {
		out.println()
		out.result(true, "Sync complete.")
	}
	return nil
}

func projectSkillInPlace(e manifestEntry) bool {
	if e.Project == "" {
		return false
	}
	return slices.ContainsFunc(e.Skills, func(name string) bool { return entryDriftCount(e, e.Project, name) == 0 })
}

// commandCount is the number of top-level global/commands/*.md files publishCommands writes.
func commandCount(repoRoot string) int {
	names, _ := globalCommandNames(repoRoot)
	return len(names)
}

// empryoConfig reads Empryo's global config through readRegular, so a named pipe cannot block status or sync. A missing or non-regular file returns nil.
func empryoConfig(home string) []byte {
	b, err := readRegular(filepath.Join(home, ".empryo", "config.json"))
	if err != nil {
		return nil
	}
	return b
}

func empryoWorkingConfig(home string) []byte {
	dir, err := os.Getwd()
	if err != nil {
		return nil
	}
	return empryoProjectConfig(home, dir)
}

func empryoProjectConfig(home, projectRoot string) []byte {
	if projectRoot == "" || filepath.Clean(projectRoot) == filepath.Clean(home) || sameFile(projectRoot, home) {
		return nil
	}
	return empryoConfig(projectRoot)
}

// empryoPinAdvice reads Empryo's global config and, when the user lists [integrations] empryo_pins and skills.autoLoad differs from them, returns the settings call that fixes it. gap never writes Empryo's config.
func empryoPinAdvice(home string) string {
	return empryoPinAdviceFrom(empryoConfig(home), empryoPinsFor(home))
}

// empryoPinsFor is the skill set the user wants in Empryo's skills.autoLoad, from [integrations] empryo_pins. Pinned skills load in full into every prompt.
func empryoPinsFor(home string) []string {
	in, err := readIntegrations(home)
	if err != nil {
		return nil
	}
	return in.EmpryoPins
}

func empryoPinAdviceFrom(b []byte, pins []string) string {
	if b == nil || len(pins) == 0 {
		return ""
	}
	var config struct {
		Skills struct {
			AutoLoad []string `json:"autoLoad"`
		} `json:"skills"`
	}
	if json.Unmarshal(b, &config) != nil || slices.Equal(slices.Sorted(slices.Values(config.Skills.AutoLoad)), slices.Sorted(slices.Values(pins))) {
		return ""
	}
	want, _ := json.Marshal(pins)
	return fmt.Sprintf("Empryo pins %d skills in skills.autoLoad; your [integrations] empryo_pins lists %s. Ask an agent inside Empryo to run:\n  settings(action:\"set\", key:\"skills.autoLoad\", value:'%s', scope:\"global\")", len(config.Skills.AutoLoad), strings.Join(pins, ", "), want)
}

// empryoInstructionAdvice returns the settings call that turns on Empryo's codex instruction source when a readable Empryo config leaves it out, since without it Empryo never loads a project's AGENTS.md. gap never writes Empryo's config.
func empryoInstructionAdvice(home, dir string) string {
	return empryoInstructionAdviceFrom(empryoConfig(home), empryoProjectConfig(home, dir))
}

func empryoInstructionAdviceFrom(global, project []byte) string {
	type sources struct {
		InstructionFiles *[]string `json:"instructionFiles"`
	}
	var local, config sources
	scope := "global"
	if project != nil && json.Unmarshal(project, &local) == nil && local.InstructionFiles != nil {
		config, scope = local, "project"
	} else if global == nil || json.Unmarshal(global, &config) != nil {
		return ""
	}
	var ids []string
	if config.InstructionFiles != nil {
		ids = *config.InstructionFiles
	}
	if slices.Contains(ids, "codex") {
		return ""
	}
	if len(ids) == 0 {
		ids = []string{"empryo"}
	}
	want, _ := json.Marshal(append(slices.Clone(ids), "codex"))
	return fmt.Sprintf("Empryo does not load project AGENTS.md files: instructionFiles leaves out codex. Ask an agent inside Empryo to run:\n  settings(action:\"set\", key:\"instructionFiles\", value:'%s', scope:\"%s\")", want, scope)
}

func publishCommands(repoRoot, home string, ledger map[string]string, ledgerPath string) (bool, error) {
	return publishCommandsWithProgress(repoRoot, home, personalPolicy{}, ledger, ledgerPath, 0, 0)
}

func publishCommandsWithProgress(repoRoot, home string, personal personalPolicy, ledger map[string]string, ledgerPath string, itemOffset, itemTotal int) (bool, error) {
	if err := checkCommandOwners(repoRoot, home, distro{}, personal); err != nil {
		return false, err
	}
	cmds, err := policyCommands(repoRoot, personal)
	if err != nil {
		return false, err
	}
	global, err := globalCommandNames(repoRoot)
	if err != nil {
		return false, err
	}
	if itemTotal == 0 {
		itemTotal = len(cmds)
	}
	ok := true
	keep := map[string]bool{}
	for i, c := range cmds {
		activeProgress.item(itemOffset+i+1, itemTotal, c.name)
		personalOnly := !slices.Contains(global, c.name)
		for _, dest := range commandDests(home, c.name) {
			keep[dest] = true
			key := ledgerPersonalCommand + dest
			wrote, err := publishThen(string(c.body), dest, ledger, ledgerPath, true, home, func(l map[string]string) {
				if personalOnly {
					l[key] = digest(string(c.body))
				} else {
					delete(l, key)
				}
			})
			if err != nil {
				return false, err
			}
			if !wrote {
				ok = false
				if personalOnly && ledger[dest] != digest(string(c.body)) {
					delete(ledger, key)
				}
			}
		}
	}
	return ok, retirePersonalCommands(ledger, ledgerPath, keep)
}

func globalCommandNames(repoRoot string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "global", "commands"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// publishComponentCommands publishes each component's manifest commands like global/commands and returns the paths it owns per id.
// Two sources that publish the same command name is an error.
func publishComponentCommands(repoRoot, home string, d distro, personal personalPolicy, ledger map[string]string, ledgerPath string) (map[string][]string, bool, error) {
	if err := checkCommandOwners(repoRoot, home, d, personal); err != nil {
		return nil, false, err
	}
	owned := map[string][]string{}
	ok := true
	for _, id := range sortedIDs(d.Components) {
		c := d.Components[id]
		if len(c.Commands) == 0 {
			continue
		}
		for _, rel := range c.Commands {
			name := filepath.Base(rel)
			b, err := readUtilityFile(c.Store, rel)
			if err != nil {
				return nil, false, err
			}
			for _, dest := range commandDests(home, name) {
				if cur, err := os.ReadFile(dest); err == nil && string(cur) == string(b) && ledger[dest] == digest(string(b)) {
					if err := recordOwnership(home, id, nil, []string{dest}, ""); err != nil {
						return nil, false, err
					}
					owned[id] = append(owned[id], dest)
					continue
				}
				wrote, err := publish(string(b), dest, ledger, ledgerPath, true, home)
				if err != nil {
					return nil, false, err
				}
				if !wrote {
					ok = false
					continue
				}
				if err := recordOwnership(home, id, nil, []string{dest}, ""); err != nil {
					return nil, false, err
				}
				owned[id] = append(owned[id], dest)
			}
		}
	}
	return owned, ok, nil
}

// localPersonal is the personal layer a command that is not a sync publishes against: the configured one, or none when it cannot resolve.
func localPersonal(home, repoRoot string) personalPolicy {
	p, _ := resolvePersonal(home, repoRoot, false)
	return p
}

// checkCommandOwners checks that every command name has one owner across global/commands, personal, and packages.
// personal is the layer this run publishes, so --no-overlay leaves personal commands out of the claims.
func checkCommandOwners(repoRoot, home string, selected distro, personal personalPolicy) error {
	d, lk, err := registeredPins(repoRoot, home)
	if err != nil {
		return err
	}
	for id := range selected.Components {
		delete(d.Components, id)
	}
	if err := loadLocalManifests(home, d, lk, nil); err != nil {
		return err
	}
	for id, c := range selected.Components {
		d.Components[id] = c
	}
	state, err := readState(home)
	if err != nil {
		return err
	}
	cmds, err := policyCommands(repoRoot, personal)
	if err != nil {
		return err
	}
	globals := make([]string, 0, len(cmds))
	for _, c := range cmds {
		globals = append(globals, c.name)
	}
	return checkCommandClaims(globals, d, state, localCommandNameKey(home))
}

func checkCommandClaims(globals []string, d distro, state stateFile, key func(string) string) error {
	owners := map[string]string{}
	claim := func(name, id string) error {
		k := key(name)
		if prev, exists := owners[k]; exists && prev != id {
			return fmt.Errorf("command %s is published by both %s and %s", name, prev, id)
		}
		owners[k] = id
		return nil
	}
	for _, name := range globals {
		k := key(name)
		if _, exists := owners[k]; exists {
			return fmt.Errorf("global/commands publishes command %s twice", name)
		}
		owners[k] = "global/commands"
	}
	for _, id := range sortedIDs(d.Components) {
		if c := d.Components[id]; c.User && !c.Manifest && c.Store == "" {
			return fmt.Errorf("cannot determine %s command ownership; run gap update %s before publishing commands", id, id)
		}
		seen := map[string]bool{}
		for _, rel := range d.Components[id].Commands {
			name := filepath.Base(rel)
			k := key(name)
			if seen[k] {
				return fmt.Errorf("package %s publishes command %s twice", id, name)
			}
			seen[k] = true
			if err := claim(name, id); err != nil {
				return err
			}
		}
	}
	for id, entry := range state.Components {
		for _, path := range entry.Commands {
			if err := claim(filepath.Base(path), id); err != nil {
				return err
			}
		}
	}
	return nil
}

var sourceRootFor string

func sourceRoot() (string, error) {
	if sourceRootFor != "" {
		return sourceRootFor, nil
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(file) {
		return checkoutRoot()
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if _, err := os.Stat(filepath.Join(root, "global", "AGENTS.md")); err != nil {
		return checkoutRoot()
	}
	return root, nil
}

// gitLocalEnv is `git rev-parse --local-env-vars`. An inherited GIT_DIR (git hooks, bare-repo dotfiles)
// would otherwise point every checkout check at a different repo.
var gitLocalEnv = []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_COMMON_DIR"}

// gitEnv is the environment minus gitLocalEnv, so git acts on the repo gap names, not an inherited one.
func gitEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitLocalEnv, name) || name == "GIT_TERMINAL_PROMPT"
	})
	return append(env, "GIT_TERMINAL_PROMPT=0")
}

func gitRoot(dir string) (string, error) {
	out, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	return strings.TrimSuffix(out, "\n"), err
}

func git(dir string, args ...string) (string, error) {
	out, err := gitOutput(dir, args...)
	return strings.TrimSpace(out), err
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
	}
	return string(out), err
}

type checkout struct {
	branch, primary string
	unmerged        bool
}

func readCheckout(root string) (checkout, error) {
	originHead, err := git(root, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return checkout{}, errors.New("refusing to publish: origin/HEAD is not set; run git remote set-head origin --auto")
	}
	c := checkout{primary: strings.TrimPrefix(originHead, "origin/")}
	_, diffErr := git(root, "diff", "--quiet", "refs/remotes/origin/HEAD", "--", "global/", "skills/", "gap.toml", "gap.lock")
	untracked, untrackedErr := git(root, "ls-files", "--others", "--exclude-standard", "--", "global/", "skills/", "gap.toml", "gap.lock")
	ignored, ignoredErr := git(root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--", "global/", "skills/", "gap.toml", "gap.lock")
	c.unmerged = diffErr != nil || untrackedErr != nil || ignoredErr != nil || untracked != "" || ignoredBlocks(ignored)
	c.branch, err = git(root, "rev-parse", "--abbrev-ref", "HEAD")
	return c, err
}

// refuseCheckout returns why this checkout must not publish, or "" when it may.
func refuseCheckout(c checkout) string {
	if c.branch != c.primary {
		return fmt.Sprintf("refusing to publish from %s; checkout %s", c.branch, c.primary)
	}
	if c.unmerged {
		return fmt.Sprintf("refusing to publish: global/ or skills/ differs from origin/%s (gap.toml and gap.lock are gated the same way); commit, merge and pull first", c.primary)
	}
	return ""
}

// ignoredBlocks reports whether an ignored path would change what gap publishes or installs.
// node_modules and .DS_Store do not.
func ignoredBlocks(list string) bool {
	list = strings.TrimRight(list, "\x00")
	if list == "" {
		return false
	}
	for _, path := range strings.Split(list, "\x00") {
		if path != "" && ignoredPathBlocks(path) {
			return true
		}
	}
	return false
}

func ignoredPathBlocks(path string) bool {
	path = filepath.ToSlash(path)
	switch path {
	case "global/AGENTS.md", "gap.toml", "gap.lock":
		return true
	}
	if filepath.Dir(path) == "global/commands" && strings.HasSuffix(path, ".md") {
		return true
	}
	if strings.HasPrefix(path, "skills/") {
		return !indexPathExcluded(strings.TrimPrefix(path, "skills/")) && filepath.Base(path) != ".DS_Store"
	}
	return false
}

func resolveCodexHome(env, home string) (string, error) {
	return resolveHarnessHome("CODEX_HOME", env, filepath.Join(home, ".codex"))
}

const (
	gapBegin    = "<!-- gap:begin -->"
	gapEnd      = "<!-- gap:end -->"
	cursorFront = "---\nalwaysApply: true\n---\n\n"
)

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// ours reports whether a destination may be overwritten without asking:
// it is missing, already the payload, or byte-for-byte the last publish.
func ours(existing string, exists bool, payload, last string) bool {
	return !exists || existing == payload || (last != "" && digest(existing) == last)
}

// ledgerPrefixEnd finds the line boundary where the leading text hashes to last.
func ledgerPrefixEnd(existing, last string) (int, bool) {
	for cut := 0; cut < len(existing); {
		next := len(existing)
		if nl := strings.IndexByte(existing[cut:], '\n'); nl >= 0 {
			next = cut + nl + 1
		}
		if digest(existing[:next]) == last {
			return next, true
		}
		cut = next
	}
	return 0, false
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func hookCommand(policyPath string) string {
	return "cat " + shellQuote(policyPath)
}

type hookResult int

const (
	hookChanged hookResult = iota
	hookPresent
	hookMalformed
)

// SessionStart covers root sessions; SubagentStart is the only event Codex runs for subagents.
// An empty matcher means the group carries no matcher key.
var gapEvents = []struct{ event, matcher string }{
	{"SessionStart", "startup|resume|clear|compact"},
	{"SubagentStart", ""},
}

// insertGapHook appends the GAP hook to each event that lacks it. Other entries keep their values;
// key order is not preserved because hooks.json is rewritten from a decoded map.
func insertGapHook(text, policyPath string) (string, hookResult) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return "", hookMalformed
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", hookMalformed
	}
	doc, ok := root.(map[string]any)
	if !ok {
		return "", hookMalformed
	}
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok {
		return "", hookMalformed
	}
	command := hookCommand(policyPath)
	changed := false
	for _, e := range gapEvents {
		current, exists := hooks[e.event]
		groups, isList := current.([]any)
		if exists && !isList {
			return "", hookMalformed
		}
		if hasGapHook(groups, e.matcher, command) {
			continue
		}
		group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 10, "additionalContextLimit": 0}}}
		if e.matcher != "" {
			group["matcher"] = e.matcher
		}
		hooks[e.event] = append(groups, group)
		changed = true
	}
	if !changed {
		return "", hookPresent
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if enc.Encode(doc) != nil {
		return "", hookMalformed
	}
	return buf.String(), hookChanged
}

func hasGapHook(groups []any, matcher, command string) bool {
	for _, g := range groups {
		group, ok := g.(map[string]any)
		if !ok || !gapMatcher(group, matcher) {
			continue
		}
		list, _ := group["hooks"].([]any)
		for _, h := range list {
			if isGapHookEntry(h, command) {
				return true
			}
		}
	}
	return false
}

// gapMatcher reports whether a hook group carries the matcher insertGapHook writes for its event.
func gapMatcher(group map[string]any, matcher string) bool {
	m, has := group["matcher"]
	return !((matcher == "" && has) || (matcher != "" && m != matcher))
}

// isGapHookEntry reports whether one hook entry is the command hook insertGapHook writes.
func isGapHookEntry(h any, command string) bool {
	hook, ok := h.(map[string]any)
	return ok && hook["type"] == "command" && hook["command"] == command && isZero(hook["additionalContextLimit"]) && hook["async"] != true
}

// removeGapHook is the inverse of insertGapHook: it drops only the GAP hook from each gapEvents event.
// A group left with no hooks and an event left with no groups are dropped. empty reports that nothing but an empty hooks table remains.
func removeGapHook(text, policyPath string) (out string, empty bool, res hookResult) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var root any
	if dec.Decode(&root) != nil {
		return "", false, hookMalformed
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false, hookMalformed
	}
	doc, ok := root.(map[string]any)
	if !ok {
		return "", false, hookMalformed
	}
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok {
		return "", false, hookMalformed
	}
	command := hookCommand(policyPath)
	changed := false
	for _, e := range gapEvents {
		current, exists := hooks[e.event]
		if !exists {
			continue
		}
		groups, isList := current.([]any)
		if !isList {
			return "", false, hookMalformed
		}
		var kept []any
		for _, g := range groups {
			group, ok := g.(map[string]any)
			if !ok || !gapMatcher(group, e.matcher) {
				kept = append(kept, g)
				continue
			}
			list, _ := group["hooks"].([]any)
			var rest []any
			for _, h := range list {
				if isGapHookEntry(h, command) {
					changed = true
					continue
				}
				rest = append(rest, h)
			}
			if len(rest) == len(list) {
				kept = append(kept, g)
				continue
			}
			if len(rest) > 0 {
				group["hooks"] = rest
				kept = append(kept, group)
			}
		}
		if len(kept) == 0 {
			delete(hooks, e.event)
		} else {
			hooks[e.event] = kept
		}
	}
	if !changed {
		return "", false, hookPresent
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if enc.Encode(doc) != nil {
		return "", false, hookMalformed
	}
	return buf.String(), len(hooks) == 0 && len(doc) == 1, hookChanged
}

func isZero(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	f, err := n.Float64()
	return err == nil && f == 0
}

func writeAtomic(path, text string) error {
	return writeStaged(path, text, func(tmp string) error { return os.Rename(tmp, path) })
}

func writeStaged(path, text string, commit func(string) error) error {
	return writeStagedAt(path, fmt.Sprintf("%s.%d.tmp", path, os.Getpid()), text, commit)
}

func writeStagedAt(path, tmp, text string, commit func(string) error) error {
	if err := stageText(path, tmp, text); err != nil {
		return err
	}
	defer os.Remove(tmp)
	err := commit(tmp)
	if committed(tmp, path) {
		markMutated()
	}
	return err
}

func stageText(path, tmp, text string) (result error) {
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mode := fs.FileMode(0o644)
	preserveMode := info != nil && info.Mode().IsRegular()
	if preserveMode {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if result != nil {
			os.Remove(tmp)
		}
	}()
	if preserveMode {
		if err := file.Chmod(mode); err != nil {
			file.Close()
			return err
		}
	}
	_, writeErr := file.WriteString(text)
	closeErr := file.Close()
	return errors.Join(writeErr, closeErr)
}

func committed(tmp, path string) bool {
	staged, err := os.Lstat(tmp)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	live, err := os.Lstat(path)
	return err == nil && os.SameFile(staged, live)
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	markMutated()
	return os.WriteFile(dst, b, info.Mode().Perm())
}

func readLedger(path string) (map[string]string, error) {
	ledger := map[string]string{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ledger, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &ledger); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if ledger == nil {
		ledger = map[string]string{}
	}
	return ledger, nil
}

// ledgerWrite writes published.json. Tests replace it to interrupt a run between writes.
var ledgerWrite = writeAtomic

func writeLedger(path string, ledger map[string]string) error {
	b, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return err
	}
	return ledgerWrite(path, string(b)+"\n")
}

func backupPath(dest, root string) string {
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	tail, err := filepath.Rel(root, dest)
	if err != nil || strings.HasPrefix(tail, "..") {
		tail = dest[1:]
	}
	return filepath.Join(root, ".gap", "backups", stamp, tail)
}

// recoveryKeep is the number of timestamped recovery copies retained per destination.
const recoveryKeep = 3

func recoveryID(dest, home string) string {
	rel, err := filepath.Rel(home, dest)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return strings.TrimPrefix(dest, string(filepath.Separator))
	}
	return rel
}

func recoveryDir(dest, home string) string {
	return filepath.Join(home, ".gap", "recovery", recoveryID(dest, home))
}

func makeRecovery(dest, home string) (string, error) {
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	parent := recoveryDir(dest, home)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(parent, stamp+"-")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(dest)), nil
}

var pruneRecovery = pruneRecoveryDir

func isMovedLegacyRecovery(name string) bool {
	return strings.Contains(name, ".gap-recovery-")
}

func recoveryHoldsSymlink(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

var relocateDir = relocateDirFile

func copyTree(src, dst string) error {
	markMutated()
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if isSymlink(info) {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	}
	if info.IsDir() {
		if err := os.Mkdir(dst, 0o755); err != nil {
			return err
		}
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", src)
	}
	return copyPolicyFile(src, dst)
}

func relocateDirFile(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if !isCrossDevice(err) {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func removeLegacyRecovery(dest, home string) {
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(dest), "."+filepath.Base(dest)+".gap-recovery-*"))
	if err != nil {
		return
	}
	for _, p := range matches {
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() {
			continue
		}
		dst := filepath.Join(recoveryDir(dest, home), filepath.Base(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: moving leftover recovery dir %s: %v\n", p, err)
			continue
		}
		if err := relocateDir(p, dst); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: moving leftover recovery dir %s: %v\n", p, err)
			continue
		}
		fmt.Println("Moved leftover recovery dir " + p + " to " + dst)
	}
}

func pruneRecoveryDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	regular := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if recoveryHoldsSymlink(filepath.Join(dir, name)) || isMovedLegacyRecovery(name) {
			continue
		}
		regular = append(regular, name)
	}
	slices.Sort(regular)
	if len(regular) <= recoveryKeep {
		return nil
	}
	for _, name := range regular[:len(regular)-recoveryKeep] {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

const replaceWarning = "This harness will no longer load that file. The backup keeps the bytes only. Add to global/AGENTS.md only rules you want every harness to follow."

func replacePrompt(dest, backup string) string {
	return fmt.Sprintf("%s is not the GAP publish. Move it to %s and replace it with GAP? %s [y/N] ", dest, backup, replaceWarning)
}

// termReady and confirmLine are the terminal boundary. Tests replace them.
var (
	termReady   = stdinIsTerminal
	confirmLine = stdinLine
)

var stdin struct {
	file   *os.File
	reader *bufio.Reader
}

// stdinLine shares a reader per os.Stdin so pasted answers survive between prompts.
// A read without a terminating newline returns no answer, so EOF cannot submit a partial confirmation.
func stdinLine() string {
	line, err := stdinAnswer()
	if err != nil {
		return ""
	}
	return line
}

func stdinAnswer() (string, error) {
	if stdin.file != os.Stdin {
		stdin.file, stdin.reader = os.Stdin, bufio.NewReader(os.Stdin)
	}
	line, err := stdin.reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return line, nil
}

func confirmReplace(dest, backup string) bool {
	var ok bool
	activeProgress.suspended(func() {
		fmt.Print(replacePrompt(dest, backup))
		ok = strings.ToLower(strings.TrimSpace(confirmLine())) == "y"
	})
	return ok
}

func splicePrompt(dest, backup string) string {
	return fmt.Sprintf("%s is not the GAP publish. Back it up to %s and append the GAP block? The rest of the file stays. [y/N] ", dest, backup)
}

func confirmSplice(dest, backup string) bool {
	var ok bool
	activeProgress.suspended(func() {
		fmt.Print(splicePrompt(dest, backup))
		ok = strings.ToLower(strings.TrimSpace(confirmLine())) == "y"
	})
	return ok
}

func refuse(format string, args ...any) (bool, error) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	return false, nil
}

func isSymlink(info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }

func marked(body string) string {
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return gapBegin + "\n" + body + gapEnd + "\n"
}

func canonical(body string, cursor bool) string {
	if cursor {
		return cursorFront + marked(body)
	}
	return marked(body)
}

func findMarkerLine(text, marker string, from int) (start, end int, ok bool) {
	for from < len(text) {
		i := strings.Index(text[from:], marker)
		if i < 0 {
			return 0, 0, false
		}
		i += from
		if i > 0 && text[i-1] != '\n' {
			from = i + 1
			continue
		}
		after := i + len(marker)
		switch {
		case after == len(text):
			return i, after, true
		case text[after] == '\n':
			return i, after + 1, true
		case text[after] == '\r' && after+1 < len(text) && text[after+1] == '\n':
			return i, after + 2, true
		default:
			from = i + 1
		}
	}
	return 0, 0, false
}

// gapSpan is the last complete marker pair. An appended block stays last, so a stray begin line above it is outside.
func gapSpan(text string) (start, innerStart, innerEnd, end int, ok bool) {
	for from := 0; ; {
		beginStart, beginEnd, found := findMarkerLine(text, gapBegin, from)
		if !found {
			return
		}
		endStart, endLine, found := findMarkerLine(text, gapEnd, beginEnd)
		if !found {
			return
		}
		for {
			s, e, found := findMarkerLine(text, gapBegin, beginEnd)
			if !found || s >= endStart {
				break
			}
			beginStart, beginEnd = s, e
		}
		start, innerStart, innerEnd, end, ok = beginStart, beginEnd, endStart, endLine, true
		from = endLine
	}
}

func replaceBlock(text, body string) (string, bool) {
	start, _, _, end, ok := gapSpan(text)
	if !ok {
		return "", false
	}
	return text[:start] + marked(body) + text[end:], true
}

func appendBlock(existing, body string) string {
	block := marked(body)
	if existing == "" || strings.HasSuffix(existing, "\n") {
		return existing + block
	}
	return existing + "\n" + block
}

func blockInner(text string) (string, bool) {
	_, innerStart, innerEnd, _, ok := gapSpan(text)
	if !ok {
		return "", false
	}
	return text[innerStart:innerEnd], true
}

func matchesPublish(onDisk, payload string) bool {
	inner, ok := blockInner(onDisk)
	return ok && inner == payload
}

func policyUnchanged(dest, existing, linkTarget string, before fs.FileInfo) error {
	current, err := os.Lstat(dest)
	if errors.Is(err, fs.ErrNotExist) {
		if before == nil {
			return nil
		}
		return errPolicyChanged
	}
	if err != nil {
		return err
	}
	if before == nil || !os.SameFile(before, current) || before.Mode() != current.Mode() {
		return errPolicyChanged
	}
	if isSymlink(current) {
		got, err := os.Readlink(dest)
		if err != nil {
			return err
		}
		if got != linkTarget {
			return errPolicyChanged
		}
		return nil
	}
	if current.Mode().IsRegular() {
		b, err := os.ReadFile(dest)
		if err != nil {
			return err
		}
		if string(b) != existing {
			return errPolicyChanged
		}
	}
	return nil
}

func policyContentUnchanged(path, existing, linkTarget string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if isSymlink(info) {
		got, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if got != linkTarget {
			return errPolicyChanged
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return errPolicyChanged
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(b) != existing {
		return errPolicyChanged
	}
	return nil
}

var (
	renamePolicy = os.Rename
	linkPolicy   = os.Link
)

func isCrossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV)
}

var (
	copyPolicy     = copyPolicyFile
	afterCopyWrite func(src, dst string)
)

func copyRace(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errPolicyChanged) {
		return errPolicyChanged
	}
	return err
}

func copyPolicyFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return copyRace(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if isSymlink(info) {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(target, dst); err != nil {
			return err
		}
		got, err := os.Readlink(dst)
		if err != nil || got != target {
			os.Remove(dst)
			if err != nil {
				return err
			}
			return errPolicyChanged
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", src)
	}
	perm := info.Mode().Perm()
	in, err := os.Open(src)
	if err != nil {
		return copyRace(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	cleanup := func() { out.Close(); os.Remove(dst) }
	if err := out.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		cleanup()
		return err
	}
	if err := out.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	if afterCopyWrite != nil {
		afterCopyWrite(src, dst)
	}
	want, err := os.ReadFile(src)
	if err != nil {
		os.Remove(dst)
		return copyRace(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		os.Remove(dst)
		return err
	}
	if string(got) != string(want) {
		os.Remove(dst)
		return fmt.Errorf("%s: %w", dst, errPolicyChanged)
	}
	return nil
}

func restorePolicy(backup, dest string) error {
	info, err := os.Lstat(backup)
	if err != nil {
		return err
	}
	if isSymlink(info) {
		target, err := os.Readlink(backup)
		if err != nil {
			return err
		}
		return os.Symlink(target, dest)
	}
	if err := os.Link(backup, dest); err == nil || !isCrossDevice(err) {
		return err
	}
	return copyPolicy(backup, dest)
}

func recoveryDiverged(backup, existing, linkTarget string) bool {
	info, err := os.Lstat(backup)
	if err != nil {
		return false
	}
	if isSymlink(info) {
		got, err := os.Readlink(backup)
		return err == nil && got != linkTarget
	}
	if !info.Mode().IsRegular() {
		return false
	}
	b, err := os.ReadFile(backup)
	return err == nil && string(b) != existing
}

func refuseChanged(dest, backup string, restoreErr error) (bool, error) {
	switch {
	case backup != "" && restoreErr != nil:
		return refuse("Refusing to publish policy changed during sync: %s (previous policy retained at %s; restore: %v)", dest, backup, restoreErr)
	case backup != "":
		return refuse("Refusing to publish policy changed during sync: %s (previous policy retained at %s)", dest, backup)
	default:
		return refuse("Refusing to publish policy changed during sync: %s", dest)
	}
}

func commitPublish(dest, text, body string, ledger map[string]string, ledgerFile, existing, linkTarget, backupRoot, preparedBackup string, before fs.FileInfo) (bool, error) {
	var backup string
	var restoreErr error
	err := writeStaged(dest, text, func(tmp string) (err error) {
		if err := policyUnchanged(dest, existing, linkTarget, before); err != nil {
			return err
		}
		if before != nil && before.Mode().IsRegular() && existing == text {
			return nil
		}
		if before != nil {
			backup = preparedBackup
			if backup == "" {
				var makeErr error
				backup, makeErr = makeRecovery(dest, backupRoot)
				if makeErr != nil {
					return makeErr
				}
			}
			copied := false
			if err := renamePolicy(dest, backup); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					os.RemoveAll(filepath.Dir(backup))
					backup = ""
					return errPolicyChanged
				}
				if !isCrossDevice(err) {
					os.RemoveAll(filepath.Dir(backup))
					backup = ""
					return err
				}
				if err := copyPolicy(dest, backup); err != nil {
					os.RemoveAll(filepath.Dir(backup))
					backup = ""
					return copyRace(err)
				}
				if err := policyContentUnchanged(backup, existing, linkTarget); err != nil {
					os.RemoveAll(filepath.Dir(backup))
					backup = ""
					return err
				}
				if err := policyUnchanged(dest, existing, linkTarget, before); err != nil {
					return err
				}
				if err := os.Remove(dest); err != nil {
					os.RemoveAll(filepath.Dir(backup))
					backup = ""
					return err
				}
				copied = true
			}
			defer func() {
				if err != nil && backup != "" {
					restoreErr = restorePolicy(backup, dest)
				}
			}()
			if !copied {
				if err := policyUnchanged(backup, existing, linkTarget, before); err != nil {
					return err
				}
			}
		}
		if err := linkPolicy(tmp, dest); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return errPolicyChanged
			}
			return err
		}
		return nil
	})
	if restoreErr != nil {
		markMutated()
	}
	if backup == "" && preparedBackup != "" {
		os.RemoveAll(filepath.Dir(preparedBackup))
	}
	if errors.Is(err, errPolicyChanged) {
		return refuseChanged(dest, backup, restoreErr)
	}
	if err != nil {
		if restoreErr != nil {
			return false, fmt.Errorf("restore %s from %s: %w (publish failed: %v)", dest, backup, restoreErr, err)
		}
		return false, err
	}
	if backup != "" {
		if recoveryDiverged(backup, existing, linkTarget) {
			fmt.Fprintf(os.Stderr, "Warning: live policy edit retained only at %s\n", backup)
		} else {
			fmt.Println("Previous policy retained at " + backup)
		}
	}
	ledger[dest] = digest(body)
	if err := writeLedger(ledgerFile, ledger); err != nil {
		return false, err
	}
	if err := pruneRecovery(recoveryDir(dest, backupRoot)); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: pruning recovery copies at %s: %v\n", recoveryDir(dest, backupRoot), err)
	}
	newReport(os.Stdout).wrote(dest)
	return true, nil
}

func publish(payload, dest string, ledger map[string]string, ledgerFile string, allowPrompt bool, backupRoot string) (bool, error) {
	return publishThen(payload, dest, ledger, ledgerFile, allowPrompt, backupRoot, nil)
}

// publishThen is publish with a ledger change that lands in the same published.json write as dest's digest,
// applied only after dest was written.
func publishThen(payload, dest string, ledger map[string]string, ledgerFile string, allowPrompt bool, backupRoot string, then func(map[string]string)) (bool, error) {
	var existing string
	exists, symlink := false, false
	info, err := os.Lstat(dest)
	switch {
	case err == nil && isSymlink(info):
		symlink = true
	case err == nil && info.Mode().IsRegular():
		b, err := os.ReadFile(dest)
		if err != nil {
			return false, err
		}
		existing, exists = string(b), true
	case err == nil:
		return false, fmt.Errorf("%s is not a file", dest)
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	if symlink || !ours(existing, exists, payload, ledger[dest]) {
		if !foreignPrompt(allowPrompt, stdinIsTerminal, dest, false) {
			return refuse("Refusing to replace foreign file (no prompt): %s", dest)
		}
		backup := backupPath(dest, backupRoot)
		if !confirmReplace(dest, backup) {
			return false, nil
		}
		if symlink {
			if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
				return false, err
			}
			err = os.Rename(dest, backup)
		} else {
			err = copyFile(dest, backup)
		}
		if err != nil {
			return false, err
		}
		fmt.Println("Backed up to " + backup)
		fmt.Println(replaceWarning)
	}
	if err := writeAtomic(dest, payload); err != nil {
		return false, err
	}
	ledger[dest] = digest(payload)
	if then != nil {
		then(ledger)
	}
	if err := writeLedger(ledgerFile, ledger); err != nil {
		return false, err
	}
	newReport(os.Stdout).wrote(dest)
	return true, nil
}

// publishPolicy writes body, built by effectivePolicy, into one harness file.
func publishPolicy(body, dest string, cursor bool, ledger map[string]string, ledgerFile string, allowPrompt bool, backupRoot string) (bool, error) {
	removeLegacyRecovery(dest, backupRoot)
	unmarked := policyFor(body, cursor)
	var existing, linkTarget string
	exists, symlink := false, false
	info, err := os.Lstat(dest)
	switch {
	case err == nil && isSymlink(info):
		symlink = true
		linkTarget, err = os.Readlink(dest)
		if err != nil {
			return false, err
		}
	case err == nil && info.Mode().IsRegular():
		b, err := os.ReadFile(dest)
		if err != nil {
			return false, err
		}
		existing, exists = string(b), true
	case err == nil:
		return false, fmt.Errorf("%s is not a file", dest)
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	if symlink {
		if !foreignPrompt(allowPrompt, termReady, dest, false) {
			return refuse("Refusing to replace foreign file (no prompt): %s", dest)
		}
		backup, err := makeRecovery(dest, backupRoot)
		if err != nil {
			return false, err
		}
		if !confirmReplace(dest, backup) {
			os.RemoveAll(filepath.Dir(backup))
			return false, nil
		}
		fmt.Println(replaceWarning)
		return commitPublish(dest, canonical(body, cursor), body, ledger, ledgerFile, existing, linkTarget, backupRoot, backup, info)
	}
	if !exists {
		return commitPublish(dest, canonical(body, cursor), body, ledger, ledgerFile, existing, linkTarget, backupRoot, "", info)
	}
	if next, ok := replaceBlock(existing, body); ok {
		return commitPublish(dest, next, body, ledger, ledgerFile, existing, linkTarget, backupRoot, "", info)
	}
	if ours(existing, true, unmarked, ledger[dest]) {
		return commitPublish(dest, canonical(body, cursor), body, ledger, ledgerFile, existing, linkTarget, backupRoot, "", info)
	}
	if !foreignPrompt(allowPrompt, termReady, dest, true) {
		return refuse("Refusing to replace foreign file (no prompt): %s", dest)
	}
	backup := backupPath(dest, backupRoot)
	if !confirmSplice(dest, backup) {
		return false, nil
	}
	info, err = os.Lstat(dest)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return refuse("Refusing to splice policy changed during sync: %s", dest)
	}
	if err != nil {
		return false, err
	}
	b, err := os.ReadFile(dest)
	if err != nil {
		return false, err
	}
	existing = string(b)
	if err := copyFile(dest, backup); err != nil {
		return false, err
	}
	fmt.Println("Backed up to " + backup)
	next, ok := replaceBlock(existing, body)
	if !ok {
		next = appendBlock(existing, body)
	}
	return commitPublish(dest, next, body, ledger, ledgerFile, existing, linkTarget, backupRoot, "", info)
}

func ensureGapHook(codexDir, policyPath, backupRoot string) (bool, error) {
	hooksPath := filepath.Join(codexDir, "hooks.json")
	text := "{\n  \"hooks\": {}\n}\n"
	existed := false
	info, err := os.Lstat(hooksPath)
	switch {
	case err == nil && isSymlink(info):
		return refuse("Refusing to edit hooks.json; it is a symlink: %s", hooksPath)
	case err == nil:
		b, err := os.ReadFile(hooksPath)
		if err != nil {
			return false, err
		}
		text, existed = string(b), true
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	next, res := insertGapHook(text, policyPath)
	switch res {
	case hookPresent:
		return true, nil
	case hookMalformed:
		return refuse("Refusing to edit hooks.json; it is not JSON: %s", hooksPath)
	}
	if existed {
		backup := backupPath(hooksPath, backupRoot)
		if err := copyFile(hooksPath, backup); err != nil {
			return false, err
		}
		fmt.Println("Backed up to " + backup)
	}
	if err := writeAtomic(hooksPath, next); err != nil {
		return false, err
	}
	newReport(os.Stdout).wrote(hooksPath)
	fmt.Println(trustLine)
	return true, nil
}

func cleanupLegacyCodex(codexDir, policyPath, payload string, ledger map[string]string, backupRoot, ledgerFile string) (bool, error) {
	dest := filepath.Join(codexDir, "AGENTS.md")
	if policy, err := os.ReadFile(policyPath); err != nil || !matchesPublish(string(policy), payload) {
		return refuse("Refusing to strip unmarked Codex policy; the GAP policy file is missing or not this publish: %s", policyPath)
	}
	hooksPath := filepath.Join(codexDir, "hooks.json")
	info, err := os.Lstat(hooksPath)
	if err == nil && isSymlink(info) {
		return refuse("Refusing to strip unmarked Codex policy; hooks.json is a symlink: %s", hooksPath)
	}
	var hooksText []byte
	if err == nil {
		hooksText, err = os.ReadFile(hooksPath)
	}
	if err != nil {
		return refuse("Refusing to strip unmarked Codex policy; the GAP hook is not installed: %s", hooksPath)
	}
	if _, res := insertGapHook(string(hooksText), policyPath); res != hookPresent {
		return refuse("Refusing to strip unmarked Codex policy; the GAP hook is not installed: %s", hooksPath)
	}
	last, recorded := ledger[dest]
	if last == cleaned {
		fmt.Printf("Legacy GAP text already stripped from %s; nothing to strip\n", dest)
		return true, nil
	}
	info, err = os.Lstat(dest)
	if errors.Is(err, fs.ErrNotExist) {
		delete(ledger, dest)
		return true, writeLedger(ledgerFile, ledger)
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return refuse("Refusing to strip unmarked Codex policy; not a regular file: %s", dest)
	}
	b, err := os.ReadFile(dest)
	if err != nil {
		return false, err
	}
	cut, ok := ledgerPrefixEnd(string(b), last)
	if !ok {
		why := "prefix does not match the ledger"
		if !recorded {
			why = "no ledger entry records the GAP text"
		}
		return refuse("Refusing to strip unmarked Codex policy; %s: %s", why, dest)
	}
	backup := backupPath(dest, backupRoot)
	if err := copyFile(dest, backup); err != nil {
		return false, err
	}
	if err := writeAtomic(dest, string(b[cut:])); err != nil {
		return false, err
	}
	ledger[dest] = cleaned
	if err := writeLedger(ledgerFile, ledger); err != nil {
		return false, err
	}
	fmt.Println("Backed up to " + backup)
	newReport(os.Stdout).wrote(dest)
	return true, nil
}

// afterCodexPublish installs the Codex hook only when this run wrote the policy file and it still matches.
func afterCodexPublish(wrote bool, policyPath, payload, codexDir, backupRoot string) (bool, error) {
	if !wrote {
		return true, nil
	}
	onDisk, err := os.ReadFile(policyPath)
	if err != nil {
		return refuse("Refusing to install the Codex hook; policy file could not be reread: %s", policyPath)
	}
	if !matchesPublish(string(onDisk), payload) {
		return refuse("Refusing to install the Codex hook; policy file does not match the payload: %s", policyPath)
	}
	return ensureGapHook(codexDir, policyPath, backupRoot)
}
