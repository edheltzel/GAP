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
	"strconv"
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
	if ctx.Err() != nil {
		return "", fmt.Errorf("tldr page not installed: tldr %s did not answer within 2 s: %w", strings.Join(args, " "), ctx.Err())
	}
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
			target, kept, err := installTldr([]byte(tldr.Page))
			if errors.Is(err, errNoTealdeer) {
				fmt.Fprintln(cmd.OutOrStdout(), err)
				return nil
			}
			if errors.Is(err, context.DeadlineExceeded) {
				fmt.Fprintln(cmd.OutOrStdout(), err)
				return finish(errSkipped)
			}
			if err != nil {
				return err
			}
			if target.path == "" {
				fmt.Fprintln(cmd.ErrOrStderr(), "no tldr client found; tldr page not installed")
				return nil
			}
			if kept {
				fmt.Fprintln(cmd.OutOrStdout(), tldrKeptNote(target.path))
				if target.noCache {
					fmt.Fprintln(cmd.OutOrStdout(), tldrNoCacheHint)
				}
				return nil
			}
			if target.noCache {
				fmt.Fprintln(cmd.OutOrStdout(), tldrNoCacheNote(target.path))
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Installed the tldr page %s: tldr gap\n", tildePath(target.path))
			return nil
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "write the page where tealdeer reads custom pages")
	return cmd
}

var errNoTealdeer = errors.New("tldr page not installed: tldr gap needs tealdeer until the page is in tldr-pages; read it with gap tldr")

type tldrTarget struct {
	path    string
	noCache bool
}

func installTldr(page []byte) (target tldrTarget, kept bool, err error) {
	if target, err = tldrPagePath(); err != nil || target.path == "" {
		return target, false, err
	}
	kept, err = placeTldr(target.path, page)
	return target, kept, err
}

const tldrNoCacheHint = "tealdeer has no page cache yet: run tldr --update once, then tldr gap"

func tldrNoCacheNote(path string) string {
	return fmt.Sprintf("Installed the tldr page %s. %s", tildePath(path), tldrNoCacheHint)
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

func tldrPagePath() (tldrTarget, error) {
	out, err := tldrClient("--show-paths")
	if errors.Is(err, exec.ErrNotFound) {
		return tldrTarget{}, nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return tldrTarget{}, err
	}
	dir := ""
	if err == nil {
		dir = tealdeerDir(out, "Custom pages dir:")
	}
	if dir == "" {
		return tldrTarget{}, errNoTealdeer
	}
	version, err := tldrClient("--version")
	if errors.Is(err, context.DeadlineExceeded) {
		return tldrTarget{}, err
	}
	target := tldrTarget{path: filepath.Join(dir, "gap"+tealdeerSuffix(version))}
	cache := tealdeerDir(out, "Pages dir:")
	if cache == "" {
		cache = tealdeerDir(out, "Cache dir:")
	}
	if cache != "" {
		if _, err := os.Stat(cache); errors.Is(err, os.ErrNotExist) {
			target.noCache = true
		}
	}
	return target, nil
}

func tealdeerSuffix(version string) string {
	line, _, _ := strings.Cut(ansi.Strip(version), "\n")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ".page.md"
	}
	parts := strings.Split(strings.TrimPrefix(fields[len(fields)-1], "v"), ".")
	if len(parts) < 2 {
		return ".page.md"
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return ".page.md"
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return ".page.md"
	}
	if major < 1 || major == 1 && minor < 7 {
		return ".page"
	}
	return ".page.md"
}

func tealdeerDir(out, label string) string {
	for line := range strings.Lines(ansi.Strip(out)) {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), label)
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

func installTldrFrom(out *report, exe string) {
	target, err := tldrPagePath()
	if err != nil {
		out.println(err.Error())
		return
	}
	path := target.path
	if path == "" {
		return
	}
	var page bytes.Buffer
	cmd := exec.Command(exe, "tldr")
	cmd.Stdout = &page
	kept := false
	err = cmd.Run()
	if err != nil {
		err = fmt.Errorf("tldr page %s not installed: %w", tildePath(path), err)
	} else {
		kept, err = placeTldr(path, page.Bytes())
	}
	if err != nil {
		out.done(false, err.Error())
	} else if kept {
		out.println(tldrKeptNote(path))
		if target.noCache {
			out.println(tldrNoCacheHint)
		}
	} else if target.noCache {
		out.println(tldrNoCacheNote(path))
	}
}
