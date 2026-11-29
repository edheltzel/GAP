package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edheltzel/gap/docs/tldr"
)

func stubTldr(t *testing.T, replies map[string]string) {
	t.Helper()
	old := tldrClient
	tldrClient = func(args ...string) (string, error) {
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
		if got := tealdeerCustomDir(tc.out); got != tc.want {
			t.Errorf("tealdeerCustomDir(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestTlrcCacheDir(t *testing.T) {
	for _, tc := range []struct{ out, want string }{
		{"Cache: /h/Library/Caches/tlrc (last update: 2 days ago)\nAutomatic updates are disabled\n", "/h/Library/Caches/tlrc"},
		{"Cache: \x1b[31m/h/.cache/tlrc\x1b[0m (last update: \x1b[1m1 hour\x1b[0m ago)\n", "/h/.cache/tlrc"},
		{"Cache: cache (last update: 1 day ago)\n", ""},
		{"Installed languages:\n", ""},
	} {
		if got := tlrcCacheDir(tc.out); got != tc.want {
			t.Errorf("tlrcCacheDir(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestTldrPagePathPrefersTealdeerThenTlrc(t *testing.T) {
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: /t/pages/ (OS convention)\n", "--info": "Cache: /c (last update: 1 day ago)\n"})
	if got := tldrPagePath(); got != "/t/pages/gap.page.md" {
		t.Fatalf("tealdeer path %q", got)
	}
	stubTldr(t, map[string]string{"--info": "Cache: /c (last update: 1 day ago)\n"})
	if got := tldrPagePath(); got != filepath.Join("/c", "pages.en", "common", "gap.md") {
		t.Fatalf("tlrc path %q", got)
	}
	stubTldr(t, nil)
	if got := tldrPagePath(); got != "" {
		t.Fatalf("no client must skip, got %q", got)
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

func TestInstallTldrFromSkipsWithoutClient(t *testing.T) {
	stubTldr(t, nil)
	out := new(bytes.Buffer)
	installTldrFrom(newReport(out), "/nonexistent/gap")
	if out.Len() != 0 {
		t.Fatalf("no tldr client must print nothing: %s", out)
	}
}
