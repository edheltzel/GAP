package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/spf13/cobra"
)

type outputFormat string

const (
	formatHuman outputFormat = "human"
	formatTOON  outputFormat = "toon"
	formatJSON  outputFormat = "json"
)

const (
	codeInteraction = "INTERACTION_REQUIRED"
	codeValidation  = "VALIDATION_ERROR"
	codeUntrusted   = "UNTRUSTED_HOOK"
	codeDrift       = "DRIFT_DETECTED"
	codeChanged     = "STORE_CHANGED"
	codeCrew        = "CREW_PROJECT"
	codeDisabled    = "PACKAGE_DISABLED"
	codeNotFound    = "NOT_FOUND"
	codeIO          = "IO_ERROR"
	codeIncomplete  = "INCOMPLETE"
	codeFailed      = "FAILED"
)

const readOnlyAnnotation = "gap.read_only"

type axiError struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Hint     string `json:"hint,omitempty"`
	RetryCmd string `json:"retry_cmd,omitempty"`
	Mutated  bool   `json:"mutated"`
}

func (e *axiError) Error() string { return e.Message }

func writeHumanError(w io.Writer, err error) {
	var ae *axiError
	if errors.As(err, &ae) && ae.Hint != "" {
		fmt.Fprintf(w, "%s. %s\n", err.Error(), ae.Hint)
		return
	}
	fmt.Fprintln(w, err)
}

func notFoundf(format string, args ...any) error {
	return &axiError{Code: codeNotFound, Message: fmt.Sprintf(format, args...), Hint: "gap list shows the id of every package", RetryCmd: listRetry()}
}

func listRetry() string {
	line := retryCmd("list")
	if axiRun.format == formatTOON && !axiRun.full {
		line += " --full"
	}
	return line
}

type nextStep struct {
	Cmd string `json:"cmd"`
	Why string `json:"why"`
}

type axiEnvelope struct {
	Command    string      `json:"command"`
	OK         bool        `json:"ok"`
	ExitCode   int         `json:"exit_code"`
	Data       any         `json:"data,omitempty"`
	Output     []string    `json:"output,omitempty"`
	Error      *axiError   `json:"error,omitempty"`
	MoreErrors []*axiError `json:"more_errors,omitempty"`
	NextSteps  []nextStep  `json:"next_steps,omitempty"`
}

var axiRun struct {
	format  outputFormat
	full    bool
	flags   string
	args    []string
	running bool
	data    any
	issues  []*axiError
	next    []nextStep
}

var mutatedMark atomic.Bool

func agentMode() bool { return axiRun.format == formatTOON || axiRun.format == formatJSON }

func markMutated() { mutatedMark.Store(true) }

func parseFormat(value, source string) (outputFormat, error) {
	switch f := outputFormat(value); f {
	case formatHuman, formatTOON, formatJSON:
		return f, nil
	}
	return "", fmt.Errorf("%s must be human, toon, or json, not %q", source, value)
}

func resolveFormat(args []string, env string) (format outputFormat, full bool, flags string, err error) {
	if len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		return formatHuman, false, "", nil
	}
	args = bindOptionValues(args)
	value, formatSet, axiFlag := "", false, false
	var badBool error
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, v, hasValue := strings.Cut(a, "=")
		switch {
		case a == "--":
			i = len(args)
		case name == "--axi" || name == "--full":
			on, valid := true, true
			if hasValue {
				on, valid = boolValue(v)
			}
			if !valid {
				badBool = fmt.Errorf("%s must be true or false, not %q", name, v)
				continue
			}
			if name == "--axi" {
				axiFlag = on
			} else {
				full = on
			}
		case a == "--format" && i+1 < len(args):
			i++
			value, formatSet = args[i], true
		case name == "--format" && hasValue:
			value, formatSet = v, true
		}
	}
	switch {
	case formatSet:
		format, err = parseFormat(value, "--format")
		flags = "--format " + value
	case axiFlag:
		format, flags = formatTOON, "--axi"
	case env != "":
		format, err = parseFormat(env, "GAP_FORMAT")
		if err == nil {
			flags = "--format " + env
		}
	case agentEntry(args):
		format, flags = formatTOON, "--axi"
	default:
		format = formatHuman
	}
	if full {
		flags = strings.TrimSpace(flags + " --full")
	}
	if format == formatHuman && err == nil {
		err = badBool
	}
	return format, full, flags, err
}

func boolValue(v string) (on, valid bool) {
	on, err := strconv.ParseBool(v)
	return on, err == nil
}

func agentEntry(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if !strings.HasPrefix(a, "-") {
			return a == "axi" || a == "describe"
		}
	}
	return false
}

func stripOutputFlags(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, _, hasValue := strings.Cut(a, "=")
		switch {
		case a == "--":
			return append(out, args[i:]...)
		case name == "--axi" || name == "--full" || name == "--format" && hasValue:
		case a == "--format" && i+1 < len(args):
			i++
		default:
			out = append(out, a)
		}
	}
	return out
}

func badOutputFlag(args []string) error {
	for _, a := range args {
		if a == "--" {
			return nil
		}
		name, v, hasValue := strings.Cut(a, "=")
		if _, valid := boolValue(v); (name == "--axi" || name == "--full") && hasValue && !valid {
			return &axiError{Code: codeValidation, Message: fmt.Sprintf("invalid argument %q for %q flag: must be true or false", v, name), Hint: "gap help <command> shows the usage"}
		}
	}
	return nil
}

func addOutputFlags(root *cobra.Command) {
	flags := root.PersistentFlags()
	flags.String("format", string(formatHuman), "output format: human, toon (compact, for agents), or json; GAP_FORMAT sets the default")
	flags.Bool("axi", false, "agent mode: same as --format toon; never prompts, reports errors with a code and a retry command")
	flags.Bool("full", false, "with --format toon, print every row and the whole text instead of cutting long output")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := cmd.ValidateRequiredFlags(); err != nil {
			return err
		}
		if err := cmd.ValidateFlagGroups(); err != nil {
			return err
		}
		axiRun.running = true
		return nil
	}
}

func readOnly(cmd *cobra.Command) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[readOnlyAnnotation] = "true"
	return cmd
}

func raise(e *axiError) {
	if agentMode() {
		axiRun.issues = append(axiRun.issues, e)
	}
}

func setResult(v any) {
	if agentMode() {
		axiRun.data = v
	}
}

func noteNext(steps []string) {
	if !agentMode() || len(steps) == 0 || crewHere() {
		return
	}
	for _, step := range steps {
		cmd, why, _ := strings.Cut(step, "    ")
		cmd = strings.TrimSpace(cmd)
		if strings.HasPrefix(cmd, "gap ") {
			cmd = withOutputFlags(cmd)
		}
		axiRun.next = append(axiRun.next, nextStep{Cmd: cmd, Why: strings.TrimSpace(why)})
	}
}

func withOutputFlags(line string) string {
	if axiRun.flags == "" {
		return line
	}
	if before, after, ok := strings.Cut(line, " -- "); ok {
		return before + " " + axiRun.flags + " -- " + after
	}
	return line + " " + axiRun.flags
}

func syncLine(ids []string) string {
	if !agentMode() {
		return "gap sync"
	}
	only := cmp.Or(strings.Join(ids, ","), "policy")
	if strings.HasPrefix(only, "-") {
		return commandLine([]string{"sync", "--only=" + only, "--yes"})
	}
	return commandLine([]string{"sync", "--only", only, "--yes"})
}

func crewHere() bool {
	home, repoRoot, err := gapHomes()
	if err != nil {
		return false
	}
	projectRoot, err := invokingProjectRoot()
	return err == nil && crewProject(home, repoRoot, projectRoot)
}

func storeChangedIssue(id string) {
	raise(&axiError{Code: codeChanged, Message: "the locked source checkout of " + id + " has local changes", Hint: "a person must review the local changes before anything replaces this checkout"})
}

func crewIssue(message string) *axiError {
	return &axiError{Code: codeCrew, Message: message, Hint: "this is a crew project; a person must review it"}
}

func syncStep(ids []string, why string) string {
	if agentMode() && len(ids) == 0 {
		why = "publish only the policy; name packages in --only, or pass --yes for every group, to install their locked versions"
	}
	return syncLine(ids) + "    " + why
}

func validationError(err error, command string) error {
	if err == nil {
		return nil
	}
	return &axiError{Code: codeValidation, Message: err.Error(), Hint: "gap help " + command + " shows the usage"}
}

func humanCommand(exe string, args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "GAP_FORMAT=human")
	return cmd
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_./:@=,+%-]+$`)

func commandLine(args []string) string {
	parts := []string{"gap"}
	for _, a := range args {
		if !plainArg.MatchString(a) {
			a = shellQuote(a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

func retryCmd(args ...string) string {
	if axiRun.flags != "" {
		end := slices.Index(args, "--")
		if end < 0 {
			end = len(args)
		}
		args = slices.Insert(slices.Clone(args), end, strings.Fields(axiRun.flags)...)
	}
	return commandLine(args)
}

func bindOptionValues(args []string) []string {
	root := rootCmd()
	cmd, _, err := root.Find(args)
	if err != nil || cmd.DisableFlagParsing {
		return slices.Clone(args)
	}
	cmd.InheritedFlags()
	flags := cmd.Flags()
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a != "--" && strings.HasPrefix(a, "--") && !strings.Contains(a, "=") && i+1 < len(args) && strings.HasPrefix(args[i+1], "-") {
			if f := flags.Lookup(strings.TrimPrefix(a, "--")); f != nil && f.NoOptDefVal == "" {
				out = append(out, a+"="+args[i+1])
				i++
				continue
			}
		}
		out = append(out, a)
	}
	return out
}

func retryWith(extra ...string) string {
	args := bindOptionValues(axiRun.args)
	_, _, argFlags, _ := resolveFormat(args, "")
	var retryFlags []string
	if axiRun.flags != "" && argFlags != axiRun.flags {
		retryFlags = strings.Fields(axiRun.flags)
		if retryFlags[len(retryFlags)-1] == "--full" {
			retryFlags = retryFlags[:len(retryFlags)-1]
		}
	}
	end := slices.Index(args, "--")
	if end < 0 {
		end = len(args)
	}
	head := slices.Clone(args[:end])
	return commandLine(slices.Concat(retryFlags, head, extra, args[end:]))
}

func foreignPrompt(allowPrompt bool, ready func() bool, dest string, splice bool) bool {
	if !allowPrompt {
		return false
	}
	if agentMode() {
		action := "replacing it"
		if splice {
			action = "appending the GAP block to it"
		}
		raise(&axiError{
			Code:     codeInteraction,
			Message:  dest + " is not the GAP publish; " + action + " needs a yes from a person",
			Hint:     "Run gap sync in a terminal and answer y, or move " + dest + " aside, then retry",
			RetryCmd: retryWith(),
		})
		return false
	}
	return ready()
}

func addInteraction() error {
	return &axiError{
		Code:     codeInteraction,
		Message:  "gap add needs an answer it cannot ask for in agent mode; nothing was installed",
		Hint:     "-y installs without prompts (detected agents, or all of them); name agents with --agent <name> and the scope with -g or -p",
		RetryCmd: retryWith("-y"),
	}
}

func syncInteraction(ids []string) error {
	return &axiError{
		Code:     codeInteraction,
		Message:  "gap sync needs a selection to publish in agent mode; nothing was written",
		Hint:     "--only policy --yes publishes only the policy; --only or --skip picks from: " + strings.Join(ids, ", ") + "; --yes alone syncs every group and runs their installers",
		RetryCmd: retryWith("--only", "policy", "--yes"),
	}
}

func crewInteraction(projectRoot string) error {
	return crewIssue("gap sync with the crew profile writes .gap/gap.toml and AGENTS.md in " + projectRoot + "; nothing was written")
}

func missingPackage(home, repoRoot, projectRoot, id, format string) error {
	d, _, err := readPins(repoRoot)
	if err != nil {
		return notFoundf(format, id)
	}
	view, err := overrideView(d, home, repoRoot, projectRoot)
	if err != nil || !view.Components[id].Disabled {
		return notFoundf(format, id)
	}
	return disabledPackage(id)
}

func disabledPackage(id string) error {
	return &axiError{Code: codeDisabled, Message: fmt.Sprintf("package %s is disabled here", id), Hint: "a person must review why it is disabled"}
}

func untrustedHook(c component, message string) *axiError {
	return &axiError{
		Code:     codeUntrusted,
		Message:  message,
		Hint:     fmt.Sprintf("Add %q to [trust] repos in ~/.config/gap/gap.toml, or run the command in a terminal to approve it once", repoIdentity(c.Repo)),
		RetryCmd: retryWith(),
	}
}

func hookIssue(c component, hook string) {
	raise(untrustedHook(c, fmt.Sprintf("%s: skipped its %s hook; %s is not trusted", c.ID, hook, repoIdentity(c.Repo))))
}

func driftIssue(id string, skills ...string) {
	raise(&axiError{
		Code:    codeDrift,
		Message: strings.Join(skills, ", ") + " drifted from the locked source of " + cmp.Or(id, "its package"),
		Hint:    "a person must review the edited copy before anything replaces it",
	})
}

func driftChoiceIssue(id, skill string) {
	raise(&axiError{
		Code:    codeDrift,
		Message: skill + " drifted from the locked source of " + cmp.Or(id, "its package") + "; left as is",
		Hint:    "a person must review the edited copy before anything replaces it",
	})
}

type statusData struct {
	Profile          string          `json:"profile,omitempty"`
	Packages         []statusPackage `json:"packages"`
	DriftedSkills    []driftedSkill  `json:"drifted_skills,omitempty"`
	Harnesses        []harnessRow    `json:"harnesses,omitempty"`
	RecallCandidates *int            `json:"recall_candidates,omitempty"`
	Empryo           *nextStep       `json:"empryo,omitempty"`
	PathShadow       string          `json:"path_shadow,omitempty"`
}

type statusPackage struct {
	ID     string `json:"id"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
	Store  string `json:"store"`
	New    int    `json:"new"`
	Drift  int    `json:"drift"`
}

type driftedSkill struct {
	Package string `json:"package"`
	Skill   string `json:"skill"`
	Drift   int    `json:"drift"`
}

type harnessRow struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Policy    string `json:"policy"`
	Detail    string `json:"detail"`
}

func noteStatus(profile string, rows []statusRow) {
	if !agentMode() {
		return
	}
	data := &statusData{Profile: profile, Packages: []statusPackage{}}
	for _, r := range rows {
		data.Packages = append(data.Packages, statusPackage{ID: r.id, Ref: r.ref, Commit: r.commit, Store: r.store, New: r.pending, Drift: r.drifted})
		var drifted []string
		for _, s := range r.skills {
			n, _ := strconv.Atoi(strings.TrimPrefix(s[1], "drift="))
			if n == 0 {
				continue
			}
			data.DriftedSkills = append(data.DriftedSkills, driftedSkill{Package: r.id, Skill: s[0], Drift: n})
			drifted = append(drifted, s[0])
		}
		if len(drifted) > 0 {
			driftIssue(r.id, drifted...)
		}
	}
	setResult(data)
}

func noteHarnesses(states []harnessState) {
	data, ok := axiRun.data.(*statusData)
	if !ok {
		return
	}
	for _, s := range states {
		data.Harnesses = append(data.Harnesses, harnessRow{Name: s.name, Installed: s.installed, Policy: s.policy, Detail: s.detail})
	}
}

func noteRecall(n int) {
	if data, ok := axiRun.data.(*statusData); ok {
		data.RecallCandidates = &n
	}
}

func noteStatusNext(advice string) {
	data, ok := axiRun.data.(*statusData)
	why, cmd, found := strings.Cut(advice, ":\n  ")
	if !ok || !found {
		return
	}
	data.Empryo = &nextStep{Cmd: cmd, Why: why + ":"}
}

type listData struct {
	Packages []listPackage `json:"packages"`
}

type listPackage struct {
	ID        string   `json:"id"`
	Source    string   `json:"source"`
	Scope     string   `json:"scope"`
	Repo      string   `json:"repo"`
	Ref       string   `json:"ref"`
	Commit    string   `json:"commit"`
	Hooks     string   `json:"hooks"`
	Held      bool     `json:"held"`
	Disabled  bool     `json:"disabled"`
	Config    string   `json:"config"`
	Overrides []string `json:"overrides"`
}

func noteList(items []itemRow) {
	if !agentMode() {
		return
	}
	data := &listData{Packages: []listPackage{}}
	for _, r := range items {
		data.Packages = append(data.Packages, listPackage{ID: r.ID, Source: r.Source, Scope: r.Scope, Repo: r.Repo, Ref: r.Ref, Commit: r.Commit, Hooks: r.Hooks, Held: r.Held, Disabled: r.Disabled, Config: r.Config, Overrides: append([]string{}, r.Overrides...)})
	}
	setResult(data)
}

type doctorData struct {
	Packages  []doctorPackage `json:"packages"`
	Output    []packageLine   `json:"output,omitempty"`
	Harnesses []doctorHarness `json:"harnesses"`
}

type doctorPackage struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type packageLine struct {
	Package string `json:"package"`
	Line    string `json:"line"`
}

type doctorHarness struct {
	Name    string `json:"name"`
	Present bool   `json:"present"`
	Path    string `json:"path"`
}

func (d *doctorData) add(id, status, detail string) {
	if d != nil {
		d.Packages = append(d.Packages, doctorPackage{ID: id, Status: status, Detail: detail})
	}
}

func (d *doctorData) output(id, text string) {
	if d == nil {
		return
	}
	for _, line := range outputLines([]byte(text)) {
		d.Output = append(d.Output, packageLine{Package: id, Line: line})
	}
}

func newDoctorData() *doctorData {
	if !agentMode() {
		return nil
	}
	return &doctorData{Packages: []doctorPackage{}, Harnesses: []doctorHarness{}}
}

type checkData struct {
	Packages []checkPackage `json:"packages"`
	Commits  []packageLine  `json:"commits,omitempty"`
}

type checkPackage struct {
	ID       string `json:"id"`
	Ref      string `json:"ref"`
	Locked   string `json:"locked"`
	Tip      string `json:"tip"`
	New      int    `json:"new"`
	Diverged bool   `json:"diverged"`
	Error    string `json:"error"`
}

func newCheckData() *checkData {
	if !agentMode() {
		return nil
	}
	return &checkData{Packages: []checkPackage{}}
}

func (d *checkData) add(p checkPackage, commits []string) {
	if d == nil {
		return
	}
	d.Packages = append(d.Packages, p)
	for _, line := range commits {
		d.Commits = append(d.Commits, packageLine{Package: p.ID, Line: line})
	}
}

type searchData struct {
	Query   string        `json:"query"`
	Matches []searchMatch `json:"matches"`
}

type searchMatch struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Tags        string `json:"tags"`
	Add         string `json:"add"`
}

func searchAgent(args []string, packages bool) error {
	query := strings.Join(args, " ")
	if !packages && strings.TrimSpace(query) != "" {
		hits, err := searchSkills(context.Background(), query, 20)
		if err != nil {
			return err
		}
		if len(hits) == 0 {
			return &axiError{Code: codeNotFound, Message: fmt.Sprintf("No skill matches %q.", query), Hint: "gap search with no query lists the known packages", RetryCmd: retryCmd("search")}
		}
		rows := make([]searchMatch, 0, len(hits))
		for _, h := range hits {
			rows = append(rows, searchMatch{ID: h.Skill, Description: h.Name, Add: "gap add " + h.Source + " --skill " + h.Skill})
		}
		setResult(&searchData{Query: query, Matches: rows})
		return nil
	}
	matches, distroIDs, err := searchMatches(query)
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return &axiError{Code: codeNotFound, Message: fmt.Sprintf("No package matches %q.", query), Hint: "gap search with no query lists the known packages", RetryCmd: retryCmd("search")}
	}
	data := &searchData{Query: query, Matches: []searchMatch{}}
	for _, e := range matches {
		data.Matches = append(data.Matches, searchMatch{ID: e.ID, Description: e.Description, Tags: strings.Join(e.Tags, ", "), Add: addCommand(e, distroIDs)})
	}
	setResult(data)
	return nil
}

type sourceData struct {
	Path string `json:"path"`
}

type pinData struct {
	ID       string `json:"id"`
	Ref      string `json:"ref"`
	Commit   string `json:"commit"`
	Previous string `json:"previous"`
	Changed  bool   `json:"changed"`
}

func classifyError(err error) *axiError {
	var ae *axiError
	if errors.As(err, &ae) {
		c := *ae
		if !agentMode() && c.Hint != "" && !strings.Contains(c.Message, c.Hint) {
			c.Message = c.Message + ". " + c.Hint
		}
		return &c
	}
	msg := err.Error()
	var arg argError
	var pathErr *fs.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &arg):
		return &axiError{Code: codeValidation, Message: msg, Hint: "usage: " + arg.cmd + " " + arg.usage + "; example: " + arg.cmd + " " + arg.example}
	case !axiRun.running:
		return &axiError{Code: codeValidation, Message: msg, Hint: "gap help <command> shows the usage"}
	case errors.As(err, &pathErr) || errors.As(err, &linkErr):
		return &axiError{Code: codeIO, Message: msg}
	}
	return &axiError{Code: codeFailed, Message: msg}
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

func outputLines(text []byte) []string {
	var lines []string
	for _, line := range strings.Split(ansiEscape.ReplaceAllString(string(text), ""), "\n") {
		if line = strings.TrimRight(line, " \t\r"); strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func envelopeFor(cmd *cobra.Command, runErr error, captured []byte) axiEnvelope {
	env := axiEnvelope{Command: "gap", ExitCode: exitCode, Data: axiRun.data, NextSteps: axiRun.next}
	if cmd != nil {
		env.Command = cmd.CommandPath()
	}
	issues := slices.Clone(axiRun.issues)
	if crewHere() && !slices.ContainsFunc(issues, func(e *axiError) bool { return e.Code == codeCrew }) {
		issues = append([]*axiError{crewIssue("this command ran inside a crew project")}, issues...)
	}
	if runErr != nil {
		issues = append([]*axiError{classifyError(runErr)}, issues...)
	}
	if len(issues) == 0 && env.ExitCode != 0 {
		issues = append(issues, &axiError{Code: codeIncomplete, Message: env.Command + " did not finish cleanly; see output and stderr"})
	}
	if slices.ContainsFunc(issues, func(e *axiError) bool {
		return e.Code == codeCrew || e.Code == codeChanged || e.Code == codeDrift || e.Code == codeDisabled
	}) {
		env.NextSteps = nil
		for _, e := range issues {
			e.RetryCmd = ""
			e.Hint = "a person must review this before proceeding"
		}
	}
	if len(issues) > 0 {
		if env.ExitCode == 0 {
			env.ExitCode = 1
		}
		mutated := mutatedMark.Load() && (cmd == nil || cmd.Annotations[readOnlyAnnotation] != "true")
		for _, e := range issues {
			e.Mutated = mutated
		}
		env.Error, env.MoreErrors = issues[0], issues[1:]
	}
	if env.Data == nil {
		env.Output = outputLines(captured)
	}
	env.OK = env.Error == nil
	return env
}

func writeEnvelope(w io.Writer, env axiEnvelope, format outputFormat, full bool) error {
	if format == formatJSON {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		return enc.Encode(env)
	}
	text, err := encodeTOON(env, full)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, text)
	return err
}

func runAgent(root *cobra.Command, args []string, format outputFormat, full bool, flags string, w io.Writer) int {
	axiRun.format, axiRun.full, axiRun.flags, axiRun.args = format, full, flags, args
	axiRun.running, axiRun.data, axiRun.issues, axiRun.next = false, nil, nil, nil
	defer func() { axiRun.format, axiRun.args, axiRun.data, axiRun.issues, axiRun.next = "", nil, nil, nil, nil }()
	exitCode = 0
	mutatedMark.Store(false)
	fail := func(err error) int {
		writeEnvelope(w, axiEnvelope{Command: "gap", ExitCode: 1, Error: &axiError{Code: codeIO, Message: err.Error()}}, format, full)
		return 1
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		return fail(err)
	}
	defer null.Close()
	capture, err := os.CreateTemp("", "gap-axi-*")
	if err != nil {
		return fail(err)
	}
	defer os.Remove(capture.Name())
	defer capture.Close()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = null, capture
	if v := displayVersion(); v != "" && root.Version == "" {
		root.Version = v
	}
	root.SetArgs(args)
	cmd, runErr := root.ExecuteC()
	os.Stdin, os.Stdout = oldIn, oldOut
	captured, err := os.ReadFile(capture.Name())
	if err != nil {
		return fail(err)
	}
	env := envelopeFor(cmd, runErr, captured)
	if err := writeEnvelope(w, env, format, full); err != nil {
		fmt.Fprintln(os.Stderr, "gap:", err)
		return 1
	}
	return env.ExitCode
}
