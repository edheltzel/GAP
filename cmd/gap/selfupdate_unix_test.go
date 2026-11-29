//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func fakeGap(t *testing.T, script string) (exe, page string) {
	t.Helper()
	root := t.TempDir()
	exe = filepath.Join(root, "bin", "gap")
	write(t, exe, script)
	if err := os.Chmod(exe, 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, filepath.Join(root, "share", "man", "man1", "gap.1")
}

func withUmask(mask int, f func()) {
	old := syscall.Umask(mask)
	defer syscall.Umask(old)
	f()
}

func TestInstallManualCreatesMissingPage(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	withUmask(0o077, func() { installManual(newReport(new(bytes.Buffer)), exe) })
	info, err := os.Stat(page)
	text, _ := os.ReadFile(page)
	if err != nil || info.Mode().Perm() != 0o644 || string(text) != ".TH GAP 1\n" {
		t.Fatalf("missing manual must be installed world readable: %v %v %q", err, info, text)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(page), ".gap.1.*")); len(left) != 0 {
		t.Fatalf("staging files left behind: %v", left)
	}
}

func TestInstallManualReplacesAtomically(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	write(t, page, "old\n")
	before, err := os.Stat(page)
	if err != nil {
		t.Fatal(err)
	}
	withUmask(0o077, func() { installManual(newReport(new(bytes.Buffer)), exe) })
	after, err := os.Stat(page)
	if err != nil || os.SameFile(before, after) || after.Mode().Perm() != 0o644 || readString(t, page) != ".TH GAP 1\n" {
		t.Fatalf("manual must be renamed into place, not rewritten: %v same=%v %v", err, os.SameFile(before, after), after)
	}
}

func TestInstallManualFailureKeepsOldPage(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\nexit 3\n")
	write(t, page, "old\n")
	out := new(bytes.Buffer)
	installManual(newReport(out), exe)
	if readString(t, page) != "old\n" || !strings.Contains(out.String(), "not installed") {
		t.Fatalf("a failed gap man must keep the old page and say so: %q\n%s", readString(t, page), out)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(page), ".gap.1.*")); len(left) != 0 {
		t.Fatalf("staging files left behind: %v", left)
	}
}

func TestInstallManualFailureCreatesNothing(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\nexit 3\n")
	installManual(newReport(new(bytes.Buffer)), exe)
	if _, err := os.Stat(filepath.Dir(page)); !os.IsNotExist(err) {
		t.Fatalf("a failed gap man must not create %s: %v", filepath.Dir(page), err)
	}
}

func TestManInstallWritesBesideBinary(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	old := selfPath
	selfPath = func() (string, error) { return exe, nil }
	t.Cleanup(func() { selfPath = old })
	out, err := runGap(t, "man", "--install")
	if err != nil || !strings.Contains(out, "Installed the manual") || readString(t, page) != ".TH GAP 1\n" {
		t.Fatalf("gap man --install: %v\n%s", err, out)
	}
}

func TestInstallTldrFromKeepsForeignPage(t *testing.T) {
	exe, _ := fakeGap(t, "#!/bin/sh\necho '# gap new'\n")
	dir := t.TempDir()
	page := filepath.Join(dir, "gap.page.md")
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + " (env variable)\n"})
	write(t, page, "# my gap notes\n")
	out := new(bytes.Buffer)
	installTldrFrom(newReport(out), exe)
	if readString(t, page) != "# my gap notes\n" || !strings.Contains(out.String(), "kept it") {
		t.Fatalf("self-update must keep a hand-edited page and say so: %q\n%s", readString(t, page), out)
	}
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	installTldrFrom(newReport(out), exe)
	if readString(t, page) != "# gap new\n" {
		t.Fatalf("a removed page must be written again: %q\n%s", readString(t, page), out)
	}
}

func TestPlaceTldrKeepsUntrackedPaths(t *testing.T) {
	dir := t.TempDir()
	same := filepath.Join(dir, "same.md")
	write(t, same, "# gap\n")
	mine := filepath.Join(dir, "mine.md")
	write(t, mine, "# gap\n")
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(mine, link); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "dangling.md")
	if err := os.Symlink(filepath.Join(dir, "gone.md"), dangling); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{same, link, dangling} {
		before, _ := os.Readlink(path)
		if kept, err := placeTldr(path, []byte("# gap\n")); err != nil || !kept {
			t.Fatalf("%s must be kept: kept=%v %v", path, kept, err)
		}
		if after, _ := os.Readlink(path); after != before {
			t.Fatalf("%s changed from %q to %q", path, before, after)
		}
	}
	if readString(t, same) != "# gap\n" {
		t.Fatalf("untracked page rewritten: %q", readString(t, same))
	}
}

func TestSwapTldrRestoresPageChangedAfterCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gap.page.md")
	write(t, path, "# edited meanwhile\n")
	kept, err := swapTldr(path, []byte("# gap\n"), []string{pageHash([]byte("# gap old\n"))}, true)
	if err != nil || !kept || readString(t, path) != "# edited meanwhile\n" {
		t.Fatalf("an edit after the ownership check must survive: kept=%v %v %q", kept, err, readString(t, path))
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".gap.page.md.*")); len(left) != 0 {
		t.Fatalf("staging files left behind: %v", left)
	}
}

func saveTldrLedger(t *testing.T) string {
	t.Helper()
	ledger, err := tldrLedgerPath()
	if err != nil {
		t.Fatal(err)
	}
	old, readErr := os.ReadFile(ledger)
	t.Cleanup(func() {
		if readErr == nil {
			os.WriteFile(ledger, old, 0o644)
		} else {
			os.Remove(ledger)
		}
	})
	return ledger
}

func TestPlaceTldrReadsOlderLedgers(t *testing.T) {
	ledger := saveTldrLedger(t)
	write(t, ledger, "null\n")
	path := filepath.Join(t.TempDir(), "gap.page.md")
	if kept, err := placeTldr(path, []byte("# gap\n")); err != nil || kept || readString(t, path) != "# gap\n" {
		t.Fatalf("a null ledger must still record a new page: kept=%v %v", kept, err)
	}
	b, err := json.Marshal(map[string]string{path: pageHash([]byte("# gap\n"))})
	if err != nil {
		t.Fatal(err)
	}
	write(t, ledger, string(b))
	if kept, err := placeTldr(path, []byte("# gap v2\n")); err != nil || kept || readString(t, path) != "# gap v2\n" {
		t.Fatalf("a single-hash ledger must still refresh gap's page: kept=%v %v", kept, err)
	}
}

func TestPlaceTldrFailureDropsPendingHash(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "gap.page.md")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if _, err := placeTldr(path, []byte("# gap\n")); err == nil {
		t.Fatal("a read-only pages folder must fail the install")
	}
	ledger, err := tldrLedgerPath()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := readTldrLedger(ledger); err != nil || got[path] != nil {
		t.Fatalf("a failed install must not record the page: %v %v", got[path], err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, path, "# gap\n")
	if kept, err := placeTldr(path, []byte("# gap v2\n")); err != nil || !kept {
		t.Fatalf("a page the user saved after a failed install must stay: kept=%v %v", kept, err)
	}
}

func TestPlaceTldrLedgerFailureKeepsPage(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	path := filepath.Join(t.TempDir(), "gap.page.md")
	if kept, err := placeTldr(path, []byte("# gap v1\n")); err != nil || kept {
		t.Fatalf("first install: kept=%v %v", kept, err)
	}
	ledger, err := tldrLedgerPath()
	if err != nil {
		t.Fatal(err)
	}
	gapDir := filepath.Dir(ledger)
	if err := os.Chmod(gapDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(gapDir, 0o755) })
	if _, err := placeTldr(path, []byte("# gap v2\n")); err == nil || readString(t, path) != "# gap v1\n" {
		t.Fatalf("a ledger that cannot be saved must leave the page alone: %v %q", err, readString(t, path))
	}
	if err := os.Chmod(gapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if kept, err := placeTldr(path, []byte("# gap v3\n")); err != nil || kept || readString(t, path) != "# gap v3\n" {
		t.Fatalf("gap's page must still be recognized after a failed save: kept=%v %v", kept, err)
	}
	found := false
	filepath.WalkDir(filepath.Join(gapDir, "backups"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, filepath.Base(path)) && readString(t, p) == "# gap v1\n" {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatalf("the replaced page must stay recoverable under %s", filepath.Join(gapDir, "backups"))
	}
}

func fakeMan(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "man"), script)
	if err := os.Chmod(filepath.Join(dir, "man"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestManpathHint(t *testing.T) {
	root := filepath.Join(t.TempDir(), "it's $HOME")
	pages := filepath.Join(root, "pages")
	share := filepath.Join(root, "prefix", "share", "man")
	if err := os.MkdirAll(pages, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(share, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(pages, filepath.Join(share, "man1")); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(share, "man1", "gap.1")
	write(t, page, ".TH GAP 1\n")
	realShare, err := filepath.EvalSymlinks(share)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAN_FOUND", page)
	fakeMan(t, "#!/bin/sh\necho \"$MAN_FOUND\"\n")
	if hint := manpathHint(page); hint != "" {
		t.Fatalf("man finding the page must print no hint: %s", hint)
	}
	t.Setenv("MAN_FOUND", "/usr/share/man/man1/other.1")
	t.Setenv("MANPATH", "")
	_, line, ok := strings.Cut(manpathHint(page), "export ")
	if !ok || line != "MANPATH="+shellQuote(realShare)+`:"$MANPATH"` {
		t.Fatalf("hint must name the share/man folder holding man1, quoted: %s", line)
	}
	got, err := exec.Command("/bin/sh", "-c", line+`; printf %s "$MANPATH"`).Output()
	if err != nil || string(got) != realShare+":" {
		t.Fatalf("hint must survive the shell: %q %v", got, err)
	}
}

func TestManpathHintUsesCallerPath(t *testing.T) {
	exe, page := fakeGap(t, "#!/bin/sh\necho .TH GAP 1\n")
	write(t, page, ".TH GAP 1\n")
	t.Setenv("MAN_FOUND", page)
	t.Setenv("GAP_BIN", filepath.Dir(exe))
	fakeMan(t, "#!/bin/sh\ncase \":$PATH:\" in *\":$GAP_BIN:\"*) echo \"$MAN_FOUND\" ;; esac\n")
	if hint := manpathHint(page); !strings.Contains(hint, "export MANPATH=") {
		t.Fatalf("a bin folder off PATH must not hide the hint: %q", hint)
	}
}

func TestSelfUpdateInstallsNewBinaryPages(t *testing.T) {
	e := newSelfUpdateEnv(t)
	e.advanceOrigin(t)
	dir := t.TempDir()
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + " (OS convention)\n"})
	buildGap = func(root, source, out string) error {
		return os.WriteFile(out, []byte("#!/bin/sh\ncase \"$1\" in man) echo .TH NEW ;; tldr) echo '# new gap' ;; esac\n"), 0o755)
	}
	if code, out := selfUpdateRun(t); code != 0 {
		t.Fatalf("self-update exit %d:\n%s", code, out)
	}
	man := filepath.Join(filepath.Dir(filepath.Dir(e.exe)), "share", "man", "man1", "gap.1")
	if got := readString(t, man); got != ".TH NEW\n" {
		t.Fatalf("manual %q, want the new binary's", got)
	}
	if got := readString(t, filepath.Join(dir, "gap.page.md")); got != "# new gap\n" {
		t.Fatalf("tldr page %q, want the new binary's", got)
	}
}

func TestInstallTldrPublishesReadablePage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "custom pages")
	stubTldr(t, map[string]string{"--show-paths": "Custom pages dir: " + dir + "/ (OS convention)\n"})
	var path string
	var err error
	withUmask(0o077, func() { path, _, err = installTldr([]byte("# gap\n")) })
	info, statErr := os.Stat(path)
	if err != nil || statErr != nil || path != filepath.Join(dir, "gap.page.md") || info.Mode().Perm() != 0o644 || readString(t, path) != "# gap\n" {
		t.Fatalf("tldr page must land in tealdeer's custom dir, world readable: %q %v %v %v", path, err, statErr, info)
	}
}
