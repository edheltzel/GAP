package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFormerManifestSkillSelections(t *testing.T) {
	d, err := readDistro("../..")
	if err != nil {
		t.Fatal(err)
	}
	lk, err := readLock("../..")
	if err != nil {
		t.Fatal(err)
	}
	for id, names := range map[string][]string{
		"gh-stack":            {"gh-stack"},
		"plotter":             {"plotter"},
		"chrome-devtools-axi": {"chrome-devtools-axi"},
		"gh-axi":              {"gh-axi"},
		"visual-explainer":    {"visual-explainer"},
		"herdr":               {"herdr"},
		"dev-skills":          {"codegraph"},
		"agent-reviews":       {"resolve-agent-reviews", "resolve-human-reviews", "resolve-reviews"},
		"impeccable":          {"impeccable"},
		"typesafe-ai":         {"typesafe-ai"},
	} {
		c := d.Components[id]
		entries := selectedEntries(c, "store", "")
		if len(entries) != 1 || !slices.Equal(entries[0].Skills, names) {
			t.Errorf("%s must retain its former manifest selections %v, got %+v", id, names, entries)
		}
		if pin := lk.Components[id]; pin.Ref != c.Ref || pin.Commit == "" || pin.Tree == "" {
			t.Errorf("%s has no matching source pin: %+v", id, pin)
		}
	}
}

func TestTOMLControlInQuotedKey(t *testing.T) {
	const key = "demo\x7f"
	doc, err := parseTOML(tomlKey(key) + " = true\n")
	if err != nil || doc[key] != true {
		t.Fatalf("quoted control in key: %#v (%v)", doc, err)
	}
}

func TestParseTOMLSubset(t *testing.T) {
	const hex = "0123456789abcdef0123456789abcdef01234567"
	doc := "" +
		"schema = \"2\"\n" +
		"name   = \"edheltzel/GAP\"\n" +
		"\n" +
		"[components.do-skills]\n" +
		"repo = \"github.com/edheltzel/Do-Skills\"\n" +
		"ref  = \"master\"\n" +
		"names = [\"do-todo\", \"do-commit\",]\n" +
		"\n" +
		"[components.recall]\n" +
		"repo = \"github.com/edheltzel/Recall\"\n" +
		"ref  = \"v0.10.2\"\n" +
		"names = [\"do-recall-search\"]\n"
	got, err := parseTOML(doc)
	if err != nil {
		t.Fatal(err)
	}
	if got["schema"] != "2" || got["name"] != "edheltzel/GAP" {
		t.Fatalf("root: %#v", got)
	}
	components := got["components"].(map[string]any)
	skills := components["do-skills"].(map[string]any)["names"].([]string)
	if len(skills) != 2 || skills[0] != "do-todo" || skills[1] != "do-commit" {
		t.Fatalf("skill names: %#v", skills)
	}
	lockDoc := "schema = \"2\"\n\n[components.do-skills]\nref = \"master\"\ncommit = \"" + hex + "\"\ntree = \"" + hex + "\"\n"
	locked, err := parseTOML(lockDoc)
	if err != nil {
		t.Fatal(err)
	}
	entry := locked["components"].(map[string]any)["do-skills"].(map[string]any)
	if entry["commit"] != hex || entry["tree"] != hex {
		t.Fatalf("lock: %#v", entry)
	}
	multi := "names = [\n  \"do-todo\",\n  \"do-commit\", # kept\n]\n"
	gotMulti, err := parseTOML(multi)
	if err != nil {
		t.Fatal(err)
	}
	names, ok := gotMulti["names"].([]string)
	if !ok || len(names) != 2 || names[1] != "do-commit" {
		t.Fatalf("multiline: %#v", gotMulti["names"])
	}
	quoted, err := parseTOML("[components.\"do-skills\"]\n\"weird.key\" = \"ok\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if quoted["components"].(map[string]any)["do-skills"].(map[string]any)["weird.key"] != "ok" {
		t.Fatalf("quoted key: %#v", quoted)
	}
	dotted, err := parseTOML("[components.\"owner.repo\"]\nrepo = \"github.com/owner/repo\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if dotted["components"].(map[string]any)["owner.repo"].(map[string]any)["repo"] != "github.com/owner/repo" {
		t.Fatalf("quoted header segment: %#v", dotted)
	}
	spaced, err := parseTOML("\"a b\".c = \"x\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if spaced["a b"].(map[string]any)["c"] != "x" {
		t.Fatalf("quoted dotted key: %#v", spaced)
	}
	legacy, err := parseTOML("repo = \"local\r\x7f\"\n")
	if err != nil || legacy["repo"] != "local\r\x7f" {
		t.Fatalf("legacy registration: %#v (%v)", legacy, err)
	}
	bad := []struct{ text, line string }{
		{"n = 1\n", "line 1"},
		{"d = 1979-05-27\n", "line 1"},
		{"s = \"\"\"\n", "line 1"},
		{"s = \"unterminated\n", "line 1"},
		{"s = \"bad\\q\"\n", "line 1"},
		{`"\u0000reserved" = "x"`, "line 1"},
		{`s = "\x0d"`, "line 1"},
		{`s = "\uD800"`, "line 1"},
		{`s = "\U00110000"`, "line 1"},
		{"[[arr]]\n", "line 1"},
		{"[a]\nx = \"1\"\n[a]\n", "line 3"},
		{"[a]\nx = \"1\"\nx = \"2\"\n", "line 3"},
		{"k = { a = { b = \"c\" } }\n", "line 1"},
		{"k = { a = \"b\" }\n", "line 1"},
		{"[components.bad key]\n", "line 1"},
		{"a.b. = \"x\"\n", "line 1"},
		{"\"bad\\q\" = \"x\"\n", "line 1"},
	}
	for _, c := range bad {
		_, err := parseTOML(c.text)
		if err == nil || !strings.Contains(err.Error(), c.line) {
			t.Errorf("%q: got %v, want %s", c.text, err, c.line)
		}
	}
}

func TestParseTOMLBooleans(t *testing.T) {
	doc, err := parseTOML("enabled = false\nincluded = true\nslug = \"false\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if doc["enabled"] != false || doc["included"] != true || doc["slug"] != "false" {
		t.Fatalf("TOML booleans must remain distinct from quoted strings: %#v", doc)
	}
}

func TestLockRoundTrip(t *testing.T) {
	const hex = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const hex2 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	lk := lockFile{Components: map[string]lockEntryM1{
		"zeta":      {Ref: "v1", Commit: hex2, Tree: hex2},
		"do-skills": {Ref: "master", Commit: hex, Tree: hex},
	}}
	root := t.TempDir()
	if err := writeLock(root, lk); err != nil {
		t.Fatal(err)
	}
	got := readString(t, filepath.Join(root, "gap.lock"))
	want := "schema = \"2\"\n\n[components.do-skills]\nref = \"master\"\ncommit = \"" + hex + "\"\ntree = \"" + hex + "\"\n\n[components.zeta]\nref = \"v1\"\ncommit = \"" + hex2 + "\"\ntree = \"" + hex2 + "\"\n"
	if got != want {
		t.Fatalf("lock bytes:\n%s", got)
	}
	if err := writeLock(root, lk); err != nil {
		t.Fatal(err)
	}
	if again := readString(t, filepath.Join(root, "gap.lock")); again != want {
		t.Fatal("lock write is not stable")
	}
	back, err := readLock(root)
	if err != nil || back.Components["do-skills"].Commit != hex || back.Components["zeta"].Ref != "v1" {
		t.Fatalf("read: %+v %v", back, err)
	}
	lk.Components["zeta"] = lockEntryM1{Ref: "release-\u200d\"x\"", Commit: hex2, Tree: hex2}
	if err := writeLock(root, lk); err != nil {
		t.Fatal(err)
	}
	if back, err := readLock(root); err != nil || back.Components["zeta"].Ref != lk.Components["zeta"].Ref {
		t.Fatalf("unicode ref: %q %v", back.Components["zeta"].Ref, err)
	}
}

func gitFixture(t *testing.T, dir, body string) (commit, tree string) {
	t.Helper()
	write(t, filepath.Join(dir, "skills", "global", "core", "do-todo", "SKILL.md"), body)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = gitEnv()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "master")
	run("-c", "user.name=gap", "-c", "user.email=gap@example.com", "add", "-A")
	run("-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "-m", "skill")
	return run("rev-parse", "HEAD"), run("rev-parse", "HEAD^{tree}")
}

func TestEnsureStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "todo\n")
	c := component{ID: "do-skills", Repo: remote, Ref: "master", Skills: []string{"do-todo"}}
	l := lockEntryM1{Ref: "master", Commit: commit, Tree: tree}
	dir, err := ensureStore(home, c, l)
	if err != nil {
		t.Fatal(err)
	}
	if got := readString(t, filepath.Join(dir, "skills", "global", "core", "do-todo", "SKILL.md")); got != "todo\n" {
		t.Fatalf("store body: %q", got)
	}
	if err := os.RemoveAll(remote); err != nil {
		t.Fatal(err)
	}
	again, err := ensureStore(home, c, l)
	if err != nil || again != dir {
		t.Fatalf("offline reuse: %s %v", again, err)
	}
	skill := filepath.Join(dir, "skills", "global", "core", "do-todo", "SKILL.md")
	if err := os.Chmod(skill, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, skill, "tampered\n")
	if _, err := ensureStore(home, c, l); err == nil {
		t.Fatal("tampered store must be rejected")
	}
}

func TestStoreStateIgnoresUserLineEndingConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	remote := filepath.Join(t.TempDir(), "remote")
	gitFixture(t, remote, "todo\n")
	write(t, filepath.Join(remote, "mixed.md"), "unix\nwindows\r\n")
	for _, args := range [][]string{{"-c", "core.autocrlf=false", "add", "mixed.md"}, {"-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-qm", "mixed endings"}} {
		if _, err := git(remote, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := git(remote, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := git(remote, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := ensureStore(t.TempDir(), component{ID: "eol", Repo: remote, Ref: "main"}, lockEntryM1{Ref: "main", Commit: commit, Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	write(t, global, "[core]\n\tautocrlf = input\n\tsafecrlf = warn\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if got, err := storeState(dir, tree); err != nil || got != storeOK {
		t.Fatalf("store state with core.autocrlf=input: got %q err %v, want %q", got, err, storeOK)
	}
}

func TestStoreState(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	gitFixture(t, remote, "todo\n")
	write(t, filepath.Join(remote, ".gitignore"), "dist/\nskills/\n")
	for _, args := range [][]string{{"add", ".gitignore"}, {"-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-qm", "ignore build output"}} {
		if _, err := git(remote, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := git(remote, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := git(remote, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	c := component{ID: "recall", Repo: remote, Ref: "main"}
	l := lockEntryM1{Ref: "main", Commit: commit, Tree: tree}
	dir, err := ensureStore(home, c, l)
	if err != nil {
		t.Fatal(err)
	}
	assertState := func(want string) {
		t.Helper()
		got, err := storeState(dir, tree)
		if err != nil || got != want {
			t.Fatalf("store state: got %q err %v, want %q", got, err, want)
		}
	}
	index := readString(t, filepath.Join(dir, ".git", "index"))
	objects, err := git(dir, "count-objects", "-v")
	if err != nil {
		t.Fatal(err)
	}
	assertState(storeOK)
	write(t, filepath.Join(dir, "dist", "index.js"), "built\n")
	assertState(storeOK)
	if err := os.RemoveAll(remote); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureStore(home, c, l); err != nil {
		t.Fatalf("build output prevented offline reuse: %v", err)
	}
	source := filepath.Join(dir, "skills", "global", "core", "do-todo", "SKILL.md")
	write(t, source, "edited\n")
	assertState(storeChanged)
	write(t, source, "todo\n")
	assertState(storeOK)
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	assertState(storeChanged)
	write(t, source, "todo\n")
	if err := os.Chmod(source, 0o755); err != nil {
		t.Fatal(err)
	}
	assertState(storeChanged)
	if err := os.Chmod(source, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "extra.txt"), "extra\n")
	assertState(storeChanged)
	if err := os.Remove(filepath.Join(dir, "extra.txt")); err != nil {
		t.Fatal(err)
	}
	assertState(storeOK)
	if _, err := git(dir, "update-index", "--assume-unchanged", "skills/global/core/do-todo/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	index = readString(t, filepath.Join(dir, ".git", "index"))
	write(t, source, "hidden\n")
	assertState(storeChanged)
	write(t, source, "todo\n")
	if _, err := git(dir, "update-index", "--no-assume-unchanged", "skills/global/core/do-todo/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	index = readString(t, filepath.Join(dir, ".git", "index"))
	if _, err := git(dir, "config", "core.trustctime", "false"); err != nil {
		t.Fatal(err)
	}
	stamp, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	write(t, source, "TODO\n")
	if err := os.Chtimes(source, stamp.ModTime(), stamp.ModTime()); err != nil {
		t.Fatal(err)
	}
	assertState(storeChanged)
	write(t, source, "todo\n")
	if _, err := git(dir, "config", "--unset", "core.trustctime"); err != nil {
		t.Fatal(err)
	}
	if readString(t, filepath.Join(dir, ".git", "index")) != index {
		t.Fatal("store check changed the real index")
	}
	after, err := git(dir, "count-objects", "-v")
	if err != nil || objects != after {
		t.Fatalf("store check wrote objects: before %s after %s err %v", objects, after, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	assertState(storeMissing)
}

func TestComponentSyncRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	repo := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "from-store\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\nname = \"edheltzel/GAP\"\n\n[components.do-skills]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
	write(t, filepath.Join(repo, "gap.lock"), "schema = \"2\"\n\n[components.do-skills]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	entries, err := loadTestComponents(repo, home, repo)
	if err != nil || len(entries) != 1 || entries[0].Source != "." || entries[0].Path == "" {
		t.Fatalf("entries: %+v %v", entries, err)
	}
	if !installSkills(home, entries) {
		t.Fatal("install")
	}
	for _, dest := range skillDirs(home, "do-todo") {
		if got := readString(t, filepath.Join(dest, "SKILL.md")); got != "from-store\n" {
			t.Fatalf("%s = %q", dest, got)
		}
	}
	agents := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md"))
	claude := readString(t, filepath.Join(home, ".claude", "skills", "do-todo", "SKILL.md"))
	write(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md"), "drift\n")
	if err := os.RemoveAll(remote); err != nil {
		t.Fatal(err)
	}
	old := os.Args
	// restoreAll uses sourceRoot, so drive the pieces the command would.
	os.Args = old
	d, lk, err := readPins(repo)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := ensureStore(home, d.Components["do-skills"], lk.Components["do-skills"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replaceSkill(home, manifestEntry{Source: ".", Path: dir}, "do-todo"); err != nil {
		t.Fatal(err)
	}
	if got := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")); got != agents {
		t.Fatalf("restore agents: %q", got)
	}
	if got := readString(t, filepath.Join(home, ".claude", "skills", "do-todo", "SKILL.md")); got != claude {
		t.Fatalf("restore claude: %q", got)
	}
	beforeAgents := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md"))
	beforeClaude := readString(t, filepath.Join(home, ".claude", "skills", "do-todo", "SKILL.md"))
	if !installSkills(home, entries) {
		t.Fatal("second install")
	}
	if got := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")); got != beforeAgents {
		t.Fatal("second sync changed agents")
	}
	if got := readString(t, filepath.Join(home, ".claude", "skills", "do-todo", "SKILL.md")); got != beforeClaude {
		t.Fatal("second sync changed claude")
	}
}

func TestStatusExit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := t.TempDir()
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "status\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.do-skills]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
	write(t, filepath.Join(repo, "gap.lock"), "schema = \"2\"\n\n[components.do-skills]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	if _, err := ensureStore(home, component{ID: "do-skills", Repo: remote, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree}); err != nil {
		t.Fatal(err)
	}
	for _, dest := range skillDirs(home, "do-todo") {
		write(t, filepath.Join(dest, "SKILL.md"), "status\n")
	}
	if code := run([]string{"status"}); code != 0 {
		t.Fatalf("clean status: %d", code)
	}
	storeSkill := filepath.Join(storePath(home, "do-skills", commit), "skills", "global", "core", "do-todo", "SKILL.md")
	if err := os.Chmod(storeSkill, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, storeSkill, "tampered\n")
	write(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md"), "tampered\n")
	write(t, filepath.Join(home, ".claude", "skills", "do-todo", "SKILL.md"), "tampered\n")
	if code := run([]string{"status"}); code != 1 {
		t.Fatalf("tampered store status: %d", code)
	}
	if _, err := ensureStore(home, component{ID: "do-skills", Repo: remote, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree}); err != nil {
		t.Fatal(err)
	}
	for _, dest := range skillDirs(home, "do-todo") {
		write(t, filepath.Join(dest, "SKILL.md"), "status\n")
	}
	if code := run([]string{"status"}); code != 0 {
		t.Fatalf("refetched status: %d", code)
	}
	write(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md"), "edited\n")
	if code := run([]string{"status"}); code != 1 {
		t.Fatalf("drift status: %d", code)
	}
	if err := os.RemoveAll(filepath.Join(home, ".gap", "store")); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"status"}); code != 1 {
		t.Fatalf("missing store status: %d", code)
	}
}

func TestPinWritesLock(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "pinned\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.do-skills]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	if code := run([]string{"pin", "do-skills@master"}); code != 0 {
		t.Fatalf("pin: %d", code)
	}
	back, err := readLock(repo)
	if err != nil || back.Components["do-skills"].Commit != commit || back.Components["do-skills"].Tree != tree {
		t.Fatalf("pin lock: %+v %v", back, err)
	}
	if _, err := lockFor(distro{Components: map[string]component{"other": {ID: "other", Ref: "v1"}}}, back); err == nil || !strings.Contains(err.Error(), "gap pin other@v1") {
		t.Fatalf("missing pin: %v", err)
	}
	g := exec.Command("git", "-c", "user.name=gap", "-c", "user.email=gap@example.com", "tag", "release@team")
	g.Dir, g.Env = remote, gitEnv()
	if out, err := g.CombinedOutput(); err != nil {
		t.Fatalf("tag: %v\n%s", err, out)
	}
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.do-skills]\nrepo = \""+remote+"\"\nref = \"release@team\"\nnames = [\"do-todo\"]\n")
	if code := run([]string{"pin", "do-skills@release@team"}); code != 0 {
		t.Fatalf("pin release@team: %d", code)
	}
	if back, err = readLock(repo); err != nil || back.Components["do-skills"].Ref != "release@team" || back.Components["do-skills"].Commit != commit {
		t.Fatalf("pin release@team lock: %+v %v", back.Components["do-skills"], err)
	}
}

func TestManifestGateFiles(t *testing.T) {
	for _, path := range []string{"gap.toml", "gap.lock", "global/AGENTS.md"} {
		if !ignoredPathBlocks(path) {
			t.Errorf("%s must block", path)
		}
	}
	if ignoredPathBlocks("notes.md") {
		t.Error("unrelated root file must not block")
	}
}

func TestGitHubComponentUsesStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	repo := t.TempDir()
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "from-store\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\nname = \"edheltzel/GAP\"\n\n[components.do-skills]\nrepo = \"github.com/edheltzel/Do-Skills\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
	write(t, filepath.Join(repo, "gap.lock"), "schema = \"2\"\n\n[components.do-skills]\nref = \"master\"\ncommit = \""+commit+"\"\ntree = \""+tree+"\"\n")
	c := component{ID: "do-skills", Repo: remote, Ref: "master", Skills: []string{"do-todo"}}
	dir, err := ensureStore(home, c, lockEntryM1{Ref: "master", Commit: commit, Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	entry := manifestEntry{Source: "edheltzel/Do-Skills", Skills: []string{"do-todo"}, Path: dir}
	if !installSkills(home, []manifestEntry{entry}) {
		t.Fatal("install")
	}
	if got := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")); got != "from-store\n" {
		t.Fatalf("install body: %q", got)
	}
	drift := filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")
	if err := os.Chmod(drift, 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, drift, "drift\n")
	sourceRootFor = repo
	t.Cleanup(func() { sourceRootFor = "" })
	if code := run([]string{"restore", "do-skills"}); code != 0 {
		t.Fatalf("restore: %d", code)
	}
	if got := readString(t, drift); got != "from-store\n" {
		t.Fatalf("restore body: %q", got)
	}
}

func TestAnnotatedTagPeels(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	remote := filepath.Join(t.TempDir(), "remote")
	commit, _ := gitFixture(t, remote, "tagged\n")
	tag := exec.Command("git", "-C", remote, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "tag", "-a", "v1", "-m", "annotated")
	tag.Env = gitEnv()
	if out, err := tag.CombinedOutput(); err != nil {
		t.Fatalf("tag: %v\n%s", err, out)
	}
	obj := exec.Command("git", "-C", remote, "rev-parse", "v1")
	obj.Env = gitEnv()
	tagObj, err := obj.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(tagObj)) == commit {
		t.Fatal("annotated tag must not be the commit")
	}
	got, err := resolveRef(remote, "v1")
	if err != nil || got != commit {
		t.Fatalf("peel: %s %v, want %s", got, err, commit)
	}
}

func TestPinMovesStoreIdentity(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	remote := filepath.Join(t.TempDir(), "remote")
	first, tree := gitFixture(t, remote, "first\n")
	write(t, filepath.Join(remote, "skills", "global", "core", "do-todo", "SKILL.md"), "second\n")
	bump := exec.Command("git", "-C", remote, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "-am", "second")
	bump.Env = gitEnv()
	if out, err := bump.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	secondCommit, err := git(remote, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	secondTree, err := git(remote, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	old, err := ensureStore(home, component{ID: "do-skills", Repo: remote, Ref: "master", Skills: []string{"do-todo"}}, lockEntryM1{Ref: "master", Commit: first, Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := ensureStore(home, component{ID: "do-skills", Repo: remote, Ref: "master", Skills: []string{"do-todo"}}, lockEntryM1{Ref: "master", Commit: secondCommit, Tree: secondTree})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range skillDirs(home, "do-todo") {
		write(t, filepath.Join(dir, "SKILL.md"), "first\n")
	}
	hash, err := contentHash(localSkillDir(old, "do-todo"))
	if err != nil {
		t.Fatal(err)
	}
	initialLock := `{"skills":{"do-todo":{"source":"` + old + `","sourceType":"local","sourceUrl":"` + old + `","skillFolderHash":"` + hash + `"}}}`
	write(t, filepath.Join(home, ".agents", ".skill-lock.json"), initialLock)
	entry := manifestEntry{Source: "edheltzel/Do-Skills", Skills: []string{"do-todo"}, Path: pinned}
	if !installSkills(home, []manifestEntry{entry}) {
		t.Fatal("a copy that differs from the new pin must not be adopted")
	}
	assertSkillLock(t, home, initialLock)
	ok, err := checkDrift(home, []manifestEntry{entry})
	if err != nil || ok {
		t.Fatalf("drift vs the new store must be ordinary drift: ok=%v err=%v", ok, err)
	}
	if _, err := replaceSkill(home, entry, "do-todo"); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if got := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")); got != "second\n" {
		t.Fatalf("reinstall body: %q", got)
	}
	assertSkillLock(t, home, `{"skills":{}}`)
}

func TestCheckoutLockMigrates(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	repo := t.TempDir()
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "from-store\n")
	store, err := ensureStore(home, component{ID: "do-skills", Repo: remote, Ref: "master", Skills: []string{"do-todo"}}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range skillDirs(home, "do-todo") {
		write(t, filepath.Join(dir, "SKILL.md"), "from-store\n")
	}
	hash, err := contentHash(localSkillDir(store, "do-todo"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".agents", ".skill-lock.json"), `{"skills":{"do-todo":{"source":"`+repo+`","sourceType":"local","sourceUrl":"`+repo+`","skillFolderHash":"`+hash+`"}}}`)
	entry := manifestEntry{Source: "edheltzel/Do-Skills", Skills: []string{"do-todo"}, Path: store}
	if !installSkills(home, []manifestEntry{entry}) {
		t.Fatal("adoption install")
	}
	if lock, err := readSkillLock(home); err != nil || len(lock) != 0 {
		t.Fatalf("adoption must drop the skills.sh lock entry: %v %v", lock, err)
	}
	if ok, err := checkDrift(home, []manifestEntry{entry}); err != nil || !ok {
		t.Fatalf("matching pinned copies were not adopted: %v %v", ok, err)
	}
}

func TestPlaceStoreKeepsPreviousOnFailure(t *testing.T) {
	root := t.TempDir()
	dest, tmp := filepath.Join(root, "commit"), filepath.Join(root, "fetch-1")
	write(t, filepath.Join(dest, "SKILL.md"), "verified\n")
	write(t, filepath.Join(tmp, "SKILL.md"), "fresh\n")
	old := storeRename
	t.Cleanup(func() { storeRename = old })
	storeRename = func(string, string) error { return os.ErrPermission }
	if err := placeStore(tmp, dest); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("placeStore = %v", err)
	}
	if got := readString(t, filepath.Join(dest, "SKILL.md")); got != "verified\n" {
		t.Fatalf("previous store lost: %q", got)
	}
	if left, _ := filepath.Glob(dest + ".old-*"); len(left) != 0 {
		t.Fatalf("aside left behind: %v", left)
	}
	storeRename = old
	if err := placeStore(tmp, dest); err != nil {
		t.Fatal(err)
	}
	if got := readString(t, filepath.Join(dest, "SKILL.md")); got != "fresh\n" {
		t.Fatalf("store not replaced: %q", got)
	}
	if left, _ := filepath.Glob(dest + ".old-*"); len(left) != 0 {
		t.Fatalf("aside left behind: %v", left)
	}
}

func TestGitHubComponentRepoForms(t *testing.T) {
	url, err := cloneURL("github.com/edheltzel/Do-Skills")
	if err != nil || url != "https://github.com/edheltzel/Do-Skills.git" {
		t.Fatalf("cloneURL = %q, %v", url, err)
	}
	if got := componentSource("github.com/edheltzel/Do-Skills"); got != "edheltzel/Do-Skills" {
		t.Fatalf("componentSource = %q", got)
	}
	a, _, okA := githubIdentity("github.com/edheltzel/Do-Skills")
	b, _, okB := githubIdentity("https://github.com/edheltzel/Do-Skills.git")
	if !okA || !okB || a != b {
		t.Fatalf("host form %q and clone URL %q must be one identity", a, b)
	}
}

// TestLocalInstallNeedsNoNode proves a component skill copies out of the store with npx absent,
// and that a second install changes nothing.
func TestLocalInstallNeedsNoNode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, err := exec.LookPath("npx"); err == nil {
		t.Fatal("npx is still on PATH")
	}
	remote := filepath.Join(t.TempDir(), "remote")
	commit, tree := gitFixture(t, remote, "from-store\n")
	store, err := ensureStore(home, component{ID: "do-skills", Repo: remote, Ref: "master", Skills: []string{"do-todo"}}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	entry := manifestEntry{Source: "edheltzel/Do-Skills", Skills: []string{"do-todo"}, Path: store}
	if !installSkills(home, []manifestEntry{entry}) {
		t.Fatal("install without npx")
	}
	for _, dir := range skillDirs(home, "do-todo") {
		if got := readString(t, filepath.Join(dir, "SKILL.md")); got != "from-store\n" {
			t.Fatalf("%s: %q", dir, got)
		}
	}
	if _, err := os.Stat(skillLockPath(home)); !os.IsNotExist(err) {
		t.Fatalf("native install created a legacy lock: %v", err)
	}
	before := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md"))
	if !installSkills(home, []manifestEntry{entry}) {
		t.Fatal("second install")
	}
	if got := readString(t, filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")); got != before {
		t.Fatal("second install changed the copy")
	}
}

func TestProjectSkillLoadsOnlyWhenMatched(t *testing.T) {
	set := map[string]skillSpec{
		"do-astro": {Load: "project", WhenFiles: []string{"astro.config.*"}},
		"do-todo":  {Load: "always"},
		"do-off":   {Load: "off"},
	}
	c := component{SkillSet: set}
	repo := t.TempDir()
	if renderLoad(c, "do-astro", repo) {
		t.Fatal("a project skill installed in a repo with no match")
	}
	write(t, filepath.Join(repo, "astro.config.mjs"), "export default {}\n")
	if !renderLoad(c, "do-astro", repo) {
		t.Fatal("a project skill skipped a repo that matches")
	}
	if !renderLoad(c, "do-todo", repo) || renderLoad(c, "do-off", repo) {
		t.Fatal("always and off loads resolved wrong")
	}
	if renderLoad(c, "do-astro", "") {
		t.Fatal("a project skill installed with no repo")
	}
}

func TestComponentFromManifest(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	repo := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote")
	writeUtilityRepo(t, remote, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ninstall = \"touch \\\"$HOME/installed\\\"\"\ndoctor = \"true\"\n")
	commit, tree := commitAll(t, remote)
	lock := "schema = \"2\"\n\n[components.util]\nref = \"master\"\ncommit = \"" + commit + "\"\ntree = \"" + tree + "\"\n"
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\n")
	write(t, filepath.Join(repo, "gap.lock"), lock)
	entries, err := loadTestComponents(repo, home, repo)
	if err != nil || len(entries) != 1 || len(entries[0].Skills) != 1 || entries[0].Skills[0] != "util-skill" {
		t.Fatalf("entries: %+v %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(home, "installed")); err != nil {
		t.Fatalf("manifest install hook did not run: %v", err)
	}
	d, _, err := effectivePins(repo, home, repo, "")
	if err != nil || d.Components["util"].Doctor != "true" || !d.Components["util"].Manifest {
		t.Fatalf("effective: %+v %v", d.Components["util"], err)
	}

	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\ninstall = \"true\"\n")
	if _, err := loadTestComponents(repo, home, repo); err == nil || !strings.Contains(err.Error(), utilityManifestName) {
		t.Fatalf("spec install beside a manifest: %v", err)
	}
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n\n[components.util]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"other\"]\n")
	if _, err := loadTestComponents(repo, home, repo); err == nil || !strings.Contains(err.Error(), "does not declare") {
		t.Fatalf("names outside the manifest: %v", err)
	}
}

func loadTestComponents(repoRoot, home, projectRoot string) ([]manifestEntry, error) {
	d, lk, err := effectivePins(repoRoot, home, projectRoot, "")
	if err != nil {
		return nil, err
	}
	pins, err := lockFor(d, lk)
	if err != nil {
		return nil, err
	}
	entries, _, err := componentEntries(home, projectRoot, d, pins)
	return entries, err
}

func TestLockRepair(t *testing.T) {
	cases := []struct {
		id   string
		c    component
		want string
	}{
		{"pkg", component{User: true}, "gap update pkg"},
		{"--", component{User: true}, "gap update -- --"},
		{"pkg", component{Ref: "v1.2.0"}, "gap pin pkg@v1.2.0"},
		{"--", component{Ref: "main"}, "gap pin -- --@main"},
		{"pkg", component{Ref: "release$CHANNEL"}, "gap pin 'pkg@release$CHANNEL'"},
		{"--", component{Ref: "release$CHANNEL"}, "gap pin -- '--@release$CHANNEL'"},
		{"pkg", component{Ref: "release@team"}, "gap pin pkg@release@team"},
	}
	for _, tc := range cases {
		if got := lockRepair(tc.id, tc.c); got != tc.want {
			t.Errorf("lockRepair(%q, %+v) = %q, want %q", tc.id, tc.c, got, tc.want)
		}
		if spec := strings.TrimPrefix(strings.TrimPrefix(tc.want, "gap pin "), "-- "); !tc.c.User && !strings.HasPrefix(spec, "'") && !validPinSpec(spec) {
			t.Errorf("gap pin rejects its own hint %q", tc.want)
		}
	}
}
