package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/edheltzel/gap/internal/find"
)

// A package set to enabled = false is left out of every sync, and gap update
// must not install its skills either: disabling only skips installation while
// the package stays available to list, update, and remove. An update that finds
// the skill missing currently puts it back.
func TestUpdateDoesNotInstallDisabledPackage(t *testing.T) {
	e := newUtilityEnv(t, declarativeUtility)
	quietStdout(t)
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	config := userConfigFile(e.home)
	write(t, config, strings.Replace(readString(t, config), "[components.util]\n", "[components.util]\nenabled = false\n", 1))
	for _, dir := range skillDirs(e.home, "util-skill") {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := updateUtilities("util"); err != nil {
		t.Fatalf("updating a disabled package: %v", err)
	}
	for _, dir := range skillDirs(e.home, "util-skill") {
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Fatalf("gap update reinstalled %s for a package set to enabled = false: %v", dir, err)
		}
	}
}

// gap search matches an id, a tag, or a description. A query that names one
// field must not also match a different entry just because that word appears
// inside another field's longer word.
func TestSearchMatchesWholeWords(t *testing.T) {
	entries := []catalogEntry{
		{ID: "review", Description: "reviews a diff"},
		{ID: "preview", Description: "shows a plan"},
	}
	var got []string
	for _, e := range searchCatalog(entries, "review") {
		got = append(got, e.ID)
	}
	if strings.Join(got, ",") != "review" {
		t.Fatalf("gap search %q matched %v; a query must match a whole word, not a substring of another id", "review", got)
	}
}

// The skills.sh lock is the user's. Adopting one skill removes only that
// skill's entry; every other entry, its key text, and the file's own formatting
// stay byte for byte. Rewriting the object reorders keys and reformats it.
// Two skills keys name two records. Removing a skill that only the second key
// records must not delete the first key's skill and report success.
func TestDropSkillLockRejectsDuplicateSkillsKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	path := skillLockPath(home)
	original := "{\n  \"skills\": {\"keep\": {\"source\": \"example/keep\"}},\n  \"skills\": {\"drop\": {\"source\": \"example/drop\"}}\n}\n"
	write(t, path, original)
	err := dropSkillLockEntry(home, "drop")
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "skills") {
		t.Fatalf("a lock with two skills keys must be rejected and name %s: %v", path, err)
	}
	if got := readString(t, path); got != original {
		t.Fatalf("the rejected lock was edited:\n got %q\nwant %q", got, original)
	}
}

// The duplicate check has to walk every skills section before it picks one to
// edit. encoding/json keeps the first key, so a skill recorded only there can
// return as soon as that name is found and never see the second section.
func TestDropSkillLockScansDuplicateSkillsBeforeFirstKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	path := skillLockPath(home)
	original := "{\n  \"skills\": {\"only-first\": {\"source\": \"example/first\"}},\n  \"skills\": {\"only-second\": {\"source\": \"example/second\"}}\n}\n"
	write(t, path, original)
	err := dropSkillLockEntry(home, "only-first")
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("a lock with two skills keys must be rejected before removing a first-key skill, and name %s: %v", path, err)
	}
	if got := readString(t, path); got != original {
		t.Fatalf("the rejected lock was edited:\n got %q\nwant %q", got, original)
	}
}

// encoding/json keeps the last repeated key in one object. Removing that skill
// by the first copy and returning success leaves the later copy, so the lock
// still records a skill the install no longer owns. An equivalent escaped key
// is the same name. The path and a duplicate diagnostic are required, and the
// file stays byte for byte.
func TestDropSkillLockRejectsDuplicateSkillInOneObject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	path := skillLockPath(home)
	for _, original := range []string{
		"{\n  \"skills\": {\n    \"keep\": {\"source\": \"example/keep\"},\n    \"drop\": {\"source\": \"example/first\"},\n    \"drop\": {\"source\": \"example/second\"}\n  }\n}\n",
		"{\n  \"skills\": {\n    \"drop\": {\"source\": \"example/first\"},\n    \"keep\": {\"source\": \"example/keep\"},\n    \"drop\": {\"source\": \"example/second\"}\n  }\n}\n",
		"{\n  \"skills\": {\n    \"drop\": {\"source\": \"example/first\"},\n    \"\\u0064rop\": {\"source\": \"example/escaped\"}\n  }\n}\n",
	} {
		write(t, path, original)
		err := dropSkillLockEntry(home, "drop")
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("a repeated skill key must be rejected and name %s: %v\nlock %q", path, err, original)
		}
		if got := readString(t, path); got != original {
			t.Fatalf("the rejected lock was edited:\n got %q\nwant %q", got, original)
		}
	}
}

// gap remove of an unshared global skill edits the skills.sh lock. A lock
// with two skills tables is ambiguous: removing the package's own skill must
// reject it, leave both tables byte for byte, and move nothing first.
func TestRemoveRejectsDuplicateSkillsTables(t *testing.T) {
	e := newUtilityEnv(t, declarativeUtility)
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	path := skillLockPath(e.home)
	original := "{\n  \"skills\": {\"keep-first\": {\"source\": \"example/keep\"}},\n  \"skills\": {\"util-skill\": {\"source\": \"example/util\"}}\n}\n"
	write(t, path, original)
	err := removeUtility("util")
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("removing a package with two skills tables must be rejected and name %s: %v", path, err)
	}
	if got := readString(t, path); got != original {
		t.Fatalf("the rejected lock was rewritten and lost the first skills table:\n got %q\nwant %q", got, original)
	}
	if !e.exists(".agents/skills/util-skill/SKILL.md") {
		t.Fatal("the lock was rejected after the installed skill was already moved")
	}
}

// A valid lock still loses only the removed skill. The other skill, its key
// text, and the surrounding formatting stay byte for byte.
func TestRemoveDropsOnlyItsSkillFromAValidLock(t *testing.T) {
	e := newUtilityEnv(t, declarativeUtility)
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	path := skillLockPath(e.home)
	write(t, path, "{\n  \"version\": 3,\n  \"skills\": {\n    \"keep\": {\"source\": \"example/keep\"},\n    \"util-skill\": {\"source\": \"example/util\"}\n  }\n}\n")
	if err := removeUtility("util"); err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"version\": 3,\n  \"skills\": {\n    \"keep\": {\"source\": \"example/keep\"}\n  }\n}\n"
	if got := readString(t, path); got != want {
		t.Fatalf("removing one skill rewrote the rest of the lock:\n got %q\nwant %q", got, want)
	}
}

// A repeated skill name is invalid even when it is not the skill being
// removed. The scan used to keep looking only at the requested name, so a
// second copy of a different name was skipped and the lock was rewritten.
// A valid lock that simply lacks the requested skill stays untouched.
func TestDropSkillLockRejectsUnrelatedDuplicateSkillKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	path := skillLockPath(home)
	original := "{\n  \"skills\": {\n    \"drop\": {\"source\": \"example/drop\"},\n    \"keep\": {\"source\": \"example/first\"},\n    \"keep\": {\"source\": \"example/second\"}\n  }\n}\n"
	write(t, path, original)
	err := dropSkillLockEntry(home, "drop")
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("a repeated skill key that is not the removal target must be rejected and name %s: %v", path, err)
	}
	if got := readString(t, path); got != original {
		t.Fatalf("the rejected lock was edited:\n got %q\nwant %q", got, original)
	}
	absent := "{\n  \"skills\": {\n    \"keep\": {\"source\": \"example/first\"},\n    \"other\": {\"source\": \"example/other\"}\n  }\n}\n"
	write(t, path, absent)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := dropSkillLockEntry(home, "missing"); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || readString(t, path) != absent {
		t.Fatalf("a valid lock without the requested skill was rewritten: %v", err)
	}
}

// The scan only needs each value's byte span. A later entry whose value is a
// JSON number outside float64 range, such as 1e400, is still valid JSON.
// Decoding it as a float rejects the whole lock and leaves the requested
// skill recorded.
func TestDropSkillLockKeepsOversizedUnrelatedNumber(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	path := skillLockPath(home)
	original := "{\n  \"skills\": {\n    \"drop\": {\"source\": \"example/drop\"},\n    \"keep\": 1e400\n  }\n}\n"
	write(t, path, original)
	if err := dropSkillLockEntry(home, "drop"); err != nil {
		t.Fatalf("an unrelated number outside float64 range must not block removal: %v", err)
	}
	want := "{\n  \"skills\": {\n    \"keep\": 1e400\n  }\n}\n"
	if got := readString(t, path); got != want {
		t.Fatalf("removing one skill changed the oversized number:\n got %q\nwant %q", got, want)
	}
	duplicate := "{\n  \"skills\": {\n    \"keep\": 1e400,\n    \"keep\": {\"source\": \"example/second\"}\n  }\n}\n"
	write(t, path, duplicate)
	err := dropSkillLockEntry(home, "missing")
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("a repeated skill key must still be rejected when its value is an oversized number: %v", err)
	}
	if got := readString(t, path); got != duplicate {
		t.Fatalf("the rejected lock was edited:\n got %q\nwant %q", got, duplicate)
	}
}

func TestAdoptSkillKeepsLockBytes(t *testing.T) {
	home, store := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	write(t, filepath.Join(store, "skills", "same", "SKILL.md"), "pinned\n")
	skillsShInstall(t, home, "same", "pinned\n")
	lock := "{\n  \"version\": 3,\n  \"skills\": {\n    \"unrelated\": {\"source\": \"someone/else\", \"skillFolderHash\": \"abc\"},\n    \"same\": {\"source\": \"a/b\"}\n  },\n  \"dismissed\": {\"x\": true}\n}\n"
	write(t, skillLockPath(home), lock)
	entry := manifestEntry{Source: "github.com/a/b", Skills: []string{"same"}, Path: store, Owner: "ab"}
	if err := adoptSkill(home, entry, "same"); err != nil {
		t.Fatal(err)
	}
	got := readString(t, skillLockPath(home))
	want := "{\n  \"version\": 3,\n  \"skills\": {\n    \"unrelated\": {\"source\": \"someone/else\", \"skillFolderHash\": \"abc\"}\n  },\n  \"dismissed\": {\"x\": true}\n}\n"
	if got != want {
		t.Fatalf("adopting one skill rewrote the skills.sh lock:\ngot  %q\nwant %q", got, want)
	}
}

// With a terminal, drift review asks keep, take source, or skip. Enter submits
// the answer, and an empty answer is not a choice: it must ask again. An empty
// answer currently counts as skip, so one blank line marks the skill skipped
// and makes the sync fail.
func TestDriftEmptyAnswerAsksAgain(t *testing.T) {
	home, store := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(store, "skills", "do-todo", "SKILL.md"), "pinned\n")
	write(t, filepath.Join(skillDirs(home, "do-todo")[0], "SKILL.md"), "edited\n")
	write(t, filepath.Join(skillDirs(home, "do-todo")[1], "SKILL.md"), "edited\n")
	oldIn, oldTerm := os.Stdin, termReady
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("\nt\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	os.Stdin, termReady = r, func() bool { return true }
	t.Cleanup(func() { os.Stdin, termReady = oldIn, oldTerm })
	entry := manifestEntry{Source: "github.com/a/b", Skills: []string{"do-todo"}, Path: store, Owner: "tools"}
	ok, driftErr := checkDrift(home, []manifestEntry{entry})
	if driftErr != nil || !ok {
		t.Fatalf("a blank line before take source must be asked again, not taken as skip: ok=%v err=%v", ok, driftErr)
	}
	if got := readString(t, filepath.Join(skillDirs(home, "do-todo")[0], "SKILL.md")); got != "pinned\n" {
		t.Fatalf("take source never ran; installed copy is %q", got)
	}
}

// Turning every skill off suppresses skill drift and nothing else. A deleted
// checkout stays a missing store when the package also has commands or hooks,
// and a checkout that is present stays ok without naming the skill.
func TestStatusIgnoresMissingStoreWhenOnlySkillsAreOff(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		missing     bool
	}{
		{"commands", "commands = [\"commands/util.md\"]\n", true},
		{"hooks", "hooks.install = \"install.sh\"\n", true},
		{"skills only", "", true},
		{"present", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, repo, remote := t.TempDir(), t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			isolateHarnesses(t)
			write(t, filepath.Join(remote, "skills", "do-todo", "SKILL.md"), "---\nname: do-todo\ndescription: test\n---\n")
			write(t, filepath.Join(remote, "commands", "util.md"), "command\n")
			write(t, filepath.Join(remote, "install.sh"), "#!/bin/sh\nexit 0\n")
			write(t, filepath.Join(remote, "gap-utility.toml"), "schema = \"1\"\nname = \"tools\"\nskills = [\"do-todo\"]\n"+tc.extra)
			commit, tree := commitAll(t, remote)
			write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
			write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.tools]\nrepo = \""+remote+"\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
			if err := writeLock(repo, lockFile{Components: map[string]lockEntryM1{"tools": {Ref: "master", Commit: commit, Tree: tree}}}); err != nil {
				t.Fatal(err)
			}
			readyEnvReviewDistro(t, repo)
			write(t, userConfigFile(home), "[components.tools.skills.do-todo]\nload = \"off\"\n")
			if tc.missing {
				if err := os.RemoveAll(storePath(home, "tools", commit)); err != nil {
					t.Fatal(err)
				}
			} else if _, err := ensureStore(home, component{ID: "tools", Repo: remote, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree}); err != nil {
				t.Fatal(err)
			}
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"status"}) })
			if stderr != "" || strings.Contains(out, "do-todo") || strings.Contains(out, "drift=") {
				t.Fatalf("an off skill must not be reported: exit=%d\n%s%s", code, out, stderr)
			}
			if tc.missing {
				if code == 0 || !strings.Contains(out, "store=missing") {
					t.Fatalf("a deleted checkout stays a missing store: exit=%d\n%s", code, out)
				}
				return
			}
			if code != 0 || !strings.Contains(out, "store=ok") {
				t.Fatalf("a present checkout with every skill off stays ok: exit=%d\n%s", code, out)
			}
		})
	}
}

func TestStatusOmitsSkillTurnedOff(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	isolateHarnesses(t)
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	commit, tree := gitFixture(t, repo, "pinned\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.tools]\nrepo = \""+repo+"\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
	write(t, filepath.Join(repo, "gap.lock"), "")
	if err := writeLock(repo, lockFile{Components: map[string]lockEntryM1{"tools": {Ref: "master", Commit: commit, Tree: tree}}}); err != nil {
		t.Fatal(err)
	}
	readyEnvReviewDistro(t, repo)
	write(t, userConfigFile(home), "[components.tools.skills.do-todo]\nload = \"off\"\n")
	if _, err := ensureStore(home, component{ID: "tools", Repo: repo, Ref: "master"}, lockEntryM1{Ref: "master", Commit: commit, Tree: tree}); err != nil {
		t.Fatal(err)
	}
	var code int
	out, _ := captureStd(t, func() { code = run([]string{"status"}) })
	if code != 0 || strings.Contains(out, "do-todo") || strings.Contains(out, "drift=1") {
		t.Fatalf("a skill set to load = \"off\" must not be reported as drift: exit=%d\n%s", code, out)
	}
}

// gap find searches the skills installed for this machine and the current
// project. A skill whose load is "off" is not installed, so it must not come
// back as a result after the index is rebuilt.
// A selected skill is searchable only where it is installed. Reindex must not
// index it for a scope whose destination has no copy.
func TestReindexSkipsUninstalledSkill(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	for _, dir := range skillDirs(e.home, "do-todo") {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	var code int
	stdout, stderr := captureStd(t, func() { code = run([]string{"reindex", "--no-model"}) })
	if code != 0 {
		t.Fatalf("reindex: exit %d\n%s%s", code, stdout, stderr)
	}
	m := e.manifest(t)
	for _, key := range m.Scopes[find.HomeScope] {
		info := m.Segments[key]
		if info.Pkg == "tools" && info.Chunks > 0 && slices.Contains(info.Skills, "do-todo") {
			t.Fatalf("reindex indexed do-todo in the home scope after its installed copy was removed: %+v", info)
		}
	}
}

func TestFindSkipsSkillTurnedOff(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	write(t, userConfigFile(e.home), "[components.tools.skills.do-todo]\nload = \"off\"\n")
	e.sync(t)
	var code int
	out, _ := captureStd(t, func() { code = run([]string{"find", "pinned"}) })
	if code == 0 && strings.Contains(out, "do-todo") {
		t.Fatalf("gap find returned a skill whose load is \"off\":\n%s", out)
	}
}

// --skill names the skills to install. Two different skills that both match the
// same name is a mistake, not a request for both: the command must stop and
// name them instead of installing the two.
func TestAddRefusesAmbiguousSkillName(t *testing.T) {
	e := newUtilityEnv(t, "")
	if err := os.RemoveAll(filepath.Join(e.remote, "skills", "util-skill")); err != nil {
		t.Fatal(err)
	}
	body := func(name string) string { return "---\nname: " + name + "\ndescription: test\n---\n" }
	write(t, filepath.Join(e.remote, "skills", "alpha", "SKILL.md"), body("Web Design"))
	write(t, filepath.Join(e.remote, "skills", "beta", "SKILL.md"), body("web design"))
	commitAll(t, e.remote)
	err := runAdd(addGlobalArgs(e.remote, "--skill", "web-design"))
	for _, dir := range skillDirs(e.home, "web-design") {
		if _, statErr := os.Lstat(dir); !os.IsNotExist(statErr) {
			t.Fatalf("an ambiguous --skill installed %s instead of stopping", dir)
		}
	}
	if err == nil {
		t.Fatal("--skill web-design installed both skills that match that name")
	}
	for _, name := range []string{"Web Design", "web-design"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("the refusal must name both matching skills, got: %v", err)
		}
	}
}

// A drifted skill is one the user edited. gap restore replaces only those, and
// it says when nothing needs repair. A skill that was never installed is
// missing, not drifted, so a restore of a clean machine must report nothing to
// restore and must not create it.
func TestRestoreLeavesMissingSkill(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	commit, tree := gitFixture(t, repo, "pinned\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.tools]\nrepo = \""+repo+"\"\nref = \"master\"\nnames = [\"do-todo\"]\n")
	if err := writeLock(repo, lockFile{Components: map[string]lockEntryM1{"tools": {Ref: "master", Commit: commit, Tree: tree}}}); err != nil {
		t.Fatal(err)
	}
	readyEnvReviewDistro(t, repo)
	var code int
	out, _ := captureStd(t, func() { code = run([]string{"restore"}) })
	if code != 0 || !strings.Contains(out, "Nothing to restore") {
		t.Fatalf("restore of a machine with no installed skills must report nothing to restore: exit=%d\n%s", code, out)
	}
	for _, dir := range skillDirs(home, "do-todo") {
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Fatalf("restore installed %s, which was missing rather than drifted", dir)
		}
	}
}

// helpText is the text a newcomer reads from `gap <args...>`, help and errors together.
func helpText(t *testing.T, args ...string) string {
	t.Helper()
	buf := new(bytes.Buffer)
	cmd := rootCmd()
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)
	_ = cmd.Execute()
	return buf.String()
}

func indexOf(s, sub string) int {
	return strings.Index(s, sub)
}

// S1: gap search is how a newcomer finds a skill. Its help must say it searches
// skills.sh, and a query must print a gap add line for a skill, not only a package.
func TestSearchHelpAndResultsNameSkills(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "search", "--help")
		if !strings.Contains(help, "skills.sh") {
			t.Fatalf("S1: gap search --help must say it searches skills.sh:\n%s", help)
		}
	})
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("q")
		if gotQuery != "web design" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"skills":[{"id":"vercel-labs/agent-skills/web-design-guidelines","source":"vercel-labs/agent-skills","skillId":"web-design-guidelines","name":"Web Design Guidelines","installs":100}]}`))
	}))
	t.Cleanup(srv.Close)
	old := skillSearchURL
	skillSearchURL = srv.URL
	t.Cleanup(func() { skillSearchURL = old })
	var code int
	stdout, stderr := captureStd(t, func() { code = run([]string{"search", "web design"}) })
	hits, err := searchSkills(context.Background(), "web design", 20)
	if err != nil || gotQuery != "web design" || len(hits) != 1 || hits[0].Source != "vercel-labs/agent-skills" || hits[0].Skill != "web-design-guidelines" {
		t.Fatalf("S1: `gap search` must ask the skills.sh stub for %q and the stub must return vercel-labs/agent-skills web-design-guidelines, got query %q hits %+v: %v", "web design", gotQuery, hits, err)
	}
	if code != 0 || !strings.Contains(stdout, "gap add vercel-labs/agent-skills --skill web-design-guidelines") {
		t.Fatalf("S1: `gap search %q` must print `gap add vercel-labs/agent-skills --skill web-design-guidelines`, got %d:\n%s%s", "web design", code, stdout, stderr)
	}
}

// S2: a skills.sh page URL is a skill the newcomer already found. The refusal
// must hand back the gap add command for that owner, repo, and skill.
func TestSkillsShURLPrintsAddCommand(t *testing.T) {
	const page = "https://skills.sh/vercel-labs/agent-skills/web-design"
	_, err := parseSkillSource(page, "/cwd")
	if err == nil || !strings.Contains(err.Error(), "gap add vercel-labs/agent-skills --skill web-design") {
		t.Fatalf("S2: the error for %s must contain `gap add vercel-labs/agent-skills --skill web-design`: %v", page, err)
	}
}

// S5: the first screen must point at adding a skill before it points at sync,
// because sync on a fresh home installs nothing.
func TestFirstScreenNamesAddBeforeSync(t *testing.T) {
	help := helpText(t, "--help")
	addAt, syncAt := indexOf(help, "gap add"), indexOf(help, "gap sync")
	if addAt < 0 || syncAt < 0 || addAt > syncAt {
		t.Fatalf("S5: gap --help must name `gap add` before `gap sync` (add at %d, sync at %d):\n%s", addAt, syncAt, help)
	}
}

// S6: adoption of an existing skills.sh copy is invisible. gap add --help must
// say it happens, and the drift line must name gap restore instead of "take".
func TestAddHelpAndDriftNameSkillsSh(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "add", "--help")
		if !strings.Contains(help, "skills.sh") {
			t.Fatalf("S6: gap add --help must say what happens to an existing skills.sh copy:\n%s", help)
		}
	})
	home, store := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	write(t, filepath.Join(store, "skills", "do-todo", "SKILL.md"), "pinned\n")
	write(t, filepath.Join(skillDirs(home, "do-todo")[0], "SKILL.md"), "edited\n")
	write(t, skillLockPath(home), `{"skills":{"do-todo":{"source":"owner/tools"}}}`)
	entry := manifestEntry{Source: "github.com/a/b", Skills: []string{"do-todo"}, Path: store, Owner: "tools"}
	_, stderr := captureStd(t, func() { _, _ = checkDrift(home, []manifestEntry{entry}) })
	if !strings.Contains(stderr, "gap restore") {
		t.Fatalf("S6: the skills.sh drift line must name `gap restore`:\n%s", stderr)
	}
}

// S7: two install layouts share one name. gap add --help must show both folders
// and the id --agent accepts.
func TestAddHelpListsSkillFolders(t *testing.T) {
	help := helpText(t, "add", "--help")
	for _, want := range []string{"~/.agents/skills", "~/.claude/skills", "claude-code"} {
		if !strings.Contains(help, want) {
			t.Fatalf("S7: gap add --help must list %s next to the other skill folders and the --agent id:\n%s", want, help)
		}
	}
}

// S9: "drift" is undefined where it appears. The prompt must show the path and
// name gap restore, and gap status --help must say what drift means.
func TestDriftPromptAndStatusHelp(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "status", "--help")
		if !strings.Contains(help, "differs from the locked version") {
			t.Fatalf("S9: gap status --help must explain drift as `differs from the locked version`:\n%s", help)
		}
	})
	home, store := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(store, "skills", "do-todo", "SKILL.md"), "pinned\n")
	write(t, filepath.Join(skillDirs(home, "do-todo")[0], "SKILL.md"), "edited\n")
	write(t, filepath.Join(skillDirs(home, "do-todo")[1], "SKILL.md"), "edited\n")
	oldIn, oldTerm := os.Stdin, termReady
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("s\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	os.Stdin, termReady = r, func() bool { return true }
	t.Cleanup(func() { os.Stdin, termReady = oldIn, oldTerm })
	entry := manifestEntry{Source: "github.com/a/b", Skills: []string{"do-todo"}, Path: store, Owner: "tools"}
	stdout, _ := captureStd(t, func() { _, _ = checkDrift(home, []manifestEntry{entry}) })
	dest := skillDirs(home, "do-todo")[0]
	prompt := ""
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "[k]") {
			prompt = line
			break
		}
	}
	if !strings.Contains(prompt, dest) || !strings.Contains(prompt, "gap restore") {
		t.Fatalf("S9: the drift prompt itself must contain the destination %s and `gap restore`:\n%s", dest, prompt)
	}
}

// S10: gap remove takes the whole package out of every project. Its help must
// say so, and an unknown id must point at gap list in the human error.
func TestRemoveHelpAndUnknownID(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "remove", "--help")
		if !strings.Contains(help, "every project") {
			t.Fatalf("S10: gap remove --help must say it removes the package from every project:\n%s", help)
		}
	})
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	isolateHarnesses(t)
	stdout, stderr := captureStd(t, func() { _ = run([]string{"remove", "nosuch"}) })
	if !strings.Contains(stdout+stderr, "gap list") {
		t.Fatalf("S10: `gap remove nosuch` must print `gap list`:\nstdout: %s\nstderr: %s", stdout, stderr)
	}
}

// S11: a local folder is locked at a commit, which --help never says. The error
// for a folder outside git already names git (add.go), so only the help is a hole.
func TestAddHelpAndLocalFolder(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "add", "--help")
		if !strings.Contains(help, "current commit") {
			t.Fatalf("S11: gap add --help must say a local folder is locked at its current commit:\n%s", help)
		}
	})
	t.Run("git", func(t *testing.T) {
		home, dir := t.TempDir(), t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_STATE_HOME", "")
		t.Chdir(home)
		var code int
		out, errOut := captureStd(t, func() { code = run([]string{"add", dir}) })
		if code == 0 || !strings.Contains(out+errOut, "is not inside a git repository") {
			t.Fatalf("S11: `gap add %s` must exit non-zero and say it is not inside a git repository, got %d:\n%s%s", dir, code, out, errOut)
		}
		entries, err := os.ReadDir(home)
		if err != nil || len(entries) != 0 {
			t.Fatalf("S11: `gap add` of a folder outside git wrote into the throwaway home %s: %v", home, entries)
		}
	})
}

// S12: gap find only searches installed skills, and only after gap reindex,
// which the first screen hides. The no-index message must point at gap search,
// and gap --help must list reindex.
func TestFindNoIndexAndHelp(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "--help")
		if !strings.Contains(help, "reindex") {
			t.Fatalf("S12: gap --help must list reindex:\n%s", help)
		}
	})
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	isolateHarnesses(t)
	if _, err := git(home, "init", "-q", "-b", "master"); err != nil {
		t.Fatal(err)
	}
	t.Chdir(home)
	stdout, stderr := captureStd(t, func() { _ = run([]string{"find", "review my PR"}) })
	if !strings.Contains(stdout+stderr, "gap search") {
		t.Fatalf("S12: `gap find` with no index must print `gap search`:\nstdout: %s\nstderr: %s", stdout, stderr)
	}
}

// S13: the file says components and the manifest says gap-utility.toml, while
// the newcomer is told the word is package. gap help concepts must join them.
func TestConceptsJoinsFileWords(t *testing.T) {
	help := helpText(t, "help", "concepts")
	for _, legend := range []string{"components` and `utilities` mean package", "gap-utility.toml` is the package file"} {
		if !strings.Contains(help, legend) {
			t.Fatalf("S13: gap help concepts must say `%s`:\n%s", legend, help)
		}
	}
}

// S14: a missing skill name lists the names and stops, with no copy-paste
// command, and gap add --help never says that -y installs every skill.
func TestMissingSkillPrintsAddLine(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		help := helpText(t, "add", "--help")
		entry := ""
		for _, line := range strings.Split(help, "\n") {
			if strings.Contains(line, "--yes") {
				entry = line
				break
			}
		}
		if !strings.Contains(entry, "-y") || !strings.Contains(entry, "installs every skill") {
			t.Fatalf("S14: the -y entry in gap add --help must say -y installs every skill:\n%s", entry)
		}
	})
	e := newUtilityEnv(t, "")
	if err := os.Remove(filepath.Join(e.remote, utilityManifestName)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(e.remote, "skills", "util-skill")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.remote, "skills", "web-design-guidelines", "SKILL.md"), "---\nname: web-design-guidelines\ndescription: test\n---\n")
	commitAll(t, e.remote)
	err := runAdd(addGlobalArgs(e.remote, "--skill", "web-design"))
	want := skillRetryLine(e.remote, "web-design-guidelines")
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("S14: the error for --skill web-design must contain %q: %v", want, err)
	}
}

// A skill name comes from the repository's SKILL.md. The retry line is meant
// to be pasted, so a name with a space or a shell metacharacter must arrive as
// one argument. A raw join runs the metacharacter before gap add sees it.
func TestMissingSkillRetryLineIsOneArgument(t *testing.T) {
	e := newUtilityEnv(t, "")
	if err := os.Remove(filepath.Join(e.remote, utilityManifestName)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(e.remote, "skills", "util-skill")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.remote, "skills", "web design", "SKILL.md"), "---\nname: \"web design; touch pwned\"\ndescription: test\n---\n")
	write(t, filepath.Join(e.remote, "skills", "review", "SKILL.md"), "---\nname: \"-review\"\ndescription: test\n---\n")
	write(t, filepath.Join(e.remote, "skills", "equals", "SKILL.md"), "---\nname: \"=git\"\ndescription: test\n---\n")
	write(t, filepath.Join(e.remote, "skills", "slash", "SKILL.md"), "---\nname: \"trail\\\\\"\ndescription: test\n---\n")
	commitAll(t, e.remote)
	err := runAdd(addGlobalArgs(e.remote, "--skill", "missing"))
	if err == nil {
		t.Fatal("a missing skill installed instead of stopping")
	}
	shells := []string{"sh"}
	if _, err := exec.LookPath("zsh"); err == nil {
		shells = append(shells, "zsh")
	}
	for _, skill := range []string{"web design; touch pwned", "-review", "=git", `trail\`} {
		line := retryLineOf(t, err.Error(), skill)
		want := skillRetryArgs(e.remote, skill)
		for _, shell := range shells {
			if got := pastedArgs(t, shell, line); !slices.Equal(got, want) {
				t.Fatalf("pasting the printed retry for %q in %s parsed as %q, want %q", skill, shell, got, want)
			}
		}
		if _, lookErr := exec.LookPath("fish"); lookErr == nil {
			fishLine := fishRetryLine(e.remote, skill)
			if got := pastedArgs(t, "fish", fishLine); !slices.Equal(got, want) {
				t.Fatalf("pasting the fish retry %q for %q parsed as %q, want %q (printed %q)", fishLine, skill, got, want, line)
			}
		}
	}
}

// retryLineOf returns the whole printed gap add line that names skill, so the
// paste test runs the line the user sees rather than one built beside it.
func retryLineOf(t *testing.T, msg, skill string) string {
	t.Helper()
	args := skillRetryArgs("placeholder", skill)
	tail := retryQuote(args[len(args)-1])
	found := ""
	for _, line := range strings.Split(msg, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "gap 'add' ") && strings.HasSuffix(line, tail) {
			found = line
		}
	}
	if found == "" {
		t.Fatalf("the error has no retry line for %q:\n%s", skill, msg)
	}
	return found
}

// pastedArgs runs line under a gap stand-in and returns the arguments the
// shell actually handed it, so a metacharacter in the line shows up here.
func pastedArgs(t *testing.T, shell, line string) []string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	write(t, src, "package main\nimport (\n\"fmt\"\n\"os\"\n)\nfunc main() { for _, a := range os.Args[1:] { fmt.Println(a) } }\n")
	bin := filepath.Join(dir, "gap")
	if out, err := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("building the gap stand-in: %v\n%s", err, out)
	}
	cmd := exec.Command(shell, "-c", strings.Replace(line, "gap ", shellQuote(bin)+" ", 1))
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pasting %q as %q: %v\n%s", line, cmd.Args, err, out)
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n")
}

// S15: a misspelled skill query with no skills.sh hit must say so and point at
// the next step, through the real CLI rather than the catalog helper.
func TestHumanSearchPrintsHint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"skills":[]}`))
	}))
	t.Cleanup(srv.Close)
	old := skillSearchURL
	skillSearchURL = srv.URL
	t.Cleanup(func() { skillSearchURL = old })
	var code int
	stdout, stderr := captureStd(t, func() { code = run([]string{"search", "revieew"}) })
	out := stdout + stderr
	if code == 0 || !strings.Contains(out, "No skill matches") || !strings.Contains(out, "gap search") || !strings.Contains(out, "no query") {
		t.Fatalf("S15: `gap search revieew` must exit non-zero and print the did-you-mean next step to run `gap search` with no query:\n%s", out)
	}
}

// S4: an unknown flag is a typo, not a source. The command must stop and name
// the real flag instead of treating the next word as the package.
func TestAddUnknownFlagNamesSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Chdir(home)
	var code int
	stdout, stderr := captureStd(t, func() { code = run([]string{"add", "--skil", "foo", "owner/repo"}) })
	out := stdout + stderr
	if code == 0 || !strings.Contains(out, "--skill") {
		t.Fatalf("S4: `gap add --skil foo owner/repo` must exit non-zero and its output must contain `--skill`, got %d:\n%s", code, out)
	}
}
