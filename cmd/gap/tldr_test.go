package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edheltzel/gap/docs/tldr"
)

func stubTldr(t *testing.T, replies map[string]string) {
	t.Helper()
	old := tldrClient
	tldrClient = func(args ...string) (string, error) {
		if replies == nil {
			return "", exec.ErrNotFound
		}
		out, ok := replies[strings.Join(args, " ")]
		if !ok {
			return "", errors.New("exit status 2")
		}
		return out, nil
	}
	t.Cleanup(func() { tldrClient = old })
}

func TestTealdeerCustomDir(t *testing.T) {
	for _, tc := range []struct{ out, want string }{
		{"Config dir:       /h/.config/tealdeer/ (OS convention)\nCustom pages dir: /h/.local/share/tealdeer/pages/ (OS convention)\n", "/h/.local/share/tealdeer/pages"},
		{"Custom pages dir: /h/my pages (x)/ (config file)\n", "/h/my pages (x)"},
		{"\x1b[1mCustom pages dir:\x1b[0m /h/pages\n", "/h/pages"},
		{"Custom pages dir: [None]\n", ""},
		{"Custom pages dir: relative/pages\n", ""},
		{"Cache dir: /h/.cache/tealdeer\n", ""},
		{"", ""},
	} {
		if got := tealdeerDir(tc.out, "Custom pages dir:"); got != tc.want {
			t.Errorf("tealdeerDir(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestTealdeerSuffix(t *testing.T) {
	for _, tc := range []struct{ out, want string }{
		{"tealdeer 1.6.1\n", ".page"},
		{"tealdeer v1.5.0", ".page"},
		{"tealdeer 0.9.0", ".page"},
		{"tealdeer 1.7.0\n", ".page.md"},
		{"tealdeer 1.9.1\n", ".page.md"},
		{"tealdeer 2.0.0", ".page.md"},
		{"\x1b[1mtealdeer 1.6.1\x1b[0m\n", ".page"},
		{"tealdeer dev", ".page.md"},
		{"", ".page.md"},
	} {
		if got := tealdeerSuffix(tc.out); got != tc.want {
			t.Errorf("tealdeerSuffix(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestTldrPagePath(t *testing.T) {
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: /t/pages/ (OS convention)\n"})
	if got, err := tldrPagePath(); err != nil || got.path != "/t/pages/gap.page.md" || got.noCache {
		t.Fatalf("tealdeer target %+v %v", got, err)
	}
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: /t/pages/\n", "--version": "tealdeer 1.6.1\n"})
	if got, err := tldrPagePath(); err != nil || got.path != "/t/pages/gap.page" {
		t.Fatalf("tealdeer 1.6 target %+v %v", got, err)
	}
	stubTldr(t, map[string]string{"--info": "Cache: /c (last update: 1 day ago)\n"})
	if got, err := tldrPagePath(); !errors.Is(err, errNoTealdeer) || got.path != "" {
		t.Fatalf("another client must not be written to: %+v %v", got, err)
	}
	stubTldr(t, nil)
	if got, err := tldrPagePath(); err != nil || got.path != "" {
		t.Fatalf("no client must skip, got %+v %v", got, err)
	}
}

func TestTldrInstallOtherClient(t *testing.T) {
	stubTldr(t, map[string]string{"--info": "Cache: /c (last update: 1 day ago)\n"})
	out, err := runGap(t, "tldr", "--install")
	if err != nil || strings.Count(out, "\n") != 1 || !strings.Contains(out, "tldr gap needs tealdeer") {
		t.Fatalf("another client must get one line: %v\n%s", err, out)
	}
	buf := new(bytes.Buffer)
	installTldrFrom(newReport(buf), "/nonexistent/gap")
	if !strings.Contains(buf.String(), "tldr gap needs tealdeer") {
		t.Fatalf("self-update must say tldr gap needs tealdeer: %s", buf)
	}
}

func TestTldrInstallMissingCache(t *testing.T) {
	dir := t.TempDir()
	stubTldr(t, map[string]string{"--show-paths": "Cache dir:        " + filepath.Join(dir, "cache") + " (OS convention)\nCustom pages dir: " + dir + " (env variable)\n"})
	out, err := runGap(t, "tldr", "--install")
	if err != nil || !strings.Contains(out, "run tldr --update once, then tldr gap") || strings.Contains(out, ": tldr gap") || readString(t, filepath.Join(dir, "gap.page.md")) != tldr.Page {
		t.Fatalf("a fresh tealdeer must get the update hint: %v\n%s", err, out)
	}
	if err := os.Mkdir(filepath.Join(dir, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runGap(t, "tldr", "--install"); err != nil || strings.Contains(out, "tldr --update") {
		t.Fatalf("a filled cache needs no hint: %v\n%s", err, out)
	}
	stubTldr(t, map[string]string{"--show-paths": "Cache dir:        " + filepath.Join(dir, "cache") + " (OS convention)\nPages dir:        " + filepath.Join(dir, "cache", "tldr-pages") + "/\nCustom pages dir: " + dir + " (env variable)\n"})
	if out, err := runGap(t, "tldr", "--install"); err != nil || !strings.Contains(out, tldrNoCacheHint) {
		t.Fatalf("a cache dir without its pages dir must still get the update hint: %v\n%s", err, out)
	}
	if err := os.Mkdir(filepath.Join(dir, "cache", "tldr-pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runGap(t, "tldr", "--install"); err != nil || strings.Contains(out, "tldr --update") {
		t.Fatalf("a filled pages dir needs no hint: %v\n%s", err, out)
	}
	if err := os.RemoveAll(filepath.Join(dir, "cache")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "gap.page.md"), "# my gap notes\n")
	if out, err := runGap(t, "tldr", "--install"); err != nil || !strings.Contains(out, "kept it") || !strings.Contains(out, "\n"+tldrNoCacheHint+"\n") {
		t.Fatalf("a kept page must still get the update hint: %v\n%s", err, out)
	}
}

func TestTldrSlowClientIsNotCalledOther(t *testing.T) {
	old := tldrClient
	tldrClient = func(args ...string) (string, error) {
		return "", fmt.Errorf("tldr %s did not answer within 2 s: %w", strings.Join(args, " "), context.DeadlineExceeded)
	}
	t.Cleanup(func() { tldrClient = old })
	if _, err := tldrPagePath(); errors.Is(err, errNoTealdeer) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a slow client must be reported as slow: %v", err)
	}
	exitCode = 0
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	cmd := rootCmd()
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs([]string{"tldr", "--install"})
	if err := cmd.Execute(); err != nil || exitCode != 1 || !strings.Contains(stdout.String(), "did not answer within 2 s") {
		t.Fatalf("a slow client must print on stdout and exit 1: %v exit %d\nstdout: %s\nstderr: %s", err, exitCode, stdout, stderr)
	}
	exitCode = 0
	tldrClient = func(args ...string) (string, error) {
		if args[0] == "--show-paths" {
			return "Custom pages dir: /t/pages\n", nil
		}
		return "", fmt.Errorf("tldr --version did not answer within 2 s: %w", context.DeadlineExceeded)
	}
	if got, err := tldrPagePath(); !errors.Is(err, context.DeadlineExceeded) || got.path != "" {
		t.Fatalf("a slow --version must not guess the suffix: %+v %v", got, err)
	}
}

func TestTldrInstallCommand(t *testing.T) {
	dir := t.TempDir()
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + " (env variable)\n"})
	out, err := runGap(t, "tldr", "--install")
	if err != nil || !strings.Contains(out, "Installed the tldr page") || readString(t, filepath.Join(dir, "gap.page.md")) != tldr.Page {
		t.Fatalf("gap tldr --install: %v\n%s", err, out)
	}
	stubTldr(t, nil)
	if out, err := runGap(t, "tldr", "--install"); err != nil || strings.Contains(out, "Installed") {
		t.Fatalf("no client must skip quietly: %v\n%s", err, out)
	}
}

func TestTldrPrintsEmbeddedPage(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "tldr", "gap.md"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := runGap(t, "tldr")
	if err != nil || out != string(src) {
		t.Fatalf("gap tldr must print docs/tldr/gap.md: %v\n%s", err, out)
	}
}

func TestTldrInstallKeepsForeignPage(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "gap.page.md")
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + " (env variable)\n"})
	if _, kept, err := installTldr([]byte("# gap v1\n")); err != nil || kept || readString(t, page) != "# gap v1\n" {
		t.Fatalf("a missing page must be written: kept=%v %v", kept, err)
	}
	if _, kept, err := installTldr([]byte("# gap v2\n")); err != nil || kept || readString(t, page) != "# gap v2\n" {
		t.Fatalf("a page gap wrote must be refreshed: kept=%v %v", kept, err)
	}
	write(t, page, "# my gap notes\n")
	out, err := runGap(t, "tldr", "--install")
	if err != nil || readString(t, page) != "# my gap notes\n" || !strings.Contains(out, "could not be verified as written by gap; kept it") {
		t.Fatalf("a hand-edited page must stay: %v %q\n%s", err, readString(t, page), out)
	}
}

func TestTldrUnrecordedPageSaysInstalled(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	page := filepath.Join(dir, "gap.page.md")
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + " (env variable)\n"})
	state := filepath.Join(home, ".gap")
	write(t, filepath.Join(state, "tldr.json.lock"), "")
	if err := os.Chmod(state, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(state, 0o755) })
	_, _, err := installTldr([]byte("# gap v1\n"))
	if err == nil || !strings.Contains(err.Error(), "is installed, but gap could not record it") || !strings.Contains(err.Error(), "may keep it as a foreign page") || readString(t, page) != "# gap v1\n" {
		t.Fatalf("an unrecorded page must be reported as installed: %v", err)
	}
}

func TestInstallTldrFromSkipsWithoutClient(t *testing.T) {
	stubTldr(t, nil)
	out := new(bytes.Buffer)
	installTldrFrom(newReport(out), "/nonexistent/gap")
	if out.Len() != 0 {
		t.Fatalf("no tldr client must print nothing: %s", out)
	}
}
