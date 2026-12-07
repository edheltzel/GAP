package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func manCmd() *cobra.Command {
	var install bool
	cmd := &cobra.Command{
		Use:                   "man",
		Short:                 "Print the gap manual page, or install it next to the gap binary",
		Hidden:                true,
		SilenceUsage:          true,
		DisableFlagsInUseLine: true,
		Args:                  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !install {
				_, err := fmt.Fprint(cmd.OutOrStdout(), manPage(cmd.Root()))
				return err
			}
			exe, err := selfPath()
			if err != nil {
				return err
			}
			if exe, err = filepath.EvalSymlinks(exe); err != nil {
				return err
			}
			page, hint, err := manualBeside(exe)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Installed the manual %s: man gap\n", tildePath(page))
			if hint != "" {
				fmt.Fprintln(cmd.OutOrStdout(), hint)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "write the page to share/man/man1/gap.1 beside the binary's folder")
	return cmd
}

var manFiles = [][2]string{
	{"~/.config/gap/", "Your gap.toml (added packages and overrides) and gap.lock (their locked versions)."},
	{"<repo>/.gap/gap.toml", "Project setup: which packages and skills load in that repo."},
	{"~/.gap/store/<id>/<commit>", "The locked commit of each package; skills install from here."},
	{"~/.gap/backups/", "Copies of files gap replaced or removed."},
	{"~/.gap/recovery/", "Earlier versions of published policy files, newest three kept."},
	{"~/.gap/state.json", "What gap installed, per package."},
	{"~/.gap/published.json", "The ledger of every destination gap publishes to."},
	{"~/.gap/tldr.json", "The tldr pages gap wrote, so it replaces only its own."},
	{"~/.gap/checkout", "The source checkout a release build reads."},
}

var manEnv = [][2]string{
	{"CODEX_HOME", "Codex home for the published policy and hooks. Unset or empty means ~/.codex; a relative path is refused."},
	{"JCODE_HOME", "jcode home for the prompt overlay and skills. Unset means ~/.jcode; empty or relative is refused."},
	{"NO_COLOR", "When set and not empty: plain output without colors, and plain gap prints help instead of opening the TUI."},
	{"TERM", "dumb has the same effect as NO_COLOR."},
	{"VISUAL, EDITOR", "The editor the TUI opens, in that order; vi when both are unset."},
	{"SHELL", "The shell gap completion --install writes for when none is named."},
}

var manExit = [][2]string{
	{"0", "Success, including drift kept with every destination complete."},
	{"1", "An unknown command or extra arguments, a skipped destination, a failed step, or a refused change."},
	{"2", "gap without a command, or gap tui, when stdin or stdout is not a terminal, NO_COLOR is set and not empty, or TERM is dumb."},
}

func manPage(root *cobra.Command) string {
	var b strings.Builder
	line := func(s ...string) { b.WriteString(strings.Join(s, "") + "\n") }
	source := "gap"
	if v := displayVersion(); v != "" {
		source += " " + v
	}
	line(".TH GAP 1 ", manDate(), " ", roffQuote(source), " ", roffQuote("User Commands"))
	line(".SH NAME")
	line(`gap \- `, roffText(lowerFirst(strings.TrimSuffix(root.Short, "."))))
	line(".SH SYNOPSIS")
	line(".SY gap")
	line(".YS")
	line(".SY gap")
	line(".I command")
	line(".RI [ options ]")
	line(`.RI [ "argument .\|.\|." ]`)
	line(".YS")
	line(".SH DESCRIPTION")
	roffBlock(&b, root.Long, ".PP")
	line(".SH COMMANDS")
	listed := map[*cobra.Command]bool{}
	for _, g := range root.Groups() {
		var cmds []*cobra.Command
		for _, c := range root.Commands() {
			if c.GroupID == g.ID && manShown(c) {
				cmds = append(cmds, c)
			}
		}
		if len(cmds) == 0 {
			continue
		}
		line(".SS ", roffText(upperFirst(g.Title)))
		for _, c := range cmds {
			manCommand(&b, c)
			listed[c] = true
		}
	}
	for _, c := range root.Commands() {
		if manShown(c) && !listed[c] {
			manCommand(&b, c)
		}
	}
	line(".SH OPTIONS")
	root.InitDefaultHelpFlag()
	root.InitDefaultVersionFlag()
	manFlags(&b, root.NonInheritedFlags())
	line(".SH EXAMPLES")
	for _, c := range root.Commands() {
		if c.GroupID != "start" || !manShown(c) || c.Example == "" {
			continue
		}
		if !strings.HasSuffix(b.String(), ".SH EXAMPLES\n") {
			line(".PP")
		}
		roffFill(&b, sentence(c.Short))
		roffExample(&b, strings.SplitN(c.Example, "\n", 2)[0])
	}
	line(".PP")
	roffFill(&b, "Explain the terms gap uses.")
	roffExample(&b, "gap help concepts")
	line(".SH FILES")
	manTable(&b, manFiles, ".I ")
	line(".SH ENVIRONMENT")
	manTable(&b, manEnv, ".B ")
	line(".SH EXIT STATUS")
	manTable(&b, manExit, ".B ")
	line(".SH SEE ALSO")
	line(".BR git (1),")
	line(".BR tldr (1)")
	line(".PP")
	line(".UR https://gap.edheltzel.codes/docs/")
	line("The gap documentation")
	line(".UE")
	return b.String()
}

func manShown(c *cobra.Command) bool {
	if c.Name() == "reindex" {
		return true
	}
	if c.IsAvailableCommand() {
		return true
	}
	return c.HasParent() && c.Name() == "help" && !c.Hidden && c.Deprecated == ""
}

func manCommand(b *strings.Builder, c *cobra.Command) {
	b.WriteString(".TP\n" + commandTag(c) + "\n")
	text := c.Long
	if strings.TrimSpace(text) == "" {
		text = sentence(c.Short)
	}
	roffBlock(b, text, ".IP")
	var flags []*pflag.Flag
	c.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		if !f.Hidden && f.Name != "help" {
			flags = append(flags, f)
		}
	})
	if len(flags) > 0 {
		b.WriteString(".RS\n")
		for _, f := range flags {
			manFlag(b, f)
		}
		b.WriteString(".RE\n")
	}
	if strings.TrimSpace(c.Example) != "" {
		b.WriteString(".IP\n")
		roffExample(b, strings.Trim(c.Example, "\n"))
	}
	for _, sub := range c.Commands() {
		if manShown(sub) {
			manCommand(b, sub)
		}
	}
}

var useToken = regexp.MustCompile(`<[^>]+>|[[:alnum:]_][[:alnum:]_.\-/]*`)

func commandTag(c *cobra.Command) string {
	tag := `\fB` + roffLiteral(c.CommandPath()) + `\fR`
	args := strings.Fields(c.Use)
	if len(args) < 2 {
		return tag
	}
	for _, arg := range args[1:] {
		tag += " "
		last := 0
		for _, m := range useToken.FindAllStringIndex(arg, -1) {
			tag += roffLiteral(arg[last:m[0]])
			word := arg[m[0]:m[1]]
			switch {
			case strings.HasPrefix(word, "<"):
				tag += `\fI` + roffLiteral(word[1:len(word)-1]) + `\fR`
			case slices.Contains(c.ValidArgs, word):
				tag += `\fB` + roffLiteral(word) + `\fR`
			default:
				tag += `\fI` + roffLiteral(word) + `\fR`
			}
			last = m[1]
		}
		tag += roffLiteral(arg[last:])
	}
	return tag
}

func manFlags(b *strings.Builder, set *pflag.FlagSet) {
	set.VisitAll(func(f *pflag.Flag) {
		if !f.Hidden {
			manFlag(b, f)
		}
	})
}

func manFlag(b *strings.Builder, f *pflag.Flag) {
	tag := `\fB\-\-` + roffLiteral(f.Name) + `\fR`
	if f.Shorthand != "" {
		tag = `\fB\-` + roffLiteral(f.Shorthand) + `\fR, ` + tag
	}
	name, usage := pflag.UnquoteUsage(f)
	if name != "" {
		tag += ` \fI` + roffLiteral(name) + `\fR`
	}
	b.WriteString(".TP\n" + tag + "\n")
	text := sentence(usage)
	switch f.DefValue {
	case "", "false", "0", "[]":
	default:
		text += " Default: " + f.DefValue + "."
	}
	roffFill(b, text)
}

func manTable(b *strings.Builder, rows [][2]string, macro string) {
	for _, r := range rows {
		b.WriteString(".TP\n" + macro + roffLiteral(r[0]) + "\n")
		roffFill(b, r[1])
	}
}

func roffBlock(b *strings.Builder, text, para string) {
	first := true
	for _, p := range strings.Split(strings.TrimSpace(text), "\n\n") {
		var run []string
		indented, opened := false, false
		flush := func() {
			if len(run) == 0 {
				return
			}
			if !first && !opened {
				b.WriteString(para + "\n")
			}
			first, opened = false, true
			if indented {
				roffExample(b, strings.Join(run, "\n"))
			} else {
				roffFill(b, strings.Join(run, " "))
			}
			run = nil
		}
		for _, l := range strings.Split(p, "\n") {
			if strings.TrimSpace(l) == "" {
				continue
			}
			in := l[0] == ' ' || l[0] == '\t'
			if in != indented {
				flush()
				indented = in
			}
			run = append(run, l)
		}
		flush()
	}
}

var sentenceEnd = regexp.MustCompile(`([[:alnum:])\x60'"][.?!:;]) +([[:upper:](\x60'"])`)

func roffFill(b *strings.Builder, text string) {
	text = strings.Join(strings.Fields(text), " ")
	text = sentenceEnd.ReplaceAllString(text, "$1\n$2")
	for s := range strings.Lines(text) {
		l := ""
		for _, w := range strings.Fields(s) {
			if l != "" && len(l)+1+len(w) > 72 {
				b.WriteString(roffText(l) + "\n")
				l = ""
			}
			l = strings.TrimSpace(l + " " + w)
		}
		b.WriteString(roffText(l) + "\n")
	}
}

func roffExample(b *strings.Builder, text string) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	cut := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if cut < 0 || n < cut {
			cut = n
		}
	}
	b.WriteString(".EX\n")
	for _, l := range lines {
		if len(l) >= cut && cut > 0 {
			l = l[cut:]
		}
		b.WriteString(roffLine(roffLiteral(strings.TrimRight(l, " \t"))) + "\n")
	}
	b.WriteString(".EE\n")
}

var optionDash = regexp.MustCompile(`(^|[\s(\[|="'\x60])(--?)([[:alnum:]])`)

func roffText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\e`)
	s = optionDash.ReplaceAllStringFunc(s, func(m string) string {
		return strings.ReplaceAll(m, "-", `\-`)
	})
	return roffLine(s)
}

func roffLiteral(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\e`), "-", `\-`)
}

func roffLine(s string) string {
	if strings.HasPrefix(s, ".") || strings.HasPrefix(s, "'") {
		return `\&` + s
	}
	return s
}

func roffQuote(s string) string {
	return `"` + strings.ReplaceAll(roffLiteral(s), `"`, `""`) + `"`
}

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ".") {
		return upperFirst(s)
	}
	return upperFirst(s) + "."
}

func upperFirst(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}

func lowerFirst(s string) string {
	for i, r := range s {
		return string(unicode.ToLower(r)) + s[i+len(string(r)):]
	}
	return s
}

func manDate() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.time" {
				if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
					return t.UTC().Format("2006-01-02")
				}
			}
		}
	}
	return time.Now().UTC().Format("2006-01-02")
}

func installManual(out *report, exe string) {
	page, hint, err := manualBeside(exe)
	if err != nil {
		out.done(false, fmt.Sprintf("manual %s not installed: %v", tildePath(page), err))
		return
	}
	if hint != "" {
		out.println(hint)
	}
}

func manualBeside(exe string) (page, hint string, err error) {
	page = filepath.Join(filepath.Dir(filepath.Dir(exe)), "share", "man", "man1", "gap.1")
	if err := writeManual(exe, page); err != nil {
		return page, "", err
	}
	return page, manpathHint(page), nil
}

func writeManual(exe, page string) error {
	text, err := humanCommand(exe, "man").Output()
	if err != nil {
		return err
	}
	return publishReadable(page, text)
}

func manpathHint(page string) string {
	if _, err := exec.LookPath("man"); err != nil {
		return ""
	}
	want, err := filepath.EvalSymlinks(page)
	if err != nil {
		return ""
	}
	found, _ := exec.Command("man", "-w", "gap").Output()
	if got, err := filepath.EvalSymlinks(strings.TrimSpace(string(found))); err == nil && got == want {
		return ""
	}
	root := filepath.Dir(filepath.Dir(page))
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return fmt.Sprintf("man cannot find %s yet; add this line to your shell config: export MANPATH=%s:\"$MANPATH\"", tildePath(page), shellQuote(root))
}

func publishReadable(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	staged, err := stageReadable(path, data)
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	return os.Rename(staged, path)
}

func stageReadable(path string, data []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
