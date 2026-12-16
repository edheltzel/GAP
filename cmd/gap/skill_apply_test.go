package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectoryApplyMixed(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, head := addExternalExample(t, e, false)
	_, gitHead := trackedExample(t, base)
	write(t, filepath.Join(base, "unknown", "SKILL.md"), dirSkillText)
	b := testBatch(t, e, base, directoryOptions{})
	changes := batchChanges(t, b)
	assertAction(t, changes, "local", "update")
	assertAction(t, changes, "util-skill", "update")
	assertAction(t, changes, "unknown", "skipped")
	b.apply(changes)
	for _, p := range []string{"local", "util-skill"} {
		assertAction(t, changes, p, "updated")
	}
	dest := filepath.Join(base, "local")
	if dirGit(t, dest, "rev-parse", "HEAD") != gitHead || dirGit(t, dest, "branch", "--show-current") != "release" || dirGit(t, dest, "status", "--porcelain") != "" {
		t.Fatal("checkout did not fast-forward cleanly")
	}
	raw := readString(t, path)
	if !strings.Contains(raw, head) || !strings.Contains(raw, `"other": {"source":"x/y"}`) || readString(t, filepath.Join(base, "util-skill", "more")) != "v2" {
		t.Fatal(raw)
	}
	again := batchChanges(t, testBatch(t, e, base, directoryOptions{}))
	for _, p := range []string{"local", "util-skill"} {
		assertAction(t, again, p, "current")
	}
}
func TestDirectoryApplyEdited(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, true)
	old := readString(t, path)
	file := filepath.Join(base, "util-skill", "extra")
	write(t, file, "mine")
	b := testBatch(t, e, base, directoryOptions{force: true})
	changes := batchChanges(t, b)
	write(t, file, "later")
	b.apply(changes)
	assertAction(t, changes, "util-skill", "failed")
	if readString(t, file) != "later" || readString(t, path) != old {
		t.Fatal("edit overwritten")
	}
	changes = batchChanges(t, b)
	b.apply(changes)
	c := assertAction(t, changes, "util-skill", "updated")
	if readString(t, filepath.Join(c.backup, "extra")) != "later" {
		t.Fatal("lost backup")
	}
}
func TestDirectoryApplyBackupFailure(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, true)
	old := readString(t, path)
	file := filepath.Join(base, "util-skill", "extra")
	write(t, file, "mine")
	write(t, filepath.Join(e.home, ".gap", "backups"), "occupied")
	b := testBatch(t, e, base, directoryOptions{force: true})
	changes := batchChanges(t, b)
	b.apply(changes)
	assertAction(t, changes, "util-skill", "failed")
	if readString(t, file) != "mine" || readString(t, path) != old {
		t.Fatal("edit overwritten")
	}
}
func TestDirectoryApplyGAP(t *testing.T) {
	for _, mode := range []string{"normal", "strict", "shared"} {
		t.Run(mode, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			quietStdout(t)
			args := []string{e.remote, "-p", "-y", "-a", "codex"}
			if err := runAdd(args); err != nil {
				t.Fatal(err)
			}
			other := t.TempDir()
			if mode == "shared" {
				commitAll(t, e.repo)
				dirGit(t, e.repo, "update-ref", "refs/remotes/origin/master", "HEAD")
				dirGit(t, e.repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
				t.Chdir(other)
				if err := runAdd(args); err != nil {
					t.Fatal(err)
				}
				t.Chdir(e.project)
			}
			path := filepath.Join(userConfigDir(e.home), "gap.lock")
			old := readString(t, path)
			write(t, filepath.Join(e.remote, "skills", "util-skill", "next"), "latest")
			head, _ := commitAll(t, e.remote)
			base := filepath.Join(e.project, ".agents", "skills")
			b := testBatch(t, e, base, directoryOptions{strict: mode == "strict"})
			changes := batchChanges(t, b)
			b.apply(changes)
			if mode == "shared" {
				assertAction(t, changes, "util-skill", "skipped")
			} else {
				assertAction(t, changes, "util-skill", "updated")
				if readString(t, filepath.Join(base, "util-skill", "next")) != "latest" {
					t.Fatal("update missing")
				}
			}
			if mode == "normal" {
				if !strings.Contains(readString(t, path), head) {
					t.Fatal("new commit missing")
				}
				assertAction(t, batchChanges(t, testBatch(t, e, base, directoryOptions{})), "util-skill", "current")
				return
			}
			if readString(t, path) != old {
				t.Fatal("shared or strict lock moved")
			}
			roots := []string{e.project}
			if mode == "shared" {
				roots = append(roots, other)
			}
			for _, root := range roots {
				t.Chdir(root)
				if mode == "shared" {
					if code := run([]string{"sync", "--only", "remote"}); code != 0 {
						t.Fatalf("sync exit %d", code)
					}
				}
				if err := restoreAll("remote"); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(root, ".agents", "skills", "util-skill", "next")); !os.IsNotExist(err) {
					t.Fatal("older lock was not respected")
				}
			}
		})
	}
}
func TestDirectoryAdopt(t *testing.T) {
	for _, scope := range []string{"home", "project"} {
		t.Run(scope, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			base, path, _ := addExternalExample(t, e, scope == "project")
			b := testBatch(t, e, base, directoryOptions{adopt: []string{"util-skill"}})
			changes := batchChanges(t, b)
			b.apply(changes)
			assertAction(t, changes, "util-skill", "adopted")
			if scope == "project" {
				state, err := readState(e.home)
				if err != nil {
					t.Fatal(err)
				}
				names, err := gapSkills(e.home, state)
				if err != nil || len(names) != 0 {
					t.Fatalf("project adoption would uninstall global skills %v: %v", names, err)
				}
			}
			raw := readString(t, path)
			if strings.Contains(raw, "util-skill") || !strings.Contains(raw, "other") {
				t.Fatal(raw)
			}
			if err := restoreAll("adopt-util-skill"); err != nil {
				t.Fatal(err)
			}
			changes = batchChanges(t, testBatch(t, e, base, directoryOptions{}))
			assertAction(t, changes, "util-skill", "update")
		})
	}
}

func TestDirectoryAdoptInterrupted(t *testing.T) {
	if home := os.Getenv("GAP_TEST_INTERRUPTED_ADOPTION"); home != "" {
		e := &utilityEnv{home: home, repo: os.Getenv("GAP_TEST_ADOPT_REPO"), project: os.Getenv("GAP_TEST_ADOPT_PROJECT")}
		b := testBatch(t, e, filepath.Join(home, ".agents", "skills"), directoryOptions{adopt: []string{"util-skill"}})
		b.afterWrite = func(i int) {
			if i == 2 {
				os.Exit(72)
			}
		}
		b.apply(batchChanges(t, b))
		t.Fatal("adoption didn't reach ownership change")
	}
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, false)
	before := readString(t, path)
	cmd := exec.Command(os.Args[0], "-test.run=^TestDirectoryAdoptInterrupted$")
	cmd.Env = append(os.Environ(), "GAP_TEST_INTERRUPTED_ADOPTION="+e.home, "GAP_TEST_ADOPT_REPO="+e.repo, "GAP_TEST_ADOPT_PROJECT="+e.project)
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 72 {
		t.Fatalf("%s: %v", out, err)
	}
	if err := recoverLocalChanges(e.home, false); err != nil {
		t.Fatal(err)
	}
	if readString(t, path) != before || e.exists(".config/gap/gap.toml") || e.exists(".config/gap/gap.lock") || e.exists(".gap/state.json") {
		t.Fatal("partial adoption survived recovery")
	}
	assertAction(t, batchChanges(t, testBatch(t, e, base, directoryOptions{})), "util-skill", "update")
}

func TestDirectoryApplyRename(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, true)
	old := filepath.Join(base, "util-skill")
	hash, err := skillsComputedHash(old)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(base, "alias")
	if err := os.Rename(old, dest); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dest, "SKILL.md")
	write(t, file, setFrontmatterName(readString(t, file), "alias"))
	renamed, err := skillsComputedHash(dest)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(readString(t, path), `"util-skill":{`, `"alias":{"skillName":"util-skill",`, 1)
	write(t, path, strings.Replace(raw, hash, renamed, 1))
	b := testBatch(t, e, base, directoryOptions{})
	changes := batchChanges(t, b)
	b.apply(changes)
	assertAction(t, changes, "alias", "updated")
	got, err := skillsComputedHash(dest)
	if err != nil || !strings.Contains(readString(t, path), got) || !strings.Contains(readString(t, file), "name: alias") {
		t.Fatal("renamed installation or hash lost")
	}
}

func TestDirectoryApplySeparateCopy(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, false)
	before := strings.Replace(readString(t, path), `"util-skill":{`, `"util-skill":{"installMode":"copy",`, 1)
	write(t, path, before)
	write(t, filepath.Join(e.home, ".claude", "skills", "util-skill", "SKILL.md"), dirSkillText)
	for _, opts := range []directoryOptions{{force: true}, {adopt: []string{"util-skill"}, dryRun: true}} {
		c := assertAction(t, batchChanges(t, testBatch(t, e, base, opts)), "util-skill", "skipped")
		if !strings.Contains(c.reason, "shared") || readString(t, path) != before {
			t.Fatal(c.reason)
		}
	}
}

func TestDirectoryApplyRegisteredName(t *testing.T) {
	e := newUtilityEnv(t, "")
	quietStdout(t)
	write(t, filepath.Join(e.remote, "skills", "demo", "SKILL.md"), dirSkillText)
	commitAll(t, e.remote)
	if err := runAdd([]string{e.remote, "-g", "-y", "-a", "codex", "-s", "util-skill"}); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(e.home, ".agents", "skills")
	file := filepath.Join(base, "util-skill", "SKILL.md")
	write(t, file, dirSkillText)
	write(t, filepath.Join(e.remote, "skills", "demo", "SKILL.md"), dirSkillText+"new")
	commitAll(t, e.remote)
	b := testBatch(t, e, base, directoryOptions{})
	changes := batchChanges(t, b)
	b.apply(changes)
	assertAction(t, changes, "util-skill", "skipped")
	if readString(t, file) != dirSkillText {
		t.Fatal("edited skill was replaced by another source")
	}
}

func TestDirectoryApplyTrackingMapping(t *testing.T) {
	e := newUtilityEnv(t, "")
	base := filepath.Join(e.home, ".agents", "skills")
	if err := os.MkdirAll(base, 0755); err != nil {
		t.Fatal(err)
	}
	remote, head := trackedExample(t, base)
	dest := filepath.Join(base, "local")
	dirGit(t, remote, "branch", "stable", "HEAD^")
	dirGit(t, dest, "config", "remote.origin.fetch", "+refs/heads/release:refs/remotes/origin/stable")
	dirGit(t, dest, "update-ref", "refs/remotes/origin/stable", "HEAD")
	write(t, skillLockPath(e.home), "{bad")
	out := directoryCLI(t, e, 0, "--global")
	if dirGit(t, dest, "rev-parse", "HEAD") != head || dirGit(t, dest, "rev-parse", "@{u}") != head {
		t.Fatal(out)
	}
	write(t, filepath.Join(remote, "nested", "SKILL.md"), dirSkillText)
	commitAll(t, remote)
	out = directoryCLI(t, e, 1, "--global")
	if !strings.Contains(out, "nested") || dirGit(t, dest, "rev-parse", "HEAD") != head {
		t.Fatal(out)
	}
}

func TestDirectoryOriginURL(t *testing.T) {
	t.Setenv("GH_HOST", "enterprise.example")
	for _, ref := range []string{"release", "v1.0.1", strings.Repeat("a", 40)} {
		o := skillOrigin{record: directoryRecord{lockEntry: lockEntry{Source: "owner/repo", SourceURL: "https://github.com/owner/repo/tree/" + ref + "/skills/demo"}}}
		if err := o.githubRecord(); err != nil || len(o.treeTails) != 1 || o.treeTails[0] != ref+"/skills/demo" || o.remote != "github.com/owner/repo" {
			t.Fatalf("%+v %v", o, err)
		}
		o.ref = "other"
		if err := o.githubRecord(); err == nil {
			t.Fatal("ignored conflicting selector")
		}
	}
}

func TestDirectoryApplyPermissions(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, _, _ := addExternalExample(t, e, false)
	dir := filepath.Join(base, "util-skill")
	if err := os.Chmod(dir, os.ModeSticky|0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0755) })
	b := testBatch(t, e, base, directoryOptions{force: true})
	rows := batchChanges(t, b)
	b.apply(rows)
	c := assertAction(t, rows, "util-skill", "updated")
	st, err := os.Stat(c.backup)
	if err != nil || st.Mode()&(os.ModePerm|os.ModeSticky) != os.ModeSticky|0555 {
		t.Fatalf("backup permissions %v %v", st, err)
	}
	if err := os.Chmod(c.backup, 0755); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryAdoptLinked(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, _, _ := addExternalExample(t, e, false)
	link := filepath.Join(e.home, ".claude", "skills", "util-skill")
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "util-skill"), link); err != nil {
		t.Fatal(err)
	}
	directoryCLI(t, e, 0, "--global", "--adopt", "util-skill")
	if err := removeUtility("adopt-util-skill"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatal("orphan link", err)
	}
}

func TestDirectoryOriginHashOnly(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, _ := addExternalExample(t, e, false)
	directoryCLI(t, e, 0, "--global")
	raw := readString(t, path)
	start := strings.Index(raw, `"commit":`)
	end := strings.Index(raw[start:], ",")
	raw = raw[:start] + raw[start+end+1:]
	write(t, path, raw)
	write(t, filepath.Join(e.remote, "outside"), "other")
	commitAll(t, e.remote)
	if out := directoryCLI(t, e, 0, "--global"); !strings.Contains(out, "1 current") || readString(t, path) != raw {
		t.Fatal(out)
	}
	write(t, filepath.Join(base, "util-skill", "more"), "edited")
	write(t, filepath.Join(e.remote, "skills", "util-skill", "more"), "v3")
	commitAll(t, e.remote)
	if out := directoryCLI(t, e, 1, "--global"); !strings.Contains(out, "local changes") {
		t.Fatal(out)
	}
	if out := directoryCLI(t, e, 0, "--global", "--force"); !strings.Contains(out, "backup:") || readString(t, filepath.Join(base, "util-skill", "more")) != "v3" {
		t.Fatal(out)
	}
	write(t, filepath.Join(base, "util-skill", "gap.lock"), "foreign")
	if out := directoryCLI(t, e, 1, "--global", "--no-lock"); !strings.Contains(out, "no verified") {
		t.Fatal(out)
	}
}

func TestDirectoryAdoptOldManifest(t *testing.T) {
	e := newUtilityEnv(t, `schema = "1"
name = "util"
skills = []
`)
	_, path, _ := addExternalExample(t, e, false)
	raw := readString(t, path)
	if err := os.Remove(filepath.Join(e.remote, utilityManifestName)); err != nil {
		t.Fatal(err)
	}
	commitAll(t, e.remote)
	out := directoryCLI(t, e, 1, "--global", "--adopt", "util-skill")
	if !strings.Contains(out, "lifecycle") || readString(t, path) != raw {
		t.Fatal(out)
	}
}

func TestDirectoryOriginTreeSelector(t *testing.T) {
	e := newUtilityEnv(t, "")
	dirGit(t, e.remote, "branch", "release")
	dirGit(t, e.remote, "tag", "release/v1")
	o := skillOrigin{treeTails: []string{"release/v1/skills/demo"}}
	if err := o.resolveTreeURL(e.home, e.remote); err == nil {
		t.Fatal("ambiguous branch and tag accepted")
	}
	o.record.SkillPath = "skills/demo/SKILL.md"
	if err := o.resolveTreeURL(e.home, e.remote); err == nil {
		t.Fatal("fixed tag accepted")
	}
	dirGit(t, e.remote, "branch", "topic/new")
	o.treeTails = []string{"topic/new/skills/demo"}
	if err := o.resolveTreeURL(e.home, e.remote); err != nil || o.ref != "topic/new" || o.sub != "skills/demo" {
		t.Fatal(o, err)
	}
	constrained := skillOrigin{record: directoryRecord{lockEntry: lockEntry{Source: "owner/repo#topic", SourceURL: "https://github.com/owner/repo/tree/topic/new/skills/demo"}}}
	if err := constrained.githubRecord(); err != nil {
		t.Fatal(err)
	}
	if err := constrained.resolveTreeURL(e.home, e.remote); err == nil {
		t.Fatal("ignored explicit source fragment")
	}
	for _, tc := range []struct{ source, url string }{
		{"owner/repo/new/skills/demo", "topic#topic/new"},
		{"owner/repo", "refs/heads/release/skills/demo#refs/heads/release"},
	} {
		dirGit(t, e.remote, "update-ref", "refs/heads/refs/heads/release", "HEAD")
		bad := skillOrigin{record: directoryRecord{lockEntry: lockEntry{Source: tc.source, SourceURL: "https://github.com/owner/repo/tree/" + tc.url}}}
		if err := bad.githubRecord(); err == nil && bad.resolveTreeURL(e.home, e.remote) == nil {
			t.Fatalf("accepted conflicting selector: %s", tc.url)
		}
	}
}

func TestDirectoryOriginClaimAndSymref(t *testing.T) {
	e := newUtilityEnv(t, "")
	base := filepath.Join(e.home, ".agents", "skills")
	if err := os.MkdirAll(base, 0755); err != nil {
		t.Fatal(err)
	}
	trackedExample(t, base)
	write(t, skillLockPath(e.home), `{"version":3,"skills":{"other":{},"other":{}}}`)
	if out := directoryCLI(t, e, 0, "--global", "--dry-run"); !strings.Contains(out, "1 to update") {
		t.Fatal(out)
	}
	write(t, skillLockPath(e.home), `{"version":5,"skills":{"local":{}}}`)
	if out := directoryCLI(t, e, 1, "--global"); !strings.Contains(out, "unsupported") {
		t.Fatal(out)
	}
	dir := filepath.Join(base, "local")
	dirGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	dirGit(t, dir, "symbolic-ref", "refs/remotes/origin/release", "refs/remotes/origin/main")
	if out := directoryCLI(t, e, 1, "--global", "--no-lock"); !strings.Contains(out, "symbolic") {
		t.Fatal(out)
	}
}

func TestDirectoryApplyEveLink(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, _, _ := addExternalExample(t, e, true)
	link := filepath.Join(e.project, "agent", "skills", "util-skill")
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "util-skill"), link); err != nil {
		t.Fatal(err)
	}
	directoryCLI(t, e, 0, "--project")
	if readString(t, filepath.Join(link, "more")) != "v2" {
		t.Fatal("alias not preserved")
	}
}

func TestDirectoryApplyEveBaseline(t *testing.T) {
	e := newUtilityEnv(t, "")
	quietStdout(t)
	file := filepath.Join(e.remote, "skills", "util-skill", "SKILL.md")
	text := "---\nname: util-skill\ndescription: test\nunsupported: ignored\n---\n"
	write(t, file, text)
	commitAll(t, e.remote)
	if err := runAdd([]string{e.remote, "-p", "-y", "-a", "eve"}); err != nil {
		t.Fatal(err)
	}
	base := agentBaseDir("eve", false, e.project, "", currentAgentEnv())
	dest := filepath.Join(base, "util-skill", "SKILL.md")
	if strings.Contains(readString(t, dest), "unsupported") {
		t.Fatal("expected transformed Eve metadata")
	}
	write(t, file, text+"new")
	commitAll(t, e.remote)
	if out := directoryCLI(t, e, 0, "--path", base, "--no-lock"); !strings.Contains(readString(t, dest), "new") {
		t.Fatal(out)
	}
}

func TestDirectoryOriginRootAndQualifiedRefs(t *testing.T) {
	e := newUtilityEnv(t, "")
	dirGit(t, e.remote, "branch", "main")
	dirGit(t, e.remote, "branch", "release")
	dirGit(t, e.remote, "tag", "release")
	for _, tc := range []struct{ selector, ref, want, sub string }{
		{"main#release", "", "", ""},
		{"main#main", "", "main", ""},
		{"main", "", "main", ""},
		{"main#refs/heads/main", "main", "refs/heads/main", ""},
		{"release/skills/demo#refs/heads/release", "", "refs/heads/release", "skills/demo"},
		{"release/skills/demo", "refs/heads/release", "refs/heads/release", "skills/demo"},
		{"release/skills/demo#refs/tags/release", "", "", ""},
		{"release/skills/demo#refs/heads/main", "", "", ""},
		{"release/skills/demo", "", "", ""},
	} {
		t.Run(tc.selector, func(t *testing.T) {
			o := skillOrigin{ref: tc.ref, record: directoryRecord{Ref: tc.ref, lockEntry: lockEntry{
				Source: "owner/repo", SourceURL: "https://github.com/owner/repo/tree/" + tc.selector,
			}}}
			err := o.githubRecord()
			if err == nil {
				err = o.resolveTreeURL(e.home, e.remote)
			}
			if tc.want == "" {
				if err == nil {
					t.Fatalf("accepted conflicting or fixed selector: %s", o.ref)
				}
				return
			}
			if err != nil || o.ref != tc.want || o.sub != tc.sub {
				t.Fatalf("got %q %q, %v; want %q %q", o.ref, o.sub, err, tc.want, tc.sub)
			}
			if source := testBatch(t, e, e.project, directoryOptions{}).fetch(e.remote, o.ref); source.err != nil {
				t.Fatal(source.err)
			}
		})
	}
}

func TestDirectoryApplyHashOnlyAcrossMerge(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, installed := addExternalExample(t, e, false)
	directoryCLI(t, e, 0, "--global")
	raw := strings.Replace(readString(t, path), `"commit":"`+installed+`",`, "", 1)
	if strings.Contains(raw, `"commit":`) {
		t.Fatal("fixture still has an explicit commit")
	}
	write(t, path, raw)
	local := filepath.Join(base, "util-skill", "more")
	write(t, local, "mine")
	dirGit(t, e.remote, "checkout", "-qb", "alternate", installed+"^")
	write(t, filepath.Join(e.remote, "skills", "util-skill", "more"), "from second parent")
	commitAll(t, e.remote)
	dirGit(t, e.remote, "checkout", "-q", "master")
	dirGit(t, e.remote, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "merge", "--no-edit", "-X", "theirs", "alternate")
	if out := directoryCLI(t, e, 1, "--global"); !strings.Contains(out, "local changes") || readString(t, local) != "mine" || readString(t, path) != raw {
		t.Fatal(out)
	}
	if out := directoryCLI(t, e, 0, "--global", "--force"); !strings.Contains(out, "backup:") || readString(t, local) != "from second parent" {
		t.Fatal(out)
	}
	backups, err := filepath.Glob(filepath.Join(e.home, ".gap", "backups", "skill-*", "util-skill", "more"))
	if err != nil || len(backups) != 1 || readString(t, backups[0]) != "mine" {
		t.Fatalf("missing original backup: %v %v", backups, err)
	}
}

func TestDirectoryAdoptQualifiedBranch(t *testing.T) {
	e := newUtilityEnv(t, "")
	base, path, head := addExternalExample(t, e, false)
	dirGit(t, e.remote, "branch", "release", head)
	dirGit(t, e.remote, "tag", "release", head+"^")
	write(t, path, strings.Replace(readString(t, path), `"commit":`, `"ref":"refs/heads/release","commit":`, 1))
	directoryCLI(t, e, 0, "--global", "--adopt", "util-skill")
	lk, err := readLock(userConfigDir(e.home))
	if err != nil || lk.Components["adopt-util-skill"].Ref != "refs/heads/release" || !strings.Contains(readString(t, userConfigFile(e.home)), `"refs/heads/release"`) {
		t.Fatal("qualified adoption ref lost", err)
	}
	if out := directoryCLI(t, e, 0, "--global"); readString(t, filepath.Join(base, "util-skill", "more")) != "v2" || !strings.Contains(out, "1 updated") {
		t.Fatal(out)
	}
}

func TestDirectoryOriginTreeConstraints(t *testing.T) {
	e := newUtilityEnv(t, "")
	const prefix = "https://github.com/owner/repo/tree/"
	fixed := strings.Repeat("a", 40)
	escaped := "%61" + fixed[1:]
	for _, branch := range []string{"release", "other", "feature/one", fixed + "/stable", fixed + "/skills/demo", escaped + "/skills/demo"} {
		dirGit(t, e.remote, "branch", branch)
	}
	for _, tc := range []struct{ source, url, path, want, sub string }{
		{"owner/repo", prefix + fixed + "/skills/demo", "skills/demo/SKILL.md", "", ""},
		{"owner/repo", prefix + escaped + "/skills/demo", "skills/demo/SKILL.md", "", ""},
		{"owner/repo", prefix + fixed + "%2Fstable/skills/demo#refs/heads/" + fixed + "/stable", "", "refs/heads/" + fixed + "/stable", "skills/demo"},
		{"owner/repo.git", prefix + "release/skills/demo", "", "release", "skills/demo"},
		{"owner/repo.git", "www.github.com/owner/repo/tree/release/skills/demo", "", "release", "skills/demo"},
		{"owner/repo.git", "https://www.github.com/owner/repo.git/tree/feature%2Fone/skills/demo", "", "feature/one", "skills/demo"},
		{"owner/repo", prefix + "release%2Fmissing/skills/demo", "", "", ""},
		{"owner/repo", prefix + "release%2fmissing/skills/demo#release", "", "", ""},
		{"owner/repo", prefix + "release/skills%2Fdemo", "", "release", "skills/demo"},
		{"owner/repo", prefix + "release/skills/%2e%2e/demo", "", "", ""},
		{"owner/repo/skills/tree/demo#refs/heads/release", "https://github.com/owner/repo.git", "", "refs/heads/release", "skills/tree/demo"},
		{prefix + "release", prefix + "release/skills/demo", "", "release", "skills/demo"},
		{prefix + "release/skills/demo", prefix + "release", "", "release", "skills/demo"},
		{prefix + "release", prefix + "other/skills/demo", "", "", ""},
		{prefix + "release/skills/one", prefix + "release/skills/two", "", "", ""},
		{"owner/repo", prefix + "release/skills//demo", "skills/demo/SKILL.md", "release", "skills/demo"},
		{"owner/repo", prefix + "release/skills/../demo", "", "", ""},
	} {
		o := skillOrigin{record: directoryRecord{lockEntry: lockEntry{Source: tc.source, SourceURL: tc.url, SkillPath: tc.path}}}
		err := o.githubRecord()
		if err == nil && len(o.treeTails) > 0 {
			err = o.resolveTreeURL(e.home, e.remote)
		}
		if tc.want == "" {
			if err == nil {
				t.Errorf("accepted %s %s", tc.source, tc.url)
			}
			continue
		}
		if err != nil || o.ref != tc.want || o.sub != tc.sub {
			t.Errorf("%s %s: got %q %q %v; want %q %q", tc.source, tc.url, o.ref, o.sub, err, tc.want, tc.sub)
		}
	}
}
