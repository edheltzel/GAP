package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"
)

func TestHelpListsCommands(t *testing.T) {
	buf := new(bytes.Buffer)
	cmd := rootCmd()
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, obsolete := range []string{"global/skills.json", "npx", "skills.sh"} {
		if strings.Contains(got, obsolete) {
			t.Fatalf("help advertises the removed installer %q:\n%s", obsolete, got)
		}
	}
	for _, name := range []string{"sync", "status", "restore", "pin", "doctor", "init", "add", "update", "remove", "list", "uninstall", "self-update"} {
		if !strings.Contains(got, name) {
			t.Fatalf("help is missing %q:\n%s", name, got)
		}
	}
	first := strings.Fields(got)
	for i, term := range []string{"Policy", "Command", "Skill", "Package"} {
		if !slices.Contains(first[:min(len(first), 60)], term) {
			t.Fatalf("help does not open with term %d %q:\n%s", i, term, got)
		}
	}
	for _, phrase := range []string{"Update the gap program itself", "Move packages to their newest commits (does not update gap itself)", "unrelated"} {
		if !strings.Contains(got, phrase) {
			t.Fatalf("help does not separate update from self-update, missing %q:\n%s", phrase, got)
		}
	}
}

func TestHelpUsesUserTerms(t *testing.T) {
	root := rootCmd()
	root.InitDefaultHelpCmd()
	banned := regexp.MustCompile(`(?i)component|utilit|\bpin(s|ned|ning)?\b`)
	literals := regexp.MustCompile(`(?m)gap-utility\.toml|\[components[^\]]*\]|` + "`components`|`utilities`" + `|gap pin\b|\bpin = true|^\s*pin\s+(<id>|Lock )|Help for pin`)
	var help bytes.Buffer
	root.SetOut(&help)
	root.SetErr(&help)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden && c.Name() != "concepts" {
			return
		}
		help.Reset()
		if err := c.Help(); err != nil {
			t.Fatalf("%s help: %v", c.CommandPath(), err)
		}
		text := help.String()
		if m := banned.FindString(literals.ReplaceAllString(text, "")); m != "" {
			t.Errorf("%s help says %q; use package:\n%s", c.CommandPath(), m, text)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	page := manPage(rootCmd())
	if m := banned.FindString(literals.ReplaceAllString(page, "")); m != "" {
		t.Errorf("gap man says %q; use package:\n%s", m, page)
	}
}

func TestCommandsHaveGroupAndExample(t *testing.T) {
	root := rootCmd()
	root.InitDefaultHelpCmd()
	for _, c := range root.Commands() {
		if c.Hidden {
			continue
		}
		if c.GroupID == "" {
			t.Errorf("%s has no help group", c.Name())
		}
		if c.Runnable() && c.Example == "" {
			t.Errorf("%s has no example", c.Name())
		}
	}
}

func TestHelpConceptsExplainsTerms(t *testing.T) {
	buf := new(bytes.Buffer)
	cmd := rootCmd()
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"help", "concepts"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"Policy", "Command", "Skill", "Package", "locked version", "default", "gap.lock", "~/.gap/store", "self-update", "Global vs project"} {
		if !strings.Contains(buf.String(), term) {
			t.Fatalf("gap help concepts is missing %q:\n%s", term, buf.String())
		}
	}
}

func TestManRendersShortFlags(t *testing.T) {
	out, err := runGap(t, "man")
	if err != nil || !strings.Contains(out, `\fB\-y\fR, \fB\-\-yes\fR`) || strings.Contains(out, `\-\-y\fR`) {
		t.Fatalf("man must print short flags with one dash: %v\n%s", err, out)
	}
}

func TestManCoversEveryCommand(t *testing.T) {
	out, err := runGap(t, "man")
	if err != nil || !strings.HasPrefix(out, ".TH GAP 1 ") {
		t.Fatalf("gap man: %v\n%s", err, out)
	}
	for _, sh := range []string{"NAME", "SYNOPSIS", "DESCRIPTION", "COMMANDS", "OPTIONS", "EXAMPLES", "FILES", "ENVIRONMENT", "EXIT STATUS", "SEE ALSO"} {
		if !strings.Contains(out, "\n.SH "+sh+"\n") {
			t.Errorf("man page has no %s section", sh)
		}
	}
	for _, c := range rootCmd().Commands() {
		if manShown(c) && !strings.Contains(out, `.TP`+"\n"+`\fBgap `+roffLiteral(c.Name())+`\fR`) {
			t.Errorf("man page does not list gap %s", c.Name())
		}
	}
	if !strings.Contains(out, "gap help sync\n") {
		t.Error("man page does not show the help command's examples")
	}
	if !strings.Contains(out, "\ngap reindex \\-\\-no\\-model\n") {
		t.Error("man page does not show gap reindex --no-model")
	}
	if strings.Contains(out, "\n\n") {
		t.Error("man page has a blank line")
	}
	if _, err := exec.LookPath("mandoc"); err != nil {
		return
	}
	page := filepath.Join(t.TempDir(), "gap.1")
	write(t, page, out)
	lint, _ := exec.Command("mandoc", "-T", "lint", "-W", "warning", page).CombinedOutput()
	if len(lint) != 0 {
		t.Fatalf("mandoc lint:\n%s", lint)
	}
}

func TestManMatchesHelpCommands(t *testing.T) {
	man, err := runGap(t, "man")
	if err != nil {
		t.Fatal(err)
	}
	var parents []*cobra.Command
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.HasAvailableSubCommands() && (!c.HasParent() || manShown(c)) {
			parents = append(parents, c)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd())
	checked := map[string]bool{}
	for _, p := range parents {
		buf := new(bytes.Buffer)
		root := rootCmd()
		root.SetOut(buf)
		root.SetErr(buf)
		root.SetArgs(append(strings.Fields(p.CommandPath())[1:], "--help"))
		if err := fang.Execute(context.Background(), root, fangOptions(root)...); err != nil {
			t.Fatalf("%s --help: %v", p.CommandPath(), err)
		}
		for _, c := range p.Commands() {
			checked[c.CommandPath()] = true
			inHelp := regexp.MustCompile("(?m)^\\s+" + regexp.QuoteMeta(c.Name()) + "(\\s|$)").MatchString(buf.String())
			inMan := strings.Contains(man, ".TP\n\\fB"+roffLiteral(c.CommandPath())+"\\fR")
			if inHelp != inMan || inMan != manShown(c) {
				t.Errorf("%s: help lists it %v, man page lists it %v", c.CommandPath(), inHelp, inMan)
			}
		}
	}
	for _, m := range regexp.MustCompile("\\.TP\n\\\\fB(gap (?:\\\\-|[^\\\\\n])+)\\\\fR").FindAllStringSubmatch(man, -1) {
		if path := strings.ReplaceAll(m[1], "\\-", "-"); !checked[path] {
			t.Errorf("man page lists %s, which no help page lists", path)
		}
	}
}

func TestUnknownCommandFails(t *testing.T) {
	cmd := rootCmd()
	cmd.SetOut(new(bytes.Buffer))
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs([]string{"nope"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("unknown command exited clean")
	}
}

func TestMissingArgumentErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"pin"}, "Missing required argument: <id>@<ref>"},
		{[]string{"remove"}, "Missing required argument: <id>"},
		{[]string{"pin", "foo"}, `Invalid argument "foo": want <id>@<ref>`},
		{[]string{"pin", "foo@"}, `Invalid argument "foo@"`},
		{[]string{"pin", "@master"}, `Invalid argument "@master"`},
		{[]string{"sync", "--only="}, "Missing required argument: group"},
		{[]string{"sync", "--skip="}, "Missing required argument: group"},
	} {
		args := tc.args
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			buf := new(bytes.Buffer)
			root := rootCmd()
			root.SetOut(buf)
			root.SetErr(buf)
			root.SetArgs(args)
			if err := fang.Execute(context.Background(), root, fangOptions(root)...); err == nil {
				t.Fatal("missing argument exited clean")
			}
			got := buf.String()
			for _, want := range []string{tc.want, "Usage", "Example", "gap " + args[0]} {
				if !strings.Contains(got, want) {
					t.Fatalf("output is missing %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestExtraArgsKeepCountError(t *testing.T) {
	for _, args := range [][]string{{"remove", "one", "two"}, {"pin", "foo", "extra"}} {
		root := rootCmd()
		root.SetOut(new(bytes.Buffer))
		root.SetErr(new(bytes.Buffer))
		root.SetArgs(args)
		err := root.Execute()
		if err == nil || !strings.Contains(err.Error(), "accepts 1 arg(s), received 2") {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestSyncHelpListsFlags(t *testing.T) {
	buf := new(bytes.Buffer)
	cmd := rootCmd()
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"sync", "--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, obsolete := range []string{"manifest", "global/skills.json"} {
		if strings.Contains(got, obsolete) {
			t.Fatalf("sync help advertises an unsupported group %q:\n%s", obsolete, got)
		}
	}
	for _, name := range []string{"--remove-codex-legacy", "--profile"} {
		if !strings.Contains(got, name) {
			t.Fatalf("sync help is missing %q:\n%s", name, got)
		}
	}
}

func TestSyncRejectsExtraArgs(t *testing.T) {
	cmd := rootCmd()
	cmd.SetOut(new(bytes.Buffer))
	cmd.SetErr(new(bytes.Buffer))
	cmd.SetArgs([]string{"sync", "extra"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("sync accepted an extra argument")
	}
}

func TestInitialProjectConfigRejectsNonUTF8(t *testing.T) {
	if _, err := initialProjectConfig("project\xff", "project"); err == nil {
		t.Fatal("non-UTF-8 folder name accepted as a TOML slug")
	}
}

func TestInitUsesParsedDirectory(t *testing.T) {
	for _, dir := range []string{".", "project", "project\t", "project\r", "project\a\b\v\f\x1b\x1f\x7f", "--adopt", "--other", "-x"} {
		for _, adopt := range []bool{false, true} {
			name := dir
			if adopt {
				name += "/adopt"
			}
			t.Run(name, func(t *testing.T) {
				t.Setenv("PATH", "/usr/bin:/bin")
				parent := t.TempDir()
				t.Chdir(parent)
				target := filepath.Join(parent, dir)
				const original = "# Existing project\n"
				write(t, filepath.Join(target, "AGENTS.md"), original)
				args := []string{"init"}
				if adopt {
					args = append(args, "--adopt")
				}
				if dir != "." {
					args = append(args, "--", dir)
				}
				out, stderr := captureStd(t, func() {
					if code := run(args); code != 0 {
						t.Errorf("init exit=%d", code)
					}
				})
				text := readString(t, filepath.Join(target, ".gap", "gap.toml"))
				if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' && r != '\t' && r != '\n' || r == '\x7f' }) {
					t.Fatalf("unescaped TOML control character: %q", text)
				}
				config, err := parseTOML(text)
				if err != nil || config["slug"] != filepath.Base(target) || config["profile"] != "project" {
					t.Fatalf("wrong project initialized: %#v, %v\n%s\n%s", config, err, out, stderr)
				}
				got := readString(t, filepath.Join(target, "AGENTS.md"))
				if adopt && got != original {
					t.Fatalf("adopt changed existing policy: %q", got)
				}
				if !adopt && (!strings.HasPrefix(got, original) || !strings.Contains(got, "<!-- gap:begin -->")) {
					t.Fatalf("init omitted the policy pointer: %q", got)
				}
				if dir != "." {
					if _, err := os.Stat(filepath.Join(parent, ".gap")); !os.IsNotExist(err) {
						t.Fatalf("init wrote configuration in the parent: %v", err)
					}
				}
			})
		}
	}
}

func TestInitRejectsArguments(t *testing.T) {
	for _, args := range [][]string{{"init", "--unknown"}, {"init", "one", "two"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Chdir(t.TempDir())
			captureStd(t, func() {
				if code := run(args); code != 1 {
					t.Errorf("invalid arguments exit=%d, want 1", code)
				}
			})
			if _, err := os.Stat(".gap"); !os.IsNotExist(err) {
				t.Fatalf("invalid arguments initialized a project: %v", err)
			}
		})
	}
}
