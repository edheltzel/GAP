package main

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestQueryBackgroundReadsReply(t *testing.T) {
	for _, tc := range []struct {
		reply string
		dark  bool
	}{
		{"\x1b]11;rgb:ffff/ffff/ffff\x1b\\\x1b[?62;22c", false},
		{"\x1b]11;rgb:0000/0000/0000\x07\x1b[?62;22c", true},
	} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, tc.reply); err != nil {
			t.Fatal(err)
		}
		var sent strings.Builder
		bg := queryBackground(r, &sent, time.Second)
		r.Close()
		w.Close()
		if bg == nil {
			t.Fatalf("no color read from %q", tc.reply)
		}
		red, green, blue, _ := bg.RGBA()
		if dark := red+green+blue < 3*0x8000; dark != tc.dark {
			t.Fatalf("reply %q read as %v", tc.reply, bg)
		}
		if sent.String() != "\x1b]11;?\x07\x1b[c" {
			t.Fatalf("query = %q", sent.String())
		}
	}
}

func TestQueryBackgroundGivesUpOnASilentTerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	start := time.Now()
	if bg := queryBackground(r, io.Discard, 100*time.Millisecond); bg != nil {
		t.Fatalf("silent terminal gave %v", bg)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("query waited %s", took)
	}
}

func TestAddHelpFollowsLastValue(t *testing.T) {
	orig := os.Stdin
	for _, tc := range []struct {
		args []string
		help bool
	}{
		{[]string{"add", "-h"}, true},
		{[]string{"add", "o/r", "--help"}, true},
		{[]string{"add", "o/r", "-g", "-y", "--help=true"}, true},
		{[]string{"add", "o/r", "--help", "--help=false"}, false},
		{[]string{"add", "o/r", "-gh"}, true},
		{[]string{"add", "o/r", "--", "-h"}, false},
		{[]string{"add", "o/r", "-g", "-y", "--help==false"}, false},
		{[]string{"add", "o/r", "--help", "--help=flase"}, false},
		{[]string{"add", "o/r", "--agent", "--help"}, true},
		{[]string{"add", "o/r", "--agent", "--", "--help"}, false},
		{[]string{"add", "o/r", "-g", "-y", "-h=false"}, false},
		{[]string{"add", "o/r", "-g-l", "--help=true"}, false},
		{[]string{"add", "o/r", "--list", "--h"}, false},
	} {
		if got := addWantsHelp(tc.args[1:]); got != tc.help {
			t.Errorf("addWantsHelp(%q) = %t, want %t", tc.args[1:], got, tc.help)
		}
		if !tc.help {
			continue
		}
		var helpIn *os.File
		root := rootCmd()
		root.SetHelpFunc(func(*cobra.Command, []string) { helpIn = os.Stdin })
		root.SetArgs(tc.args)
		if err := withoutHelpQuery(root, tc.args, root.Execute); err != nil {
			t.Fatalf("%q: %v", tc.args, err)
		}
		if helpIn == nil || helpIn == orig || os.Stdin != orig {
			t.Errorf("%q: help must render with stdin off the terminal, then restore it", tc.args)
		}
	}
}

func TestParseAddArgsRejectsBadHelpAndMissingValues(t *testing.T) {
	for args, want := range map[string]string{
		"o/r -g -y --help==false":   "--help takes true or false",
		"o/r --help=flase":          "--help takes true or false",
		"o/r --agent -- --help":     "--agent requires",
		"o/r --agent --help":        "--agent requires",
		"o/r -g -y --help=false -a": "-a requires",
	} {
		if _, err := parseAddArgs(strings.Fields(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseAddArgs(%q) = %v, want %q", args, err, want)
		}
	}
	opts, err := parseAddArgs(strings.Fields("o/r -g -y --help=false -a codex"))
	if err != nil || opts.Source != "o/r" || !opts.Global || !opts.Yes || len(opts.Agents) != 1 {
		t.Fatalf("valid --help=false: %+v %v", opts, err)
	}
}

func TestHelpFlagFreesStdinOnlyForHelp(t *testing.T) {
	orig := os.Stdin
	for _, tc := range []struct {
		args []string
		help bool
	}{
		{[]string{"run", "--help"}, true},
		{[]string{"run", "-h"}, true},
		{[]string{"run", "--help=true"}, true},
		{[]string{"help", "run"}, true},
		{[]string{"--help"}, true},
		{[]string{"run", "--help", "--help=false"}, false},
		{[]string{"run"}, false},
		{[]string{"run", "--", "-h"}, false},
	} {
		var ran, helped bool
		var runIn, helpIn *os.File
		root := &cobra.Command{Use: "gap"}
		root.SetHelpFunc(func(*cobra.Command, []string) { helped, helpIn = true, os.Stdin })
		root.AddCommand(&cobra.Command{Use: "run", Run: func(*cobra.Command, []string) { ran, runIn = true, os.Stdin }})
		root.SetArgs(tc.args)
		if err := withoutHelpQuery(root, tc.args, root.Execute); err != nil {
			t.Fatalf("%q: %v", tc.args, err)
		}
		if os.Stdin != orig {
			t.Fatalf("%q: stdin not restored", tc.args)
		}
		if helped != tc.help || ran == tc.help {
			t.Fatalf("%q: help=%t ran=%t, want help=%t", tc.args, helped, ran, tc.help)
		}
		if helped && helpIn == orig {
			t.Errorf("%q: help rendered with the terminal on stdin", tc.args)
		}
		if ran && runIn != orig {
			t.Errorf("%q: command ran without the original stdin", tc.args)
		}
	}
}

func TestLeadingHelpKeepsCommandSelection(t *testing.T) {
	orig := os.Stdin
	for _, args := range [][]string{{"--help", "status"}, {"status", "--help"}, {"help", "status"}, {"-h", "status"}, {"--help"}} {
		target := func(wrap bool) (string, *os.File) {
			var path string
			var in *os.File
			root := rootCmd()
			root.SetHelpFunc(func(c *cobra.Command, _ []string) { path, in = c.CommandPath(), os.Stdin })
			root.SetArgs(args)
			run := root.Execute
			if wrap {
				run = func() error { return withoutHelpQuery(root, args, root.Execute) }
			}
			if err := run(); err != nil {
				t.Fatalf("%q: %v", args, err)
			}
			return path, in
		}
		want, _ := target(false)
		got, in := target(true)
		if got != want || got == "" {
			t.Errorf("%q: help for %q, cobra alone shows %q", args, got, want)
		}
		if in == orig || os.Stdin != orig {
			t.Errorf("%q: help must render with stdin off the terminal, then restore it", args)
		}
	}
}
