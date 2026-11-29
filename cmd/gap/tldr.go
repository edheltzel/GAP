package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/edheltzel/gap/docs/tldr"
	"github.com/spf13/cobra"
)

var tldrClient = func(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tldr", args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}

func tldrCmd() *cobra.Command {
	var install bool
	cmd := &cobra.Command{
		Use:          "tldr",
		Short:        "Print the gap tldr page, or install it for your tldr client",
		Hidden:       true,
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !install {
				_, err := fmt.Fprint(cmd.OutOrStdout(), tldr.Page)
				return err
			}
			path, err := installTldr([]byte(tldr.Page))
			if err != nil {
				return err
			}
			if path == "" {
				fmt.Fprintln(cmd.ErrOrStderr(), "no tealdeer or tlrc tldr client found; tldr page not installed")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Installed the tldr page %s: tldr gap\n", tildePath(path))
			return nil
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "write the page where tealdeer or tlrc reads custom pages")
	return cmd
}

func installTldr(page []byte) (string, error) {
	path := tldrPagePath()
	if path == "" {
		return "", nil
	}
	return path, publishReadable(path, page)
}

func tldrPagePath() string {
	if out, err := tldrClient("--show-paths"); err == nil {
		if dir := tealdeerCustomDir(out); dir != "" {
			return filepath.Join(dir, "gap.page.md")
		}
	}
	if out, err := tldrClient("--info"); err == nil {
		if dir := tlrcCacheDir(out); dir != "" {
			return filepath.Join(dir, "pages.en", "common", "gap.md")
		}
	}
	return ""
}

func tealdeerCustomDir(out string) string {
	for line := range strings.Lines(ansi.Strip(out)) {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "Custom pages dir:")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if i := strings.LastIndex(v, " ("); i > 0 && strings.HasSuffix(v, ")") {
			v = strings.TrimSpace(v[:i])
		}
		if filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
	}
	return ""
}

func tlrcCacheDir(out string) string {
	for line := range strings.Lines(ansi.Strip(out)) {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "Cache: ")
		if !ok {
			continue
		}
		if i := strings.LastIndex(v, " (last update:"); i > 0 {
			v = v[:i]
		}
		if v = strings.TrimSpace(v); filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
	}
	return ""
}

func installTldrFrom(out *report, exe string) {
	path := tldrPagePath()
	if path == "" {
		return
	}
	var page bytes.Buffer
	cmd := exec.Command(exe, "tldr")
	cmd.Stdout = &page
	err := cmd.Run()
	if err == nil {
		err = publishReadable(path, page.Bytes())
	}
	if err != nil {
		out.done(false, fmt.Sprintf("tldr page %s not installed: %v", tildePath(path), err))
	}
}
