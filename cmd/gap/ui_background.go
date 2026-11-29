package main

import (
	"image/color"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/spf13/cobra"
)

const backgroundQueryTimeout = 300 * time.Millisecond

func backgroundIsDark(in, out *os.File, timeout time.Duration) bool {
	if !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return true
	}
	state, err := term.MakeRaw(in.Fd())
	if err != nil {
		return true
	}
	defer term.Restore(in.Fd(), state)
	bg := queryBackground(in, out, timeout)
	if bg == nil {
		return true
	}
	c, ok := colorful.MakeColor(bg)
	if !ok {
		return true
	}
	l, _, _ := c.Lab()
	return l < 0.5
}

func withoutHelpQuery(root *cobra.Command, args []string, fn func() error) error {
	cmd, rest, err := root.Find(args)
	switch {
	case len(args) > 0 && args[0] == "help":
		quietHelp(true)
	case err != nil:
	case cmd.DisableFlagParsing:
		quietHelp(addWantsHelp(rest))
	case cmd.HasSubCommands():
		probe := &cobra.Command{}
		addHelpFlag(probe)
		probe.Flags().ParseErrorsWhitelist.UnknownFlags = true
		_ = probe.Flags().Parse(args)
	default:
		addHelpFlag(cmd)
	}
	defer quietHelp(false)
	return fn()
}

func addHelpFlag(cmd *cobra.Command) {
	if cmd.Flags().Lookup("help") == nil {
		cmd.Flags().VarPF(new(helpFlag), "help", "h", "help for "+cmd.DisplayName()).NoOptDefVal = "true"
		_ = cmd.Flags().SetAnnotation("help", cobra.FlagSetByCobraAnnotation, []string{"true"})
	}
}

type helpFlag bool

func (h *helpFlag) String() string { return strconv.FormatBool(bool(*h)) }

func (h *helpFlag) Type() string { return "bool" }

func (h *helpFlag) Set(s string) error {
	v, err := strconv.ParseBool(s)
	if err != nil {
		return err
	}
	*h = helpFlag(v)
	quietHelp(v)
	return nil
}

var helpStdin *os.File

func quietHelp(on bool) {
	switch {
	case on && helpStdin == nil:
		terminalIsDark()
		null, err := os.Open(os.DevNull)
		if err != nil {
			return
		}
		helpStdin, os.Stdin = os.Stdin, null
	case !on && helpStdin != nil:
		os.Stdin.Close()
		os.Stdin, helpStdin = helpStdin, nil
	}
}

func queryBackground(in io.Reader, out io.Writer, timeout time.Duration) color.Color {
	rd, err := uv.NewCancelReader(in)
	if err != nil {
		return nil
	}
	defer rd.Close()
	timer := time.AfterFunc(timeout, func() { rd.Cancel() })
	defer timer.Stop()
	if _, err := io.WriteString(out, ansi.RequestBackgroundColor+ansi.RequestPrimaryDeviceAttributes); err != nil {
		return nil
	}
	pa := ansi.GetParser()
	defer ansi.PutParser(pa)
	var bg color.Color
	var acc []byte
	var buf [256]byte
	var state byte
	for {
		n, err := rd.Read(buf[:])
		if err != nil {
			return bg
		}
		for p := buf[:n]; len(p) > 0; {
			seq, _, read, next := ansi.DecodeSequence(p, state, pa)
			acc = append(acc, seq...)
			if next == ansi.NormalState {
				switch {
				case ansi.HasOscPrefix(acc) && pa.Command() == 11:
					if _, spec, ok := strings.Cut(string(pa.Data()), ";"); ok {
						bg = ansi.XParseColor(spec)
					}
				case ansi.HasCsiPrefix(acc) && pa.Command() == ansi.Command('?', 0, 'c'):
					return bg
				}
				acc = acc[:0]
			}
			state = next
			p = p[read:]
		}
	}
}
