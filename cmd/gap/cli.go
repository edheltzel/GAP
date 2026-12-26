package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

var version string

func main() {
	if runMCPEntry(os.Args[1:]) {
		return
	}
	format, full, flags, err := resolveFormat(os.Args[1:], os.Getenv("GAP_FORMAT"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "gap:", err)
		os.Exit(2)
	}
	if format != formatHuman {
		os.Exit(runAgent(rootCmd(), os.Args[1:], format, full, flags, os.Stdout))
	}
	root := rootCmd()
	if err := withoutHelpQuery(root, os.Args[1:], func() error {
		return fang.Execute(context.Background(), root, fangOptions(root)...)
	}); err != nil {
		os.Exit(1)
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func fangOptions(root *cobra.Command) []fang.Option {
	opts := []fang.Option{
		fang.WithoutCompletions(),
		fang.WithoutManpage(),
		fang.WithColorSchemeFunc(terminalColorScheme),
		fang.WithErrorHandler(func(w io.Writer, _ fang.Styles, err error) {
			var missing argError
			if errors.As(err, &missing) {
				out := newReport(root.ErrOrStderr())
				out.out = w
				printArgError(out, missing)
				return
			}
			writeHumanError(w, err)
		}),
	}
	if v := displayVersion(); v != "" {
		opts = append(opts, fang.WithVersion(v))
	}
	return opts
}

func displayVersion() string {
	info, _ := debug.ReadBuildInfo()
	return versionFrom(version, info)
}

func versionFrom(release string, info *debug.BuildInfo) string {
	if release != "" {
		return canonicalVersion(release)
	}
	if info == nil {
		return ""
	}
	revision, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	marker := ""
	if revision != "" {
		marker = "devel+" + revision[:min(7, len(revision))]
		if dirty {
			marker += "-dirty"
		}
	}
	if base := baseRelease(info.Main.Version); base != "" {
		if marker == "" {
			return base
		}
		return base + " (" + marker + ")"
	}
	return marker
}

func baseRelease(v string) string {
	v = strings.TrimSuffix(v, "+dirty")
	if module.IsPseudoVersion(v) {
		base, err := module.PseudoVersionBase(v)
		if err != nil {
			return ""
		}
		return base
	}
	return semver.Canonical(v)
}

type argError struct {
	cmd, arg, usage, flags, example, got string
}

func (e argError) Error() string {
	if e.got != "" {
		return "Invalid argument " + strconv.Quote(e.got) + ": want " + e.arg
	}
	return "Missing required argument: " + e.arg
}

func requireArg(e argError, valid func(string) bool) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return e
		}
		if err := cobra.ExactArgs(1)(cmd, args); err != nil {
			return err
		}
		if valid != nil && !valid(args[0]) {
			e.got = args[0]
			return e
		}
		return nil
	}
}

func validPinSpec(spec string) bool {
	id, ref, ok := strings.Cut(spec, "@")
	return ok && id != "" && ref != ""
}

type syncGroupsValue struct {
	ids   *[]string
	empty bool
}

func newSyncGroups(ids *[]string) *syncGroupsValue { return &syncGroupsValue{ids: ids} }

func (v *syncGroupsValue) String() string { return strings.Join(*v.ids, ",") }

func (v *syncGroupsValue) Set(value string) error {
	if value == "" {
		v.empty = true
		return nil
	}
	*v.ids = append(*v.ids, strings.Split(value, ",")...)
	return nil
}

func (v *syncGroupsValue) Type() string { return "stringSlice" }

func (v *syncGroupsValue) GetSlice() []string { return *v.ids }

func syncGroupArgs(cmd *cobra.Command) error {
	for _, name := range []string{"only", "skip"} {
		if cmd.Flags().Lookup(name).Value.(*syncGroupsValue).empty {
			return argError{cmd: "gap sync", arg: "group", usage: "--" + name + " <group>[,<group>...]", example: "--" + name + " policy"}
		}
	}
	return nil
}

func printArgError(out *report, e argError) {
	out.println()
	out.println(out.tone(" ERROR ", colorBad) + " " + out.tone(e.Error(), colorBad))
	out.println()
	out.println(out.tone("  Usage:", colorDim))
	usage := "    " + out.tone(e.cmd, colorAccent) + " " + e.usage
	if e.flags != "" {
		usage += " " + out.tone(e.flags, colorDim)
	}
	out.println(usage)
	out.println()
	out.println(out.tone("  Example:", colorDim))
	out.println("    " + out.tone(e.cmd, colorAccent) + " " + e.example)
	out.println()
}

func rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "gap",
		Short: "Publish one set of agent rules to every harness",
		Long: `Policy    the rules gap writes into each harness's rules file (AGENTS.md, CLAUDE.md, ...)
Command   a slash-command file gap copies into the command folders of Claude Code, Pi, and OMP
Skill     a folder with a SKILL.md that a harness loads
Package   a repo gap installs at a locked version; it can hold skills, commands, hooks,
          and MCP servers

gap update moves packages to newer commits. gap self-update updates the gap program
itself. The two are unrelated.
New here? Run gap search, then gap add -g owner/repo. gap sync publishes the policy
after that. Plain gap opens the TUI. More: gap help concepts
gap reindex rebuilds the local index that gap find searches.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if agentMode() {
				exitCode = 2
				return &axiError{Code: codeValidation, Message: "no command given", Hint: "gap help lists the commands; gap status shows the state of every package", RetryCmd: retryCmd("status")}
			}
			if tuiReady() {
				return runTUI()
			}
			exitCode = 2
			if err := cmd.Help(); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Agents: gap axi prints live state and next steps; gap describe <command> prints exact flags.")
			return nil
		},
	}
	addOutputFlags(root)
	for _, g := range commandGroups {
		root.AddGroup(&cobra.Group{ID: g.id, Title: g.title})
	}
	root.AddCommand(tuiCmd(), syncCmd(), statusCmd(), sourceCmd(), restoreCmd(), pinCmd(), doctorCmd(), initCommand(), addCmd(), checkCmd(), updateCmd(), removeCmd(), listCmd(), uninstallCmd(), searchCmd(), findCmd(), reindexCmd(), selfUpdateCmd(), completionCmd(), readOnly(conceptsCmd()), axiCmd(), describeCmd(), policyCmd())
	root.SetHelpCommandGroupID("inspect")
	root.AddCommand(manCmd(), tldrCmd(), newGapMCPCommand())
	root.InitDefaultHelpCmd()
	if help, _, err := root.Find([]string{"help"}); err == nil && help != root {
		help.Example = "  gap help sync\n  gap help concepts"
		readOnly(help)
	}
	for _, c := range root.Commands() {
		switch c.Name() {
		case "sync", "update", "add", "restore", "doctor", "init", "remove", "pin", "check", "self-update", "uninstall", "reindex":
			guardLocalMutation(c)
		}
		for _, g := range commandGroups {
			if slices.Contains(g.cmds, c.Name()) {
				c.GroupID = g.id
			}
		}
	}
	root.SetVersionTemplate("{{.Name}} {{.Version}}\n")
	return root
}

var commandGroups = []struct {
	id, title string
	cmds      []string
}{
	{"start", "get started", []string{"sync", "status", "tui", "add"}},
	{"manage", "manage", []string{"update", "remove", "check", "pin", "restore"}},
	{"inspect", "inspect", []string{"list", "source", "doctor", "search", "find", "reindex", "axi", "describe"}},
	{"setup", "setup", []string{"init", "policy", "completion", "self-update", "uninstall"}},
}

func conceptsCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "concepts",
		Hidden: true,
		Short:  "Explain policy, commands, skills, packages, the lock, the store, and scopes",
		Long: `Policy    the rules in global/AGENTS.md; gap sync writes them into each harness's rules file.
Command   a slash-command file, from global/commands/*.md or a package, copied to Claude Code,
          Pi, and OMP, the harnesses that load command files.
Skill     a folder with a SKILL.md that a harness loads.
Package   a git repo or local folder gap installs at a locked version. It can hold skills,
          commands, hooks, and MCP servers. Without a gap-utility.toml, gap add can read a
          repo's .claude-plugin/plugin.json to find the skills it offers. gap.toml lists the
          default packages; gap add adds yours.
          In the files, ` + "`components` and `utilities` mean package" + `, and ` + "`gap-utility.toml` is the package file" + `.

The default set is this GAP checkout: global/AGENTS.md, global/commands/*.md, and gap.toml.
The lock records the exact commit each package installs, its locked version: gap.lock for
default packages, ~/.config/gap/gap.lock for packages you add. The store
(~/.gap/store/<id>/<commit>) holds each locked commit; skills install from it without Node.
A harness is a coding agent (Claude, Codex, Cursor, Pi, ...) whose files gap writes.

gap sync never changes the lock; it installs what the lock records. gap pin locks a ref you
name, and gap update moves a package to the newest commit of its configured ref.
gap self-update updates the gap program itself and moves no package.

Global vs project:
  global   ~/.config/gap/gap.toml. Default skills go to ~/.agents/skills and ~/.claude/skills.
           gap add -g owner/repo adds a package here; its skills go to ~/.agents/skills,
           linked into each agent's own folder.
  project  <repo>/.gap/gap.toml. gap add owner/repo (the default, or -p) inside the repo
           adds it here; its skills go to <repo>/.agents/skills, linked into each agent's
           project folder. A default skill with load = "project" installs into
           <repo>/.agents/skills and <repo>/.claude/skills when the repo matches its
           when.files. enabled = false leaves a package out.
Commands, hooks, and MCP servers are always machine-wide.

More: https://gap.edheltzel.codes/docs/concepts/
Install and update: https://gap.edheltzel.codes/docs/#install-gap`,
	}
}

var exitCode int

func finish(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errSkipped) {
		exitCode = 1
		return nil
	}
	if errors.Is(err, errSyncCancelled) {
		fmt.Println("Nothing synced.")
		return nil
	}
	if errors.Is(err, errAddCancelled) {
		fmt.Println("Installation cancelled")
		return nil
	}
	return err
}

func tuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "tui",
		Example: "  gap tui",
		Short:   "Open the terminal UI: update, check, remove, and disable packages; see status and projects",
		Long: `tui lists every package with its locked version, store, drift, and new commits.
u updates the selected package, c checks it, C checks all. space marks packages you added and
d removes the marked ones (or the selected one) after one confirmation; files move to
~/.gap/backups. Default packages cannot be removed: x disables or enables one in
~/.config/gap/gap.toml.
The Status view shows gap status. The Projects view lists each repo recorded in
~/.gap/projects.json by gap init, gap add --project, and gap sync; f forgets one.
Plain gap opens it too when stdin and stdout are a terminal and NO_COLOR and TERM=dumb are unset.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if agentMode() {
				exitCode = 2
				return &axiError{Code: codeInteraction, Message: "gap tui needs a person at a terminal", Hint: "gap status and gap list report the same state without a terminal", RetryCmd: retryCmd("status")}
			}
			if !tuiReady() {
				exitCode = 2
				fmt.Fprintln(os.Stderr, "gap tui needs a terminal on stdin and stdout, with NO_COLOR and TERM=dumb unset; use gap list and gap status instead.")
				return nil
			}
			return runTUI()
		},
	}
}

func syncCmd() *cobra.Command {
	var opts syncOptions
	cmd := &cobra.Command{
		Use:     "sync",
		Example: "  gap sync --only policy\n  gap sync --skip recall,echo --yes\n  gap sync --yes\n  gap sync --profile crew --yes",
		Short:   "Preview, then publish the policy and commands, install package skills, check skills for drift",
		Long: `sync prints what it will touch, grouped as policy and each package in gap.toml.
On a terminal it opens a picker with every group
checked: space toggles a group, enter syncs, ctrl+c quits before anything is written.
--only, --skip, or --yes skip the picker. Without a terminal every group syncs unless
a flag leaves it out. Agent mode (--format toon|json) writes nothing until one of those
flags picks the groups; with the crew profile it needs --yes.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := syncGroupArgs(cmd); err != nil {
				return err
			}
			return finish(syncAll(opts))
		},
	}
	cmd.Flags().BoolVar(&opts.RemoveLegacy, "remove-codex-legacy", false, "strip the old GAP text from Codex AGENTS.md once both hooks are trusted")
	cmd.Flags().StringVar(&opts.Profile, "profile", "", "apply profiles/NAME.toml over the default packages for this run (e.g. crew)")
	cmd.Flags().Var(newSyncGroups(&opts.Only), "only", "sync only these groups: policy or package ids, comma-separated (e.g. policy,echo)")
	cmd.Flags().Var(newSyncGroups(&opts.Skip), "skip", "leave these groups out of this run, comma-separated (e.g. recall,echo)")
	_ = cmd.RegisterFlagCompletionFunc("only", completeSyncGroups)
	_ = cmd.RegisterFlagCompletionFunc("skip", completeSyncGroups)
	_ = cmd.RegisterFlagCompletionFunc("profile", completeProfiles)
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "sync every selected group without asking")
	cmd.Flags().BoolVar(&opts.NoOverlay, "no-overlay", false, "publish core policy only, leaving your personal config in ~/.config/gap out of this run")
	cmd.MarkFlagsMutuallyExclusive("only", "skip")
	return cmd
}

func statusCmd() *cobra.Command {
	return readOnly(&cobra.Command{
		Use:     "status",
		Example: "  gap status",
		Short:   "Show each package's locked version, store, and skill drift (an installed skill that differs from the locked version). Writes nothing",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := statusAll()
			if errors.Is(err, errCrew) {
				return nil
			}
			if err == nil || errors.Is(err, errSkipped) {
				if home, herr := os.UserHomeDir(); herr == nil && recallEnabled(home) {
					printRecallCandidates()
				}
				if home, herr := os.UserHomeDir(); herr == nil {
					dir, _ := os.Getwd()
					if advice := empryoInstructionAdvice(home, dir); advice != "" {
						fmt.Println(advice)
						noteStatusNext(advice)
					}
				}
				if herr := printHarnessLines(); herr != nil {
					return finish(herr)
				}
				if exe, xerr := selfPath(); xerr == nil {
					reportPathShadow(newReport(os.Stdout), exe)
				}
			}
			return finish(err)
		},
	})
}

var recallTimeout = 5 * time.Second

func printRecallCandidates() {
	n, ok := recallCandidateCount(context.Background(), "")
	if ok {
		noteRecall(n)
		fmt.Printf("recall: %d promotion candidates\n", n)
	}
}

func recallCandidateCount(parent context.Context, project string) (int, bool) {
	recall, err := exec.LookPath("recall")
	if err != nil {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(parent, recallTimeout*4/5)
	defer cancel()
	cmd := exec.CommandContext(ctx, recall, "promote", "--json")
	cmd.WaitDelay = recallTimeout / 5
	out := gapBoundedOutput{Limit: 1 << 20}
	cmd.Dir = project
	cmd.Stdout = &out
	cmd.Env = slices.DeleteFunc(os.Environ(), func(e string) bool { return strings.HasPrefix(e, "GAP_MCP_TOKEN=") })
	if err := cmd.Run(); err != nil || out.Truncated {
		return 0, false
	}
	var report struct {
		Candidates []json.RawMessage `json:"candidates"`
	}
	if json.Unmarshal(out.buf.Bytes(), &report) != nil || report.Candidates == nil {
		return 0, false
	}
	return len(report.Candidates), true
}

func sourceCmd() *cobra.Command {
	return readOnly(&cobra.Command{
		Use:     "source",
		Example: "  gap source\n  cd \"$(gap source)\"",
		Short:   "Print the GAP checkout that sync publishes from. Writes nothing",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := sourceRoot()
			if err != nil {
				return err
			}
			setResult(&sourceData{Path: root})
			fmt.Println(root)
			return nil
		},
	})
}

func restoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "restore [id]",
		Example:           "  gap restore\n  gap restore do-skills",
		Short:             "Reinstall drifted package skills from the lock. No network when the store exists",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeIDs(false, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			return finish(restoreAll(id))
		},
	}
}

func pinCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "pin <id>@<ref>",
		Example:           "  gap pin do-skills@master\n  gap pin echo@v0.14.0",
		Short:             "Lock a default package to a ref you name: record its commit and tree in gap.lock",
		Args:              requireArg(argError{cmd: "gap pin", arg: "<id>@<ref>", usage: "<id>@<ref>", example: "do-skills@master"}, validPinSpec),
		ValidArgsFunction: completeIDs(false, "@"),
		RunE:              func(cmd *cobra.Command, args []string) error { return pinComponent(args[0]) },
	}
}

func doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "doctor",
		Example: "  gap doctor",
		Short:   "Run each package's doctor and report which harnesses are present",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return finish(doctorAll()) },
	}
}

func addCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "add <source>",
		Example: "  gap add owner/repo\n  gap add -g owner/repo\n  gap add owner/repo --list\n  gap add owner/repo --skill review -y",
		Aliases: []string{"install", "i", "a"},
		Short:   "Add skills from any git repo or local folder and install them for your agents",
		Long: `add installs skills from any git repository or local folder, with the same flags as
npx skills add. It records the repo in ~/.config/gap/gap.toml, locks it in
~/.config/gap/gap.lock, and installs the skills you pick. A repo with a gap-utility.toml
(the package file, and optional) also installs its commands, MCP servers, and hooks; a
hook asks before it runs unless the repo is listed under [trust] repos in
~/.config/gap/gap.toml. A matching skills.sh copy is kept and adopted; one that differs
is left alone, and gap restore replaces it with the locked copy.

  Sources:
  owner/repo, owner/repo/path, owner/repo@skill, owner/repo@v1.2.3, owner/repo#ref[@skill],
  GitHub, GitLab, and Azure Repos URLs (a tree URL picks the ref and path), git@host:path,
  ssh:// and https:// git URLs, and a local folder inside a git repository, locked at its
    current commit.
  Download, well-known, and Notion sources are refused.

  Scope:
  project (default, -p, --local)  skills go to <repo>/.agents/skills of the repo you run it
                                    in, recorded with load = "project" in ~/.config/gap/gap.toml
                                    and with the selection in that repo's .gap/gap.toml.
  global (-g)                     skills go to ~/.agents/skills. A default package instead
                                    copies into both ~/.agents/skills and ~/.claude/skills.
    Without -g, -p, or -y, gap asks. Each agent outside .agents/skills gets a symlink to that
  copy, or a copy of its own with --copy. gap sync keeps every copy current.

Commands, hooks, and MCP servers are machine-wide in both scopes. gap remove <id>
removes the package everywhere, including every project copy.`,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := badOutputFlag(args); err != nil {
				return err
			}
			args = stripOutputFlags(args)
			if addWantsHelp(args) {
				return cmd.Help()
			}
			return finish(runAdd(args))
		},
	}
	flags := cmd.Flags()
	flags.BoolP("global", "g", false, "install for every project, under home")
	flags.BoolP("project", "p", false, "install into the current repo (the default)")
	flags.Bool("local", false, "same as --project")
	flags.BoolP("yes", "y", false, "-y installs every skill in the source, without prompts")
	flags.BoolP("list", "l", false, "list the source's skills and exit")
	flags.Bool("all", false, "every skill to every agent, without prompts")
	flags.StringSliceP("agent", "a", nil, "agents to install to, space-separated or repeated (e.g. -a claude-code codex); '*' for all")
	flags.StringSliceP("skill", "s", nil, "skill names to install, space-separated or repeated; '*' for all")
	flags.String("metadata", "", "accepted for compatibility; unused")
	flags.Bool("full-depth", false, "search the whole repo for skills")
	flags.Bool("json", false, "print the results as JSON (needs -y or --all)")
	flags.Bool("copy", false, "copy into each agent folder instead of linking")
	flags.StringSlice("subagent", nil, "Eve subagents to install to, space-separated or repeated")
	flags.String("rename", "", "install the one selected skill under this new name")
	flags.String("id", "", "package id to record (default: the repo name, lowercased)")
	cmd.MarkFlagsMutuallyExclusive("global", "project")
	cmd.MarkFlagsMutuallyExclusive("global", "local")
	return cmd
}

func checkCmd() *cobra.Command {
	return readOnly(&cobra.Command{
		Use:     "check [id]",
		Example: "  gap check\n  gap check do-skills",
		Short:   "List the commits waiting on each package's ref. Changes no lock",
		Long: `check fetches each package's ref into ~/.gap/cache and lists the commits after its locked
version. It changes no lock and installs nothing; gap status shows the counts from the last
check. A package with pin = true is skipped unless it is named.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeIDs(false, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			return finish(checkComponents(id))
		},
	})
}

func updateCmd() *cobra.Command {
	var from, to string
	var opts directoryOptions
	cmd := &cobra.Command{
		Use:     "update [id]",
		Example: "  gap update\n  gap update do-skills\n  gap update --global --dry-run\n  gap update --project --discover\n  gap update --path ./skills --no-lock",
		Short:   "Move packages to their newest commits (does not update gap itself)",
		Long: `update moves each package to the newest commit on its ref, like lazy.nvim's :Lazy update.
It never touches the gap program; gap self-update does that.
A default package's new locked version is written to gap.lock in the GAP checkout with the
commits it brings in; commit and merge gap.lock, then gap sync installs it. A package added
with gap add moves in ~/.config/gap/gap.lock and installs right away. A package with
pin = true is skipped unless it is named.

With one directory selector, update only verified installed skills under that root.
Keep the original manager. Skip unknown sources, fixed versions and unsafe shared changes.
Use --dry-run first. A directory update never runs package hooks.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if directoryFlags(cmd) {
				return opts.validate(cmd, args)
			}
			return cobra.MaximumNArgs(1)(cmd, args)
		},
		ValidArgsFunction: completeIDs(false, ""),
		RunE: func(cmd *cobra.Command, args []string) error {
			if directoryFlags(cmd) {
				return finish(opts.run())
			}
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			if cmd.Flags().Changed("tui-from-ref") || cmd.Flags().Changed("tui-to-ref") {
				return finish(updateSelectedRef(id, from, to))
			}
			return finish(updateUtilities(id))
		},
	}
	f := cmd.Flags()
	f.BoolVar(&opts.global, "global", false, "update skills in ~/.agents/skills")
	f.BoolVar(&opts.project, "project", false, "update skills in the current project's .agents/skills")
	f.StringVar(&opts.path, "path", "", "update installed skills under this directory")
	f.BoolVar(&opts.discover, "discover", false, "list installations without checking upstream")
	f.BoolVar(&opts.dryRun, "dry-run", false, "preview directory changes without applying them")
	f.BoolVar(&opts.strict, "no-lock", false, "never read or write version locks; later sync or restore can undo changes")
	f.BoolVar(&opts.override, "override-holds", false, "ignore update holds for this run, keeping the selected branches")
	f.BoolVar(&opts.force, "force", false, "back up and replace local edits in otherwise eligible skills")
	f.StringArrayVar(&opts.adopt, "adopt", nil, "transfer an installed skills.sh relative path to GAP instead of updating (repeatable)")
	cmd.MarkFlagsMutuallyExclusive("global", "project", "path")
	cmd.Flags().StringVar(&from, "tui-from-ref", "", "previous TUI ref")
	cmd.Flags().StringVar(&to, "tui-to-ref", "", "selected TUI ref")
	cmd.Flags().MarkHidden("tui-from-ref")
	cmd.Flags().MarkHidden("tui-to-ref")
	return cmd
}

func removeCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "remove <id>",
		Example:           "  gap remove my-skills",
		Short:             "Remove a package you added, and every skill it installed, from every project: run its uninstall hook, move its files to ~/.gap/backups. To drop one skill, edit its names instead",
		Args:              requireArg(argError{cmd: "gap remove", arg: "<id>", usage: "<id>", example: "my-skills"}, nil),
		ValidArgsFunction: completeIDs(true, ""),
		RunE:              func(cmd *cobra.Command, args []string) error { return finish(removeUtility(args[0])) },
	}
}

func uninstallCmd() *cobra.Command {
	var opts uninstallOptions
	cmd := &cobra.Command{
		Use:     "uninstall",
		Example: "  gap uninstall --dry-run\n  gap uninstall",
		Short:   "Remove everything gap sync and gap add put on this machine, from GAP's records",
		Long: `uninstall removes every package you added the way gap remove does, then the remaining
recorded MCP servers and commands (including any an interrupted uninstall kept), the GAP block from each policy file (a file
with no markers is deleted only when it matches ~/.gap/published.json), the GAP Codex
hooks, published global commands that match the ledger, and the skills GAP recorded
installing. Anything GAP did not write is left and listed. It previews first and asks
on a terminal. ~/.gap/store, state.json, published.json, and the search index and model in
~/.gap/index and ~/.gap/models are removed only after every step succeeds; a failure exits 1 and keeps them so the command can run again.
~/.gap/backups, ~/.gap/recovery, your ~/.config/gap settings, and the gap binary stay.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return finish(uninstallAll(opts)) },
	}
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "remove without asking")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "print what would be removed and change nothing")
	return cmd
}

func searchCmd() *cobra.Command {
	var packages, local bool
	var k int
	cmd := readOnly(&cobra.Command{
		Use:     "search [query]",
		Example: "  gap search\n  gap search \"web design\"\n  gap search --packages review\n  gap search --local \"review my PR\"",
		Short:   "Search the skill index for a skill to add",
		Long: `search asks skills.sh for skills matching the query and prints a gap add line for
each one. With no query, or with --packages, it searches the package catalog in
catalog.toml, plus your own ~/.config/gap/catalog.toml, instead. --local searches the skills installed on this machine through
the local index, the same search as gap find.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("k") && !local {
				return &axiError{Code: codeValidation, Message: "--k needs --local", Hint: "gap search --local <query> --k 10"}
			}
			if local {
				if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
					return &axiError{Code: codeValidation, Message: "--local needs a query", Hint: "gap search --local <query>"}
				}
				return finish(runFind(args[0], k, "search"))
			}
			if agentMode() {
				return searchAgent(args, packages)
			}
			exitCode = runSearch(args, packages)
			return nil
		},
	})
	cmd.Flags().BoolVar(&packages, "packages", false, "search the package catalog in catalog.toml instead of skills.sh")
	cmd.Flags().BoolVar(&local, "local", false, "search installed skills through the local index, the same way gap find does")
	cmd.Flags().IntVar(&k, "k", 10, "with --local, number of skills to show")
	cmd.MarkFlagsMutuallyExclusive("packages", "local")
	return cmd
}

func listCmd() *cobra.Command {
	return readOnly(&cobra.Command{
		Use:     "list",
		Example: "  gap list",
		Short:   "List every package with its source, locked version, and hook trust",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, _ []string) error { return finish(listUtilities()) },
	})
}

func initCommand() *cobra.Command {
	var adopt bool
	cmd := &cobra.Command{
		Use:     "init [dir]",
		Example: "  gap init\n  gap init ../my-app\n  gap init --adopt",
		Short:   "Write .gap/gap.toml and a policy pointer",
		Long: `init creates <dir>/.gap/gap.toml, the project layer read after ~/.config/gap/gap.toml.
It can set a package's enabled and ref, and a default skill's load and when.files.
A skill with load = "project" installs into <repo>/.agents/skills and
<repo>/.claude/skills when gap sync runs inside a repo that matches its when.files.
gap add writes this file too when it adds a package to this repo.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			root, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			return initProject(root, "project", adopt)
		},
	}
	cmd.Flags().BoolVar(&adopt, "adopt", false, "preserve existing project files while adding missing GAP configuration")
	return cmd
}
