package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func policySyncFixture(t *testing.T) (home, repo string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	unsetEnv(t, "JCODE_HOME")
	isolateHarnesses(t)
	repo = t.TempDir()
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "# Core\n\nSee [DOX](docs/agents/dox.md).\n")
	write(t, filepath.Join(repo, "global", "docs", "agents", "dox.md"), "dox\n")
	write(t, filepath.Join(repo, "global", "commands", "core.md"), "core command\n")
	write(t, filepath.Join(repo, "templates", "personal-config", "policy", "AGENTS.md.example"), "## Example\n")
	commitPolicyRepo(t, repo)
	sourceRootFor = repo
	old := docsDir
	t.Cleanup(func() { sourceRootFor, docsDir = "", old })
	return home, repo
}

func commitPolicyRepo(t *testing.T, repo string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		if _, err := git(repo, "init", "-q", "-b", "master"); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"add", "-A"},
		{"-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "--allow-empty", "-m", "fixture"},
		{"update-ref", "refs/remotes/origin/master", "HEAD"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"},
	} {
		if _, err := git(repo, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func syncPolicy(t *testing.T, args ...string) int {
	t.Helper()
	return run(append([]string{"sync", "--yes", "--only", "policy"}, args...))
}

func policyFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	dests, err := policyDests(home, filepath.Join(home, ".codex", "gap", "global-agent-policy.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dests {
		b, _ := os.ReadFile(d.dest)
		out[d.dest] = string(b)
	}
	for _, name := range []string{"core.md", "mine.md"} {
		for _, d := range commandDests(home, name) {
			b, _ := os.ReadFile(d)
			out[d] = string(b)
		}
	}
	b, _ := os.ReadFile(filepath.Join(home, ".gap", "published.json"))
	out["published.json"] = string(b)
	return out
}

func assertPolicyCurrent(t *testing.T, home, repo string) {
	t.Helper()
	for _, s := range harnessReport(home, repo) {
		if s.policy != policyCurrent {
			t.Fatalf("%s policy = %s (%s), want current", s.name, s.policy, s.detail)
		}
	}
}

func TestPolicySyncPersonalLifecycle(t *testing.T) {
	home, repo := policySyncFixture(t)
	claude := filepath.Join(home, ".claude", "rules", "global-agent-policy.md")
	core := adaptDocs("# Core\n\nSee [DOX](docs/agents/dox.md).\n", filepath.Join(repo, "global", "docs", "agents"))

	if code := syncPolicy(t); code != 0 {
		t.Fatalf("core sync exit %d", code)
	}
	if got := readString(t, claude); got != marked(core) {
		t.Fatalf("core-only publish = %q", got)
	}
	assertPolicyCurrent(t, home, repo)

	write(t, filepath.Join(repo, "templates", "personal-config", "policy", "AGENTS.md.example"), "## Changed example\n")
	commitPolicyRepo(t, repo)
	before := policyFiles(t, home)
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("template change sync exit %d", code)
	}
	if after := policyFiles(t, home); !mapsEqual(before, after) {
		t.Fatal("a templates/ change changed published output")
	}

	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(personal, "commands", "mine.md"), "my command\n")
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("personal sync exit %d", code)
	}
	got := readString(t, claude)
	if !strings.Contains(got, "<!-- gap:personal:begin source=~/.config/gap/policy/AGENTS.md") || !strings.Contains(got, "## Mine\n<!-- gap:personal:end -->\n<!-- gap:end -->\n") {
		t.Fatalf("personal fragment missing: %q", got)
	}
	if readString(t, filepath.Join(home, ".claude", "commands", "mine.md")) != "my command\n" {
		t.Fatal("personal command not published")
	}
	if hooks := readString(t, filepath.Join(home, ".codex", "hooks.json")); !strings.Contains(hooks, "global-agent-policy.md") {
		t.Fatalf("codex hooks = %q", hooks)
	}
	assertPolicyCurrent(t, home, repo)

	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine, edited\n")
	for _, s := range harnessReport(home, repo) {
		if s.policy != policyStale {
			t.Fatalf("%s after a personal edit = %s, want stale", s.name, s.policy)
		}
	}
	if code := syncPolicy(t); code != 0 || !strings.Contains(readString(t, claude), "## Mine, edited\n") {
		t.Fatalf("personal edit sync exit %d", code)
	}

	refusals := []struct {
		name  string
		setup func()
		undo  func()
	}{
		{"marker in personal", func() { write(t, filepath.Join(personal, "AGENTS.md"), "<!-- gap:begin -->\n") }, func() { write(t, filepath.Join(personal, "AGENTS.md"), "## Mine, edited\n") }},
		{"command bytes differ", func() { write(t, filepath.Join(personal, "commands", "core.md"), "other\n") }, func() { os.Remove(filepath.Join(personal, "commands", "core.md")) }},
		{"configured overlay missing", func() {
			write(t, userConfigFile(home), "[policy]\noverlay = \"~/gone\"\n")
		}, func() { os.Remove(userConfigFile(home)) }},
		{"remembered source gone", func() {
			if err := os.Rename(personal, personal+".away"); err != nil {
				t.Fatal(err)
			}
		}, func() {
			if err := os.Rename(personal+".away", personal); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, r := range refusals {
		before := policyFiles(t, home)
		r.setup()
		if code := syncPolicy(t); code == 0 {
			t.Fatalf("%s: sync succeeded", r.name)
		}
		if after := policyFiles(t, home); !mapsEqual(before, after) {
			t.Fatalf("%s: a refused sync wrote", r.name)
		}
		r.undo()
	}

	if err := os.Rename(personal, personal+".away"); err != nil {
		t.Fatal(err)
	}
	if code := syncPolicy(t, "--no-overlay"); code != 0 || readString(t, claude) != marked(core) {
		t.Fatalf("--no-overlay sync exit %d: %q", code, readString(t, claude))
	}
	if err := os.Rename(personal+".away", personal); err != nil {
		t.Fatal(err)
	}
	write(t, userConfigFile(home), "[policy]\noverlay = false\n")
	if code := syncPolicy(t); code != 0 || readString(t, claude) != marked(core) {
		t.Fatalf("overlay = false sync exit %d: %q", code, readString(t, claude))
	}
	assertPolicyCurrent(t, home, repo)
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func TestPolicySyncPartialRunRemembersPersonalSource(t *testing.T) {
	home, _ := policySyncFixture(t)
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	dests, err := policyDests(home, filepath.Join(home, ".codex", "gap", "global-agent-policy.md"))
	if err != nil {
		t.Fatal(err)
	}
	foreign := dests[len(dests)-1].dest
	write(t, foreign, "foreign\n")
	if code := syncPolicy(t); code == 0 {
		t.Fatal("a sync with a foreign destination succeeded")
	}
	took := 0
	for _, d := range dests {
		b, _ := os.ReadFile(d.dest)
		if strings.Contains(string(b), "gap:personal:begin") {
			took++
		}
	}
	if took == 0 {
		t.Fatal("no destination took the personal fragment")
	}
	if err := os.Remove(foreign); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(personal, personal+".away"); err != nil {
		t.Fatal(err)
	}
	before := policyFiles(t, home)
	if code := syncPolicy(t); code == 0 {
		t.Fatal("a sync after the published personal source vanished succeeded")
	}
	if after := policyFiles(t, home); !mapsEqual(before, after) {
		t.Fatal("the refused sync wrote")
	}
}

// syncPolicyOutput runs a policy sync and returns its exit code and what it printed.
func syncPolicyOutput(t *testing.T, args ...string) (int, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	code := syncPolicy(t, args...)
	os.Stdout = old
	w.Close()
	return code, <-done
}

// assertNamesNoUserPath fails when out names any of the paths, or a file that is or resolves to one.
func assertNamesNoUserPath(t *testing.T, out string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if strings.Contains(out, p) {
			t.Errorf("output names %s:\n%s", p, out)
		}
		if canon, err := filepath.EvalSymlinks(p); err == nil && strings.Contains(out, canon) {
			t.Errorf("output names %s (%s):\n%s", canon, p, out)
		}
	}
}

// Opting out never removes a file. Each personal command copy GAP published stays where it is, GAP stops
// tracking it, and sync says how many and in which command folders, naming no file.
func TestPolicyOptOutListsPublishedPersonalCommands(t *testing.T) {
	for _, optOut := range []string{"--no-overlay", "overlay = false"} {
		t.Run(optOut, func(t *testing.T) {
			home, _ := policySyncFixture(t)
			personal := filepath.Join(home, ".config", "gap", "policy")
			write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
			write(t, filepath.Join(personal, "commands", "mine.md"), "my command\n")
			write(t, filepath.Join(personal, "commands", "core.md"), "core command\n")
			if code := syncPolicy(t); code != 0 {
				t.Fatalf("personal sync exit %d", code)
			}
			dests := commandDests(home, "mine.md")
			if len(dests) < 2 {
				t.Fatalf("command destinations = %v", dests)
			}
			write(t, dests[0], "my command, edited by hand\n")
			var code int
			var out string
			if optOut == "--no-overlay" {
				code, out = syncPolicyOutput(t, "--no-overlay")
			} else {
				write(t, userConfigFile(home), "[policy]\noverlay = false\n")
				code, out = syncPolicyOutput(t)
			}
			if code != 0 {
				t.Fatalf("opt-out sync exit %d", code)
			}
			want := map[string]string{dests[0]: "my command, edited by hand\n"}
			for _, d := range dests[1:] {
				want[d] = "my command\n"
			}
			for d, body := range want {
				if got, err := os.ReadFile(d); err != nil || string(got) != body {
					t.Errorf("opt-out changed %s: %q %v", d, got, err)
				}

			}
			for _, d := range commandDests(home, "core.md") {
				if readString(t, d) != "core command\n" {
					t.Errorf("shared command %s changed on opt-out", d)
				}
			}
			assertNamesNoUserPath(t, out, dests...)
			if !strings.Contains(out, "1 personal command") {
				t.Errorf("opt-out did not say how many personal commands it stopped publishing:\n%s", out)
			}
			for _, d := range dests {
				if !strings.Contains(out, filepath.Dir(d)) {
					t.Errorf("opt-out did not name the command folder %s:\n%s", filepath.Dir(d), out)
				}
			}
			ledger, err := readLedger(filepath.Join(home, ".gap", "published.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range dests {
				if _, ok := ledger[d]; ok {
					t.Errorf("published.json still tracks %s", d)
				}
				if _, ok := ledger[ledgerPersonalCommand+d]; ok {
					t.Errorf("published.json still records %s as a personal copy", d)
				}
			}
		})
	}
}

// The review round 7 repro: the user moves their own command over GAP's copy, then opts out. The file must
// survive.
func TestPolicyOptOutKeepsAFileMovedOverItsCopy(t *testing.T) {
	home, personal := optOutFixture(t)
	dest := filepath.Join(home, ".claude", "commands", "mine.md")
	if err := os.Rename(filepath.Join(personal, "commands", "mine.md"), dest); err != nil {
		t.Fatal(err)
	}
	code, out := syncPolicyOutput(t, "--no-overlay")
	if code != 0 {
		t.Fatalf("opt-out exit %d", code)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "my command\n" {
		t.Fatalf("the user's moved command was deleted: %q %v", got, err)
	}
	assertNamesNoUserPath(t, out, dest)
}
func optOutFixture(t *testing.T) (home, personal string) {
	t.Helper()
	home, _ = policySyncFixture(t)
	personal = filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(personal, "commands", "mine.md"), "my command\n")
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("personal sync exit %d", code)
	}
	return home, personal
}

// Opting out never deletes through a redirected parent: the user's own command behind it survives.
func TestPolicyOptOutKeepsFilesBehindASymlinkedParent(t *testing.T) {
	home, personal := optOutFixture(t)
	dir := filepath.Join(home, ".claude", "commands")
	if err := os.Rename(dir, dir+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(personal, "commands"), dir); err != nil {
		t.Fatal(err)
	}
	code, out := syncPolicyOutput(t, "--no-overlay")
	if code != 0 {
		t.Fatalf("opt-out exit %d", code)
	}
	if got := readString(t, filepath.Join(personal, "commands", "mine.md")); got != "my command\n" {
		t.Fatalf("the user's own command was deleted through a linked parent: %q", got)
	}
	assertNamesNoUserPath(t, out, filepath.Join(dir, "mine.md"), filepath.Join(personal, "commands", "mine.md"))
}

// Opting out never deletes a link the user put where GAP's copy was.
func TestPolicyOptOutKeepsAReplacementLink(t *testing.T) {
	home, personal := optOutFixture(t)
	dest := filepath.Join(home, ".claude", "commands", "mine.md")
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(personal, "commands", "mine.md"), dest); err != nil {
		t.Fatal(err)
	}
	code, out := syncPolicyOutput(t, "--no-overlay")
	if code != 0 {
		t.Fatalf("opt-out exit %d", code)
	}
	assertNamesNoUserPath(t, out, dest, filepath.Join(personal, "commands", "mine.md"))
	if info, err := os.Lstat(dest); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the user's link was removed: %v", err)
	}
}

// A case-only rename of a personal command keeps the renamed copies published. On a case-insensitive volume
// the old spelling is the same file and is dropped from the record; on a case-sensitive one the old copies
// stay on disk for the user to retire, as after any opt-out.
func TestPolicyCaseOnlyRenameKeepsPublishedCopies(t *testing.T) {
	home, personal := optOutFixture(t)
	old := filepath.Join(personal, "commands", "mine.md")
	a, errA := os.Stat(old)
	b, errB := os.Stat(filepath.Join(personal, "commands", "MINE.md"))
	insensitive := errA == nil && errB == nil && os.SameFile(a, b)
	if err := os.Rename(old, filepath.Join(personal, "commands", "Mine.md")); err != nil {
		t.Fatal(err)
	}
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("sync after the rename exit %d", code)
	}
	ledger, err := readLedger(filepath.Join(home, ".gap", "published.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dest := range commandDests(home, "Mine.md") {
		if got, err := os.ReadFile(dest); err != nil || string(got) != "my command\n" {
			t.Errorf("published copy %s is gone after a case-only rename: %v", dest, err)
		}
		if _, ok := ledger[dest]; !ok {
			t.Errorf("published.json lost %s", dest)
		}
	}
	for _, dest := range commandDests(home, "mine.md") {
		if _, ok := ledger[ledgerPersonalCommand+dest]; ok {
			t.Errorf("published.json still records the old spelling %s", dest)
		}
		if insensitive {
			continue
		}
		if got, err := os.ReadFile(dest); err != nil || string(got) != "my command\n" {
			t.Errorf("the old spelling %s was removed on a case-sensitive volume; GAP never removes a copy", dest)
		}
	}
	t.Logf("case-insensitive volume: %v", insensitive)
}

// An overlay folder elsewhere is protected the same way: a published path that resolves into it is never listed.
func TestPolicyOptOutNeverListsAnOverlayFile(t *testing.T) {
	home, _ := policySyncFixture(t)
	overlay := filepath.Join(home, "notes", "policy")
	write(t, filepath.Join(overlay, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(overlay, "commands", "mine.md"), "my command\n")
	write(t, userConfigFile(home), "[policy]\noverlay = \""+overlay+"\"\n")
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("overlay sync exit %d", code)
	}
	dir := filepath.Join(home, ".pi", "agent", "prompts")
	if err := os.Rename(dir, dir+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(overlay, "commands"), dir); err != nil {
		t.Fatal(err)
	}
	code, out := syncPolicyOutput(t, "--no-overlay")
	if code != 0 {
		t.Fatalf("opt-out exit %d", code)
	}
	assertNamesNoUserPath(t, out, filepath.Join(dir, "mine.md"), filepath.Join(overlay, "commands", "mine.md"))
}

// A personal command that core starts to publish loses its personal record in the same write, so MCP apply
// is not blocked by a stale personal key.
func TestPolicyCommandPromotedToCoreDropsPersonalKey(t *testing.T) {
	home, repo := policySyncFixture(t)
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(personal, "commands", "mine.md"), "my command\n")
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("personal sync exit %d", code)
	}
	write(t, filepath.Join(repo, "global", "commands", "mine.md"), "my command\n")
	commitPolicyRepo(t, repo)
	for _, args := range [][]string{{"--no-overlay"}, {"--no-overlay"}} {
		if code := syncPolicy(t, args...); code != 0 {
			t.Fatalf("core sync exit %d", code)
		}
	}
	ledger, err := readLedger(filepath.Join(home, ".gap", "published.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dest := range commandDests(home, "mine.md") {
		if _, ok := ledger[ledgerPersonalCommand+dest]; ok {
			t.Errorf("published.json still marks %s personal after core published it", dest)
		}
		if ledger[dest] != digest("my command\n") {
			t.Errorf("published.json lost the core digest for %s", dest)
		}
	}
}

// The round 9 repro: the personal commands folder and a harness command folder both link to the same notes
// folder. Opt-out must not name the user's file.
func TestPolicyOptOutNamesNoFileThroughLinkedCommandFolders(t *testing.T) {
	home, _ := policySyncFixture(t)
	notes := filepath.Join(home, "notes")
	write(t, filepath.Join(notes, "mine.md"), "my command\n")
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	if err := os.Symlink(notes, filepath.Join(personal, "commands")); err != nil {
		t.Fatal(err)
	}
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("personal sync exit %d", code)
	}
	dir := filepath.Join(home, ".pi", "agent", "prompts")
	if err := os.Rename(dir, dir+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(notes, dir); err != nil {
		t.Fatal(err)
	}
	code, out := syncPolicyOutput(t, "--no-overlay")
	if code != 0 {
		t.Fatalf("opt-out exit %d", code)
	}
	if got := readString(t, filepath.Join(notes, "mine.md")); got != "my command\n" {
		t.Fatalf("the user's file changed: %q", got)
	}
	assertNamesNoUserPath(t, out, append(commandDests(home, "mine.md"), filepath.Join(notes, "mine.md"))...)
}

// An interrupted promotion never persists a published.json in which a copy core just wrote is still marked
// personal: the digest and the removal of the personal key land in one atomic write.
func TestPolicyPromotionIsOneLedgerWrite(t *testing.T) {
	home, repo := policySyncFixture(t)
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(personal, "commands", "mine.md"), "my command\n")
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("personal sync exit %d", code)
	}
	write(t, filepath.Join(repo, "global", "commands", "mine.md"), "core version\n")
	commitPolicyRepo(t, repo)
	claude := commandDests(home, "mine.md")[0]
	coreWritten := false
	old := ledgerWrite
	ledgerWrite = func(path, text string) error {
		if coreWritten {
			return errors.New("interrupted")
		}
		var ledger map[string]string
		if err := json.Unmarshal([]byte(text), &ledger); err != nil {
			t.Fatal(err)
		}
		coreWritten = ledger[claude] == digest("core version\n")
		return old(path, text)
	}
	t.Cleanup(func() { ledgerWrite = old })
	syncPolicy(t, "--no-overlay")
	ledgerWrite = old
	if !coreWritten {
		t.Fatal("core never published mine.md")
	}
	ledger, err := readLedger(filepath.Join(home, ".gap", "published.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ledger[ledgerPersonalCommand+claude]; ok {
		t.Fatal("the persisted published.json marks the copy core just wrote as personal")
	}
}

// optOutCount publishes the named personal commands, runs prepare, opts out and returns the output.
func optOutCount(t *testing.T, names []string, prepare func(home string)) string {
	t.Helper()
	home, _ := policySyncFixture(t)
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	for _, name := range names {
		write(t, filepath.Join(personal, "commands", name), name+" command\n")
	}
	if code := syncPolicy(t); code != 0 {
		t.Fatalf("personal sync exit %d", code)
	}
	prepare(home)
	code, out := syncPolicyOutput(t, "--no-overlay")
	if code != 0 {
		t.Fatalf("opt-out exit %d", code)
	}
	return out
}

// The round 10 repro: the count is the number of personal commands GAP stopped publishing, read from
// published.json, whatever is still on disk.
func TestPolicyOptOutCountsRetiredCommandsFromTheLedger(t *testing.T) {
	out := optOutCount(t, []string{"one.md", "two.md"}, func(home string) {
		for _, dest := range commandDests(home, "two.md") {
			if err := os.Rename(dest, dest+".aside"); err != nil {
				t.Fatal(err)
			}
		}
	})
	if !strings.Contains(out, "no longer publishes 2 personal commands") {
		t.Fatalf("want a count of 2 with every two.md copy moved aside:\n%s", out)
	}
	out = optOutCount(t, []string{"one.md"}, func(home string) {
		for _, dest := range commandDests(home, "one.md") {
			if err := os.Rename(dest, dest+".aside"); err != nil {
				t.Fatal(err)
			}
		}
	})
	if !strings.Contains(out, "no longer publishes 1 personal command.") {
		t.Fatalf("want a count of 1 with no copy left on disk:\n%s", out)
	}
	if strings.Contains(out, "command folders") {
		t.Fatalf("named folders with no copy left in them:\n%s", out)
	}
}

// On a case-sensitive volume Mine.md and mine.md are two commands, and the count says so.
func TestPolicyOptOutCountsExactNames(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "x")
	if _, err := os.Stat(filepath.Join(dir, "A")); err == nil {
		t.Skip("this volume is case-insensitive")
	}
	out := optOutCount(t, []string{"Mine.md", "mine.md"}, func(string) {})
	if !strings.Contains(out, "no longer publishes 2 personal commands") {
		t.Fatalf("want 2 commands for Mine.md and mine.md:\n%s", out)
	}
}

// A dry run writes nothing, so it must not run the local recovery a mutating command runs first.
func TestPolicyInitDryRunSkipsRecovery(t *testing.T) {
	home, _ := policySyncFixture(t)
	if err := os.MkdirAll(refSavePath(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"policy", "init", "--dry-run"}); code != 0 {
		t.Fatalf("policy init --dry-run exit %d", code)
	}
	if _, err := os.Lstat(refSavePath(home)); err != nil {
		t.Fatalf("a dry run recovered the pending ref save: %v", err)
	}
}

// Where command destinations ignore case, a personal Core.md and a global core.md are one destination, so sync
// refuses before writing.
func TestPolicySyncRefusesCaseFoldedCommandCollision(t *testing.T) {
	home, _ := policySyncFixture(t)
	if commandNameKey(home)("Core.md") != commandNameKey(home)("core.md") {
		t.Skip("command destinations here are case-sensitive")
	}
	personal := filepath.Join(home, ".config", "gap", "policy")
	write(t, filepath.Join(personal, "AGENTS.md"), "## Mine\n")
	write(t, filepath.Join(personal, "commands", "Core.md"), "my core\n")
	before := policyFiles(t, home)
	if code := syncPolicy(t); code == 0 {
		t.Fatal("sync accepted a personal Core.md beside a global core.md")
	}
	if after := policyFiles(t, home); !mapsEqual(before, after) {
		t.Fatal("the refused sync wrote")
	}
}

// The local owner check follows linked command folders when it probes case rules, so a linked folder on a
// case-sensitive volume keeps Guide.md and guide.md distinct.
func TestLocalCommandKeyFollowsLinkedFolders(t *testing.T) {
	home := t.TempDir()
	probe := filepath.Join(home, "probe")
	write(t, filepath.Join(probe, "a"), "x")
	if _, err := os.Stat(filepath.Join(probe, "A")); err == nil {
		t.Skip("this volume is case-insensitive")
	}
	for _, dest := range commandDests(home, "x.md") {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	claude := filepath.Dir(commandDests(home, "x.md")[0])
	if err := os.Remove(claude); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "notes", "commands")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, claude); err != nil {
		t.Fatal(err)
	}
	if key := localCommandNameKey(home); key("Guide.md") == key("guide.md") {
		t.Fatal("a linked command folder on a case-sensitive volume folded command names")
	}
}

// The local owner check never merges names on normalization alone: where folders are case-sensitive, Café.md in
// NFC and NFD stay distinct.
func TestLocalCommandKeyNeverFoldsOnNormalizationAlone(t *testing.T) {
	home := t.TempDir()
	for _, dest := range commandDests(home, "x.md") {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Dir(commandDests(home, "x.md")[0])
	alias := probeAlias(dir, "Caf\u00e9.md", "Cafe\u0301.md")
	if key := localCommandNameKey(home); (key("Caf\u00e9.md") == key("Cafe\u0301.md")) != alias {
		t.Fatalf("NFC and NFD names merged = %v, filesystem alias = %v", !alias, alias)
	}
}

// The local owner check keeps exact names where a probe file shows the folder is case-sensitive, whatever the
// directory-listing probe says, and folds where the probe shows an alias.
func TestLocalCommandKeyAsksTheFilesystem(t *testing.T) {
	old := commandDirCaseSensitive
	commandDirCaseSensitive = func(*os.Root) bool { return false }
	t.Cleanup(func() { commandDirCaseSensitive = old })
	home := t.TempDir()
	for _, dest := range commandDests(home, "x.md") {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	insensitive := probeAlias(filepath.Dir(commandDests(home, "x.md")[0]), "guide.md", "Guide.md")
	key := localCommandNameKey(home)
	if folded := key("Guide.md") == key("guide.md"); folded != insensitive {
		t.Fatalf("folded = %v on a folder whose probe says insensitive = %v", folded, insensitive)
	}
	entries, err := os.ReadDir(filepath.Dir(commandDests(home, "x.md")[0]))
	if err != nil || len(entries) != 0 {
		t.Fatalf("the probe left files behind: %v %v", entries, err)
	}
}

// A folder the probe cannot write keeps exact names: publishing cannot write there either, so no two names can
// collide in it.
func TestLocalCommandKeyKeepsExactNamesInUnwritableFolders(t *testing.T) {
	home := t.TempDir()
	var dirs []string
	for _, dest := range commandDests(home, "x.md") {
		dir := filepath.Dir(dest)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, dir)
	}
	for _, d := range dirs {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, d := range dirs {
			os.Chmod(d, 0o755)
		}
	})
	if f, err := os.CreateTemp(dirs[0], "w"); err == nil {
		f.Close()
		os.Remove(f.Name())
		t.Skip("this user can write a read-only folder")
	}
	if key := localCommandNameKey(home); key("Guide.md") == key("guide.md") {
		t.Fatal("an unwritable command folder folded distinct names")
	}
}

// A pair merges only when the filesystem confirms that exact pair aliases: strasse.md and straße.md fold to
// one key but are distinct files on most filesystems.
func TestLocalCommandKeyMergesOnlyConfirmedPairs(t *testing.T) {
	home := t.TempDir()
	for _, dest := range commandDests(home, "x.md") {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Dir(commandDests(home, "x.md")[0])
	alias := probeAlias(dir, "strasse.md", "stra\u00dfe.md")
	if key := localCommandNameKey(home); (key("strasse.md") == key("stra\u00dfe.md")) != alias {
		t.Fatalf("strasse.md and straße.md merged = %v, filesystem alias = %v", !alias, alias)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("the probe left files behind: %v", entries)
	}
}

// The alias probe uses the literal command names, so long names and names with pattern characters are probed
// exactly as they would be published.
func TestProbeAliasUsesLiteralNames(t *testing.T) {
	dir := t.TempDir()
	if !probeAlias(dir, "guide.md", "Guide.md") {
		t.Skip("this volume is case-sensitive")
	}
	long := strings.Repeat("a", 237) + ".md"
	for a, b := range map[string]string{long: strings.ToUpper(long[:237]) + ".md", "guide*.md": "Guide*.md"} {
		if !probeAlias(dir, a, b) {
			t.Errorf("%q and %q alias here, but the probe missed it", a[:min(len(a), 20)], b[:min(len(b), 20)])
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("the probe left files behind: %v", entries)
	}
}
