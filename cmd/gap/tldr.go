package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
			path, kept, err := installTldr([]byte(tldr.Page))
			if err != nil {
				return err
			}
			if path == "" {
				fmt.Fprintln(cmd.ErrOrStderr(), "no tealdeer or tlrc tldr client found; tldr page not installed")
				return nil
			}
			if kept {
				fmt.Fprintln(cmd.OutOrStdout(), tldrKeptNote(path))
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Installed the tldr page %s: tldr gap\n", tildePath(path))
			return nil
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "write the page where tealdeer or tlrc reads custom pages")
	return cmd
}

func installTldr(page []byte) (path string, kept bool, err error) {
	if path = tldrPagePath(); path == "" {
		return "", false, nil
	}
	kept, err = placeTldr(path, page)
	return path, kept, err
}

func tldrKeptNote(path string) string {
	return fmt.Sprintf("tldr page %s could not be verified as written by gap; kept it. Remove it, then run gap tldr --install to replace it.", tildePath(path))
}

func tldrLedgerPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gap", "tldr.json"), nil
}

func pageHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func placeTldr(path string, page []byte) (kept bool, err error) {
	notInstalled := func(err error) (bool, error) {
		return false, fmt.Errorf("tldr page %s not installed: %w", tildePath(path), err)
	}
	ledgerPath, err := tldrLedgerPath()
	if err != nil {
		return notInstalled(err)
	}
	unlock, err := lockPath(ledgerPath + ".lock")
	if err != nil {
		return notInstalled(err)
	}
	defer unlock()
	ledger := map[string]string{}
	if b, err := os.ReadFile(ledgerPath); err == nil {
		var recorded map[string]string
		if json.Unmarshal(b, &recorded) == nil && recorded != nil {
			ledger = recorded
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return notInstalled(err)
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return true, nil
		}
		cur, err := os.ReadFile(path)
		if err != nil || ledger[path] != pageHash(cur) {
			return true, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err := publishReadable(path, page); err != nil {
		return notInstalled(err)
	}
	ledger[path] = pageHash(page)
	b, err := json.MarshalIndent(ledger, "", "  ")
	if err == nil {
		err = writeAtomic(ledgerPath, string(b)+"\n")
	}
	if err != nil {
		return false, fmt.Errorf("tldr page %s is installed, but gap could not record it in %s, so a later run may keep it as a foreign page: %w", tildePath(path), tildePath(ledgerPath), err)
	}
	return false, nil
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
	kept := false
	err := cmd.Run()
	if err != nil {
		err = fmt.Errorf("tldr page %s not installed: %w", tildePath(path), err)
	} else {
		kept, err = placeTldr(path, page.Bytes())
	}
	if err != nil {
		out.done(false, err.Error())
	} else if kept {
		out.println(tldrKeptNote(path))
	}
}
