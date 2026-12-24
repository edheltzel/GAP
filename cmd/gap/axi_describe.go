package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const unknownSection = "unknown"

type commandSafety struct {
	ReadOnly            bool     `json:"read_only"`
	MutatesLock         bool     `json:"mutates_lock"`
	MayPrompt           bool     `json:"may_prompt"`
	MayRunHooks         bool     `json:"may_run_hooks"`
	NonInteractiveFlags []string `json:"non_interactive_flags"`
	Note                string   `json:"note,omitempty"`
}

var safetyTable = map[string]commandSafety{
	"add":         {MutatesLock: true, MayPrompt: true, MayRunHooks: true, NonInteractiveFlags: []string{"yes", "all"}, Note: "--global, --project, --agent, and --skill only answer one question each; agent mode never asks: a missing answer is INTERACTION_REQUIRED and an untrusted hook is UNTRUSTED_HOOK"},
	"axi":         {},
	"axi schema":  {Note: "same as gap describe"},
	"check":       {Note: "fetches each ref into ~/.gap/cache; changes no lock"},
	"completion":  {Note: "prints the script; --install writes it where the shell loads it"},
	"concepts":    {},
	"describe":    {},
	"doctor":      {MayPrompt: true, MayRunHooks: true, Note: "runs package doctor hooks, which may write; an untrusted one is skipped with UNTRUSTED_HOOK in agent mode"},
	"help":        {},
	"init":        {},
	"list":        {},
	"mcp":         {MutatesLock: true, Note: "read-only by default; operator-enabled package changes need per-call confirmation, and package hooks never run"},
	"man":         {Note: "prints the page; --install writes it beside the binary"},
	"pin":         {MutatesLock: true},
	"policy":      {},
	"policy init": {Note: "creates missing starter files under ~/.config/gap with an exclusive create; never replaces anything and never writes gap.toml; --dry-run writes nothing"},
	"policy show": {Note: "reads the checkout's global/AGENTS.md and your personal policy; writes nothing"},
	"remove":      {MutatesLock: true, MayPrompt: true, MayRunHooks: true, Note: "an untrusted uninstall hook is UNTRUSTED_HOOK in agent mode"},
	"restore":     {Note: "reinstalls drifted skills from the lock without asking"},
	"find":        {ReadOnly: true, Note: "never uses the network; reads ~/.gap/index and ~/.gap/models, and in agent mode also the checkout's gap.toml and gap.lock, ~/.config/gap/gap.toml, the project's .gap/gap.toml, and profiles/crew.toml when the effective profile is crew"},
	"reindex":     {Note: "writes ~/.gap/index; downloads the pinned embedding model into ~/.gap/models unless --no-model; --keywords rebuilds only the keyword index from installed skills, keeps healthy vector segments, and never uses the network; changes no lock"},
	"search":      {Note: "searches the package catalog from the checkout's catalog.toml plus ~/.config/gap/catalog.toml and never uses the network; --local searches installed skills through the local index, reads ~/.gap/index and ~/.gap/models, and in agent mode also the checkout's gap.toml and gap.lock, ~/.config/gap/gap.toml, the project's .gap/gap.toml, and profiles/crew.toml when the effective profile is crew, the same way gap find does"},
	"self-update": {Note: "replaces the gap program; moves no package"},
	"source":      {},
	"status":      {},
	"sync":        {MayPrompt: true, MayRunHooks: true, NonInteractiveFlags: []string{"yes", "only", "skip"}, Note: "never changes the lock; in agent mode a run without --yes, --only, or --skip (with the crew profile, without --yes), a foreign policy file, or a drift choice is INTERACTION_REQUIRED; --yes alone syncs every group and runs their installers"},
	"tldr":        {Note: "prints the page; --install writes it where tealdeer reads it"},
	"tui":         {MayPrompt: true, Note: "needs a person at a terminal; agent mode refuses it with INTERACTION_REQUIRED"},
	"uninstall":   {MutatesLock: true, MayPrompt: true, MayRunHooks: true, NonInteractiveFlags: []string{"yes", "dry-run"}},
	"update":      {MutatesLock: true, MayPrompt: true, MayRunHooks: true, Note: "an untrusted hook is UNTRUSTED_HOOK in agent mode; directory updates never run hooks, --discover and --dry-run only report, --no-lock bypasses version locks"},
}

var errorCodes = []string{codeInteraction, codeValidation, codeUntrusted, codeDrift, codeChanged, codeCrew, codeDisabled, codeNotFound, codeIO, codeIncomplete, codeFailed}

type argSpec struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Repeat   bool   `json:"repeat"`
}

type flagSpec struct {
	Name          string `json:"name"`
	Short         string `json:"short"`
	Type          string `json:"type"`
	Default       string `json:"default"`
	Required      bool   `json:"required"`
	ExclusiveWith string `json:"exclusive_with"`
	Usage         string `json:"usage"`
}

type commandSpec struct {
	Command     string         `json:"command"`
	Purpose     string         `json:"purpose"`
	Usage       string         `json:"usage"`
	Aliases     []string       `json:"aliases,omitempty"`
	Args        []argSpec      `json:"args"`
	Flags       []flagSpec     `json:"flags"`
	Safety      *commandSafety `json:"safety,omitempty"`
	Examples    []string       `json:"examples"`
	Subcommands []string       `json:"subcommands,omitempty"`
}

type commandBrief struct {
	Command     string `json:"command"`
	ReadOnly    bool   `json:"read_only"`
	MutatesLock bool   `json:"mutates_lock"`
	MayPrompt   bool   `json:"may_prompt"`
	MayRunHooks bool   `json:"may_run_hooks"`
	Purpose     string `json:"purpose"`
}

type describeIndex struct {
	Commands    []commandBrief `json:"commands"`
	GlobalFlags []flagSpec     `json:"global_flags"`
	ErrorCodes  []string       `json:"error_codes"`
}

type dashboardHarness struct {
	Name   string `json:"name"`
	Policy string `json:"policy"`
}

type dashboardPackages struct {
	Total         int `json:"total"`
	Default       int `json:"default"`
	User          int `json:"user"`
	Disabled      int `json:"disabled"`
	Drifted       int `json:"drifted"`
	Behind        int `json:"behind"`
	StoreProblems int `json:"store_problems"`
}

type dashboardData struct {
	Version   string   `json:"version"`
	Source    string   `json:"source"`
	Project   string   `json:"project"`
	Harnesses any      `json:"harnesses"`
	Packages  any      `json:"packages"`
	Commands  string   `json:"commands"`
	Unknown   []string `json:"unknown,omitempty"`
}

func axiCmd() *cobra.Command {
	cmd := readOnly(&cobra.Command{
		Use:     "axi",
		Example: "  gap axi\n  gap axi --format json\n  gap axi schema sync",
		Short:   "For agents: live state, the command index, and next steps in one call. Writes nothing",
		Long: `axi prints a compact dashboard for coding agents: the gap version, the GAP checkout,
the project, detected harnesses and their policy, package counts with drift and new
commits from the last gap check, a one-line command index, and next steps. It prints TOON
unless --format or GAP_FORMAT says otherwise. A section gap cannot read says unknown and
the rest still print. gap describe <command> gives the exact flags of one command.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, next := dashboard(cmd.Root())
			return present(data, next)
		},
	})
	schema := readOnly(&cobra.Command{
		Use:     "schema [command]",
		Example: "  gap axi schema\n  gap axi schema sync",
		Short:   "Same as gap describe",
		RunE:    func(cmd *cobra.Command, args []string) error { return describe(cmd.Root(), args) },
	})
	cmd.AddCommand(schema)
	return cmd
}

func describeCmd() *cobra.Command {
	return readOnly(&cobra.Command{
		Use:     "describe [command]",
		Example: "  gap describe\n  gap describe sync\n  gap describe completion --format json",
		Short:   "For agents: the live spec of every command, or of one. Writes nothing",
		Long: `describe reads the commands this gap binary has and prints, for one command, its
arguments, flags (type, default, required, exclusive), safety (read only, changes the lock,
may ask, may run package hooks), the flags that skip every question, and examples. With no command it lists every
command with its safety, the global flags, and the error codes. It prints TOON unless
--format or GAP_FORMAT says otherwise.`,
		RunE: func(cmd *cobra.Command, args []string) error { return describe(cmd.Root(), args) },
	})
}

func present(data any, next []nextStep) error {
	if agentMode() {
		setResult(data)
		axiRun.next = append(axiRun.next, next...)
		return nil
	}
	text, err := encodeTOON(struct {
		Data      any        `json:"data"`
		NextSteps []nextStep `json:"next_steps,omitempty"`
	}{data, next}, true)
	if err != nil {
		return err
	}
	fmt.Print(text)
	return nil
}

func describe(root *cobra.Command, args []string) error {
	if len(args) == 0 {
		return present(describeAll(root), nil)
	}
	cmd, rest, err := root.Find(args)
	if err != nil || cmd == root || len(rest) > 0 {
		return &axiError{Code: codeNotFound, Message: "gap has no command " + strings.Join(args, " "), Hint: "gap describe with no command lists every command", RetryCmd: retryCmd("describe")}
	}
	return present(describeOne(cmd), nil)
}

func commandKey(cmd *cobra.Command) string {
	return strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()), " ")
}

func walkCommands(root *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			out = append(out, sub)
			walk(sub)
		}
	}
	walk(root)
	return out
}

func safetyOf(cmd *cobra.Command) *commandSafety {
	s, ok := safetyTable[commandKey(cmd)]
	if !ok {
		return nil
	}
	s.ReadOnly = cmd.Annotations[readOnlyAnnotation] == "true"
	if s.NonInteractiveFlags == nil {
		s.NonInteractiveFlags = []string{}
	}
	return &s
}

func describeAll(root *cobra.Command) describeIndex {
	idx := describeIndex{Commands: []commandBrief{}, GlobalFlags: flagSpecs(root.PersistentFlags()), ErrorCodes: errorCodes}
	for _, c := range walkCommands(root) {
		b := commandBrief{Command: c.CommandPath(), Purpose: c.Short}
		if s := safetyOf(c); s != nil {
			b.ReadOnly, b.MutatesLock, b.MayPrompt, b.MayRunHooks = s.ReadOnly, s.MutatesLock, s.MayPrompt, s.MayRunHooks
		}
		idx.Commands = append(idx.Commands, b)
	}
	return idx
}

func describeOne(cmd *cobra.Command) commandSpec {
	return describeOneFormatted(cmd, axiRun.flags)
}

func describeOneFormatted(cmd *cobra.Command, flags string) commandSpec {
	spec := commandSpec{
		Command:  cmd.CommandPath(),
		Purpose:  cmd.Short,
		Usage:    cmd.CommandPath() + strings.TrimPrefix(cmd.Use, cmd.Name()),
		Aliases:  cmd.Aliases,
		Args:     argSpecs(cmd.Use),
		Flags:    flagSpecs(cmd.LocalFlags()),
		Safety:   safetyOf(cmd),
		Examples: []string{},
	}
	for _, line := range strings.Split(cmd.Example, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, cmd.Root().Name()+" ") {
			continue
		}
		if before, after, ok := strings.Cut(line, " > "); ok {
			line = before + " --format human > " + after
		} else if flags != "" {
			line += " " + flags
		}
		spec.Examples = append(spec.Examples, line)
	}
	for _, sub := range cmd.Commands() {
		spec.Subcommands = append(spec.Subcommands, sub.CommandPath())
	}
	return spec
}

func argSpecs(use string) []argSpec {
	args := []argSpec{}
	for _, tok := range strings.Fields(use)[1:] {
		a := argSpec{Required: strings.HasPrefix(tok, "<"), Repeat: strings.HasSuffix(tok, "...")}
		a.Name = strings.NewReplacer("<", "", ">", "", "[", "", "]", "", "...", "").Replace(tok)
		args = append(args, a)
	}
	return args
}

func flagSpecs(set *pflag.FlagSet) []flagSpec {
	specs := []flagSpec{}
	set.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Deprecated != "" || f.Name == "help" {
			return
		}
		s := flagSpec{Name: f.Name, Short: f.Shorthand, Type: f.Value.Type(), Default: f.DefValue, Usage: f.Usage}
		_, s.Required = f.Annotations[cobra.BashCompOneRequiredFlag]
		var others []string
		for _, group := range f.Annotations["cobra_annotation_mutually_exclusive"] {
			for _, name := range strings.Fields(group) {
				if name != f.Name && !slices.Contains(others, name) {
					others = append(others, name)
				}
			}
		}
		s.ExclusiveWith = strings.Join(others, " ")
		specs = append(specs, s)
	})
	return specs
}

func dashboard(root *cobra.Command) (*dashboardData, []nextStep) {
	data := &dashboardData{Version: cmp.Or(displayVersion(), unknownSection), Source: unknownSection, Project: unknownSection, Harnesses: unknownSection, Packages: unknownSection, Commands: commandIndex(root)}
	unknown := func(section string, err error) { data.Unknown = append(data.Unknown, section+": "+err.Error()) }
	var next []nextStep
	step := func(cmd, why string) {
		if axiRun.flags != "" {
			cmd += " " + axiRun.flags
		}
		next = append(next, nextStep{Cmd: cmd, Why: why})
	}
	home, homeErr := os.UserHomeDir()
	repoRoot, srcErr := sourceRoot()
	if srcErr == nil {
		data.Source = repoRoot
	} else {
		unknown("source", srcErr)
	}
	projectRoot, projErr := invokingProjectRoot()
	if projErr == nil {
		data.Project = projectRoot
	} else {
		unknown("project", projErr)
	}
	readErr := cmp.Or(homeErr, srcErr)
	stale := false
	if readErr == nil {
		harnesses := []dashboardHarness{}
		for _, s := range harnessReport(home, repoRoot) {
			if s.installed {
				harnesses = append(harnesses, dashboardHarness{Name: s.name, Policy: s.policy})
				stale = stale || s.policy == policyStale || s.policy == policyMissing
			}
		}
		data.Harnesses = harnesses
	} else {
		unknown("harnesses", readErr)
	}
	var pkgs *dashboardPackages
	if readErr == nil && projErr == nil {
		rows, err := inventory(home, repoRoot, projectRoot, newStoreCache())
		if err == nil {
			pkgs = countPackages(rows)
			data.Packages = pkgs
			for _, row := range rows {
				if row.Off || row.Inactive {
					continue
				}
				if row.Store == storeChanged {
					storeChangedIssue(row.ID)
				}
				if row.Drift > 0 {
					driftIssue(row.ID)
				}
			}
		} else {
			readErr = err
		}
	}
	if pkgs == nil {
		unknown("packages", cmp.Or(readErr, projErr))
		step("gap doctor", "find out why the package state could not be read")
	} else {
		if pkgs.Drifted > 0 {
			step("gap restore", "reinstall drifted skills from the lock")
		}
		if pkgs.StoreProblems > 0 || pkgs.Drifted > 0 {
			step("gap status", "see each package's store, drift, and the fix for it")
		}
		if pkgs.Behind > 0 {
			step("gap check", "list the new commits before gap update moves to them")
		}
	}
	if stale && crewProject(home, repoRoot, projectRoot) {
		unknown("policy", errors.New("stale or missing in some harnesses; this is a crew project, so a person must review it"))
	} else if stale {
		step("gap sync --only policy --yes", "publish the policy to harnesses whose copy is stale or missing")
	}
	step("gap describe <command>", "exact arguments, flags, and safety for one command")
	return data, next
}

func crewProject(home, repoRoot, projectRoot string) bool {
	d, err := readDistro(repoRoot)
	if err != nil || projectRoot == "" {
		return false
	}
	view, err := overrideView(d, home, repoRoot, projectRoot)
	return err == nil && view.Profile == "crew"
}

func countPackages(rows []itemRow) *dashboardPackages {
	p := &dashboardPackages{}
	for _, r := range rows {
		p.Total++
		if r.user() {
			p.User++
		} else {
			p.Default++
		}
		if r.Off {
			p.Disabled++
			continue
		}
		if r.Drift > 0 {
			p.Drifted++
		}
		if r.New > 0 {
			p.Behind++
		}
		if !r.Inactive && r.Store != storeOK {
			p.StoreProblems++
		}
	}
	return p
}

func commandIndex(root *cobra.Command) string {
	var groups []string
	for _, g := range commandGroups {
		var names []string
		for _, c := range root.Commands() {
			if c.GroupID == g.id && c.IsAvailableCommand() {
				names = append(names, c.Name())
			}
		}
		if len(names) > 0 {
			groups = append(groups, g.title+": "+strings.Join(names, " "))
		}
	}
	return strings.Join(groups, "; ")
}
