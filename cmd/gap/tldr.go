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
	"slices"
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
	return fmt.Sprintf("tldr page %s was not written by gap; kept it. Remove it, then run gap tldr --install to replace it.", tildePath(path))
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

func readTldrLedger(path string) (map[string][]string, error) {
	ledger := map[string][]string{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ledger, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &ledger); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if ledger == nil {
		ledger = map[string][]string{}
	}
	return ledger, nil
}

func writeTldrLedger(path string, ledger map[string][]string) error {
	b, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, string(b)+"\n")
}

func placeTldr(path string, page []byte) (kept bool, err error) {
	ledgerPath, err := tldrLedgerPath()
	if err != nil {
		return false, err
	}
	unlock, err := lockPath(ledgerPath + ".lock")
	if err != nil {
		return false, err
	}
	defer unlock()
	ledger, err := readTldrLedger(ledgerPath)
	if err != nil {
		return false, err
	}
	known := ledger[path]
	if _, err := os.Lstat(path); err == nil {
		if !ownedTldr(path, known) {
			return true, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	want := pageHash(page)
	if !slices.Contains(known, want) {
		ledger[path] = append(slices.Clone(known), want)
		if err := writeTldrLedger(ledgerPath, ledger); err != nil {
			return false, err
		}
	}
	if kept, err = swapTldr(path, page, known); err != nil {
		return false, err
	}
	if kept {
		ledger[path] = known
	} else {
		ledger[path] = []string{want}
	}
	if len(ledger[path]) == 0 {
		delete(ledger, path)
	}
	return kept, writeTldrLedger(ledgerPath, ledger)
}

func ownedTldr(path string, known []string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	b, err := os.ReadFile(path)
	return err == nil && slices.Contains(known, pageHash(b))
}

func swapTldr(path string, page []byte, known []string) (kept bool, err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".old-")
	if err != nil {
		return false, err
	}
	old := f.Name()
	f.Close()
	keepOld := false
	defer func() {
		if !keepOld {
			os.Remove(old)
		}
	}()
	moved := true
	if err := os.Rename(path, old); errors.Is(err, os.ErrNotExist) {
		moved = false
	} else if err != nil {
		return false, err
	}
	if moved && !ownedTldr(old, known) {
		if err := restoreDisplaced(old, path); err != nil {
			keepOld = true
			return false, fmt.Errorf("%s changed while gap installed its tldr page; the earlier page is at %s: %w", path, old, err)
		}
		return true, nil
	}
	err = createExclusive(path, page)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, os.ErrExist):
		return true, nil
	case moved:
		if rerr := restoreDisplaced(old, path); rerr != nil {
			keepOld = true
			return false, fmt.Errorf("%w; the earlier page is at %s", err, old)
		}
	}
	return false, err
}

func restoreDisplaced(old, path string) error {
	info, err := os.Lstat(old)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(old)
		if err != nil {
			return err
		}
		return os.Symlink(target, path)
	}
	if err := os.Link(old, path); err == nil || errors.Is(err, os.ErrExist) {
		return err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return os.ErrExist
	}
	return os.Rename(old, path)
}

func createExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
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
	kept := false
	if err == nil {
		kept, err = placeTldr(path, page.Bytes())
	}
	if err != nil {
		out.done(false, fmt.Sprintf("tldr page %s not installed: %v", tildePath(path), err))
	} else if kept {
		out.println(tldrKeptNote(path))
	}
}
