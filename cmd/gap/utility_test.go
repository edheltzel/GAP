package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/edheltzel/gap/internal/find"
)

type utilityEnv struct {
	home, repo, project, remote string
	tty                         bool
	answers                     []string
}

func newUtilityEnv(t *testing.T, manifest string) *utilityEnv {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	e := &utilityEnv{home: t.TempDir(), repo: t.TempDir(), project: t.TempDir(), remote: filepath.Join(t.TempDir(), "remote")}
	t.Setenv("HOME", e.home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	write(t, filepath.Join(e.repo, "global", "AGENTS.md"), "policy\n")
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n")
	old := sourceRootFor
	sourceRootFor = e.repo
	oldReady, oldLine := termReady, confirmLine
	t.Cleanup(func() { sourceRootFor, termReady, confirmLine = old, oldReady, oldLine })
	termReady = func() bool { return e.tty }
	confirmLine = func() string {
		if len(e.answers) == 0 {
			t.Fatal("unexpected prompt")
		}
		a := e.answers[0]
		e.answers = e.answers[1:]
		return a + "\n"
	}
	t.Chdir(e.project)
	writeUtilityRepo(t, e.remote, manifest)
	commitAll(t, e.remote)
	return e
}

func (e *utilityEnv) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(e.home, rel))
	return err == nil
}

func addGlobalArgs(args ...string) []string {
	return append(slices.Clone(args), "-g", "-y", "-a", "claude-code", "-a", "codex", "--copy")
}

func addProjectArgs(args ...string) []string {
	return append(slices.Clone(args), "-p", "-y", "-a", "claude-code", "-a", "codex", "--copy")
}

func quietStdout(t *testing.T) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan struct{})
	go func() { io.Copy(io.Discard, r); close(done) }()
	t.Cleanup(func() { w.Close(); <-done; os.Stdout = old })
}

const hookManifest = "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\ncommands = [\"commands/util-cmd.md\"]\n[hooks]\ninstall = \"touch \\\"$HOME/installed\\\"\"\nuninstall = \"touch \\\"$HOME/uninstalled\\\"\"\n"

func readConfigComponents(t *testing.T, path string) map[string]any {
	t.Helper()
	doc, err := parseTOML(readString(t, path))
	if err != nil {
		t.Fatal(err)
	}
	components, ok := doc["components"].(map[string]any)
	if _, exists := doc["components"]; exists && !ok {
		t.Fatalf("components must be a table in %s", path)
	}
	return components
}

func TestUtilityAdd(t *testing.T) {
	e := newUtilityEnv(t, hookManifest)
	quietStdout(t)
	if err := runAdd(addGlobalArgs("github.com/")); err == nil {
		t.Fatal("bad spec accepted")
	}
	if err := runAdd(addGlobalArgs(e.remote)); !errors.Is(err, errSkipped) {
		t.Fatalf("untrusted add with no terminal: %v", err)
	}
	if e.exists("installed") {
		t.Fatal("unapproved install hook ran")
	}
	components := readConfigComponents(t, userConfigFile(e.home))
	config, _ := components["remote"].(map[string]any)
	if config["repo"] != e.remote || config["ref"] != "master" {
		t.Fatalf("user registration = %+v", config)
	}
	lk, err := readLock(userConfigDir(e.home))
	if err != nil || lk.Components["remote"].Ref != "master" || lk.Components["remote"].Commit == "" {
		t.Fatalf("user lock = %+v %v", lk, err)
	}
	if _, err := os.Stat(filepath.Join(e.repo, "gap.lock")); !os.IsNotExist(err) {
		t.Fatal("add wrote the distro lock")
	}
	for _, rel := range []string{".agents/skills/util-skill/SKILL.md", ".claude/skills/util-skill/SKILL.md", ".claude/commands/util-cmd.md", ".omp/agent/commands/util-cmd.md", ".pi/agent/prompts/util-cmd.md"} {
		if !e.exists(rel) {
			t.Fatalf("missing %s", rel)
		}
	}
	if err := runAdd(addGlobalArgs(e.remote)); !errors.Is(err, errSkipped) {
		t.Fatalf("re-add must merge and only report the unapproved hook: %v", err)
	}
	e.tty, e.answers = true, []string{"y"}
	if err := updateUtilities("remote"); err != nil {
		t.Fatalf("approved update: %v", err)
	}
	if !e.exists("installed") {
		t.Fatal("approved install hook did not run")
	}
}

func TestAddIndexesInstalledSkill(t *testing.T) {
	e := newUtilityEnv(t, hookManifest)
	quietStdout(t)
	project := gitProject(t, e.project)
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); !errors.Is(err, errSkipped) {
		t.Fatalf("add: %v", err)
	}
	if !e.exists(".agents/skills/util-skill/SKILL.md") {
		t.Fatal("add did not install the skill")
	}
	idx, notes := find.Load(indexDir(e.home), []string{find.HomeScope, find.ProjectScope(project)})
	if len(notes) != 0 {
		t.Fatal(notes)
	}
	found := false
	if idx != nil {
		for _, c := range idx.Chunks {
			if c.Pkg == "util" && c.Skill == "util-skill" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("add left the new skill out of the local search index")
	}
}

func TestUtilityAddSubmoduleFailure(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new"
		if existing {
			name = "existing"
		}
		t.Run(name, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			quietStdout(t)
			t.Setenv("GIT_ALLOW_PROTOCOL", "file")
			args := addGlobalArgs(e.remote, "--id", "util")
			paths := []string{
				userConfigFile(e.home),
				filepath.Join(userConfigDir(e.home), "gap.lock"),
				filepath.Join(e.home, ".gap", "state.json"),
				filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md"),
				filepath.Join(e.home, ".claude", "skills", "util-skill", "SKILL.md"),
			}
			before := make(map[string]string)
			if existing {
				if err := runAdd(args); err != nil {
					t.Fatal(err)
				}
				for _, path := range paths {
					before[path] = readString(t, path)
				}
			}
			child := t.TempDir()
			write(t, filepath.Join(child, "data"), "submodule data\n")
			commitAll(t, child)
			if _, err := git(e.remote, "submodule", "add", child, "deps/child"); err != nil {
				t.Fatal(err)
			}
			missing := filepath.Join(t.TempDir(), "unavailable.git")
			if _, err := git(e.remote, "config", "-f", ".gitmodules", "submodule.deps/child.url", missing); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), "---\nname: util-skill\ndescription: must not install\n---\n")
			commit, _ := commitAll(t, e.remote)
			err := runAdd(args)
			if err == nil {
				t.Fatal("add accepted an unavailable submodule")
			}
			for _, detail := range []string{"package util", "submodule", missing} {
				if !strings.Contains(err.Error(), detail) {
					t.Errorf("error %q does not contain %q", err, detail)
				}
			}
			for _, path := range paths {
				if existing {
					if got := readString(t, path); got != before[path] {
						t.Errorf("failed add changed %s", path)
					}
				} else if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("failed add left %s: %v", path, err)
				}
			}
			if _, err := os.Stat(storePath(e.home, "util", commit)); !os.IsNotExist(err) {
				t.Errorf("failed add published an incomplete store: %v", err)
			}
			staging, err := filepath.Glob(filepath.Join(e.home, ".gap", "store", "util", "fetch-*"))
			if err != nil || len(staging) != 0 {
				t.Errorf("failed add left staging directories: %v (%v)", staging, err)
			}
			if existing {
				pins, err := readLock(userConfigDir(e.home))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(storePath(e.home, "util", pins.Components["util"].Commit)); err != nil {
					t.Errorf("failed add removed the existing store: %v", err)
				}
			}
		})
	}
}

func TestUtilityAddRejectsIncompleteCachedSubmodule(t *testing.T) {
	e := newUtilityEnv(t, "")
	quietStdout(t)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	child := t.TempDir()
	write(t, filepath.Join(child, "data"), "submodule data\n")
	commitAll(t, child)
	if _, err := git(e.remote, "submodule", "add", child, "deps/child"); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "unavailable.git")
	if _, err := git(e.remote, "config", "-f", ".gitmodules", "submodule.deps/child.url", missing); err != nil {
		t.Fatal(err)
	}
	commit, _ := commitAll(t, e.remote)
	dest := storePath(e.home, "util", commit)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := git(e.home, "clone", "--no-recurse-submodules", e.remote, dest); err != nil {
		t.Fatal(err)
	}
	tree, err := git(dest, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	c := component{ID: "util", Repo: e.remote}
	if _, err := ensureStore(e.home, c, lockEntryM1{Commit: commit, Tree: tree}); err == nil {
		t.Fatal("ensureStore accepted an uninitialized cached submodule")
	}
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err == nil {
		t.Fatal("add reused an incomplete checkout for the exact requested commit")
	}
	for _, path := range []string{userConfigFile(e.home), filepath.Join(userConfigDir(e.home), "gap.lock"), filepath.Join(e.home, ".agents", "skills", "util-skill")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("failed add left %s: %v", path, err)
		}
	}
}

func TestUtilityCompleteCachedSubmodulesWorkOffline(t *testing.T) {
	e := newUtilityEnv(t, "")
	quietStdout(t)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	child := t.TempDir()
	write(t, filepath.Join(child, "data"), "submodule data\n")
	commitAll(t, child)
	if _, err := git(e.remote, "submodule", "add", child, "deps/child"); err != nil {
		t.Fatal(err)
	}
	commit, _ := commitAll(t, e.remote)
	dest := storePath(e.home, "util", commit)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := git(e.home, "clone", "--recurse-submodules", e.remote, dest); err != nil {
		t.Fatal(err)
	}
	tree, err := git(dest, "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.remote, e.remote+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(child, child+"-offline"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(child+"-offline", child) })
	got, err := ensureStore(e.home, component{ID: "util", Repo: e.remote}, lockEntryM1{Commit: commit, Tree: tree})
	if err != nil || got != dest {
		t.Fatalf("complete offline store was not reused: %q %v", got, err)
	}
}

func TestUtilitySubmoduleDriftReportsRepair(t *testing.T) {
	for _, mode := range []string{"uninitialized", "different-commit", "staged-commit"} {
		t.Run(mode, func(t *testing.T) {
			e := newUtilityEnv(t, "")
			quietStdout(t)
			t.Setenv("GIT_ALLOW_PROTOCOL", "file")
			child := t.TempDir()
			write(t, filepath.Join(child, "data"), "submodule data\n")
			commitAll(t, child)
			if _, err := git(e.remote, "submodule", "add", child, "deps/child"); err != nil {
				t.Fatal(err)
			}
			commit, tree := commitAll(t, e.remote)
			if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
				t.Fatal(err)
			}
			dest := storePath(e.home, "util", commit)
			if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
				settle()
				if !checkedStore(dest, tree) {
					t.Fatal("a verified reuse must pass the full check")
				}
			}
			switch mode {
			case "uninitialized":
				if _, err := git(dest, "submodule", "deinit", "-f", "--", "deps/child"); err != nil {
					t.Fatal(err)
				}
			case "staged-commit":
				if _, err := git(dest, "update-index", "--cacheinfo", "160000,"+commit+",deps/child"); err != nil {
					t.Fatal(err)
				}
			default:
				write(t, filepath.Join(dest, "deps", "child", "data"), "changed\n")
				commitAll(t, filepath.Join(dest, "deps", "child"))
			}
			state, err := storeState(dest, tree)
			if err != nil || state != storeChanged {
				t.Fatalf("store state = %q, %v; want readable drift", state, err)
			}
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"status"}) })
			if code != 1 || !strings.Contains(out, "store=changed") || !strings.Contains(out, "gap sync") || stderr != "" {
				t.Fatalf("status code=%d, stdout=%q, stderr=%q", code, out, stderr)
			}
		})
	}
}

func TestUtilityUpdate(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	first, _ := readLock(userConfigDir(e.home))
	write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), "---\nname: util-skill\ndescription: v2\n---\n")
	write(t, filepath.Join(e.remote, utilityManifestName), "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ninstall = \"touch \\\"$HOME/installed\\\"\"\nupdate = \"touch \\\"$HOME/updated\\\"\"\n")
	commit, _ := commitAll(t, e.remote)
	if err := updateUtilities(""); err != nil {
		t.Fatal(err)
	}
	second, _ := readLock(userConfigDir(e.home))
	if second.Components["util"].Commit != commit || first.Components["util"].Commit == commit {
		t.Fatalf("pin did not move: %+v -> %+v", first, second)
	}
	if !strings.Contains(readString(t, filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md")), "v2") {
		t.Fatal("update did not install the new skill")
	}
	if e.exists("installed") || !e.exists("updated") {
		t.Fatal("an update after declarative installation must use the update hook")
	}
	if err := updateUtilities("nope"); err == nil {
		t.Fatal("unknown id updated")
	}
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n\n[components.distro]\nrepo = \""+e.remote+"\"\nref = \"master\"\n")
	if err := updateUtilities("distro"); err != nil {
		t.Fatalf("distro update: %v", err)
	}
	if lk, err := readLock(e.repo); err != nil || lk.Components["distro"].Commit == "" {
		t.Fatalf("distro update must pin it in the distro gap.lock: %+v %v", lk, err)
	}
}

func TestUtilitySkillPathLifecycle(t *testing.T) {
	for _, installedVersion := range []string{"old", "new", "edited"} {
		t.Run(installedVersion, func(t *testing.T) {
			e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
			write(t, filepath.Join(e.remote, ".agent", "skills", "util-skill", "SKILL.md"), "wrong variant\n")
			selected := filepath.Join(e.remote, ".agents", "skills", "util-skill", "SKILL.md")
			write(t, selected, "old selected variant\n")
			commitAll(t, e.remote)
			captureStd(t, func() {
				if code := run(addGlobalArgs("add", e.remote, "--id", "util")); code != 0 {
					t.Fatalf("add exited %d", code)
				}
			})
			config := readString(t, userConfigFile(e.home))
			write(t, userConfigFile(e.home), config+"path = \".agents/skills\"\n")
			captureStd(t, func() {
				if code := run([]string{"restore", "util"}); code != 0 {
					t.Fatalf("restore exited %d", code)
				}
			})
			write(t, selected, "new selected variant\n")
			commitAll(t, e.remote)
			if installedVersion == "new" {
				for _, dir := range skillDirs(e.home, "util-skill") {
					write(t, filepath.Join(dir, "SKILL.md"), "new selected variant\n")
				}
			} else if installedVersion == "edited" {
				write(t, filepath.Join(skillDirs(e.home, "util-skill")[1], "SKILL.md"), "my edit\n")
			}
			captureStd(t, func() {
				want := 0
				if installedVersion == "edited" {
					want = 1
				}
				if code := run([]string{"update", "util"}); code != want {
					t.Errorf("update exited %d, want %d", code, want)
				}
			})
			for i, dir := range skillDirs(e.home, "util-skill") {
				want := "new selected variant\n"
				if installedVersion == "edited" {
					want = "old selected variant\n"
					if i == 1 {
						want = "my edit\n"
					}
				}
				if got := readString(t, filepath.Join(dir, "SKILL.md")); got != want {
					t.Fatalf("installed %s = %q, want %q", dir, got, want)
				}
			}
			stdout, _ := captureStd(t, func() {
				if code := run([]string{"remove", "util"}); code != 0 {
					t.Errorf("remove exited %d", code)
				}
			})
			if got := strings.Contains(stdout, "Kept your edited copy at"); got != (installedVersion == "edited") {
				t.Fatalf("removal misclassified selected copies:\n%s", stdout)
			}
		})
	}
}

func TestRestoreReportsSkillsShCleanupFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only lock directory")
	}
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	captureStd(t, func() {
		if code := run(addGlobalArgs("add", e.remote, "--id", "util")); code != 0 {
			t.Fatalf("add exited %d", code)
		}
	})
	for _, dir := range skillDirs(e.home, "util-skill") {
		write(t, filepath.Join(dir, "SKILL.md"), "previous copy\n")
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state"))
	const lock = `{"version":3,"skills":{"util-skill":{"source":"owner/util"},"unrelated":{"source":"owner/other"}},"dismissed":{"x":true}}`
	write(t, skillLockPath(e.home), lock)
	lockDir := filepath.Dir(skillLockPath(e.home))
	if err := os.Chmod(lockDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(lockDir, 0o755) })
	captureStd(t, func() {
		if code := run([]string{"restore", "util"}); code != 1 {
			t.Errorf("restore with a non-writable skills.sh lock exited %d, want 1", code)
		}
	})
	assertSkillLock(t, e.home, lock)
	for _, dir := range skillDirs(e.home, "util-skill") {
		if got := readString(t, filepath.Join(dir, "SKILL.md")); got != "previous copy\n" {
			t.Fatalf("failed ownership transfer changed %s: %q", dir, got)
		}
	}
	if err := os.Chmod(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	captureStd(t, func() {
		if code := run([]string{"restore", "util"}); code != 0 {
			t.Errorf("restore retry exited %d", code)
		}
	})
	assertSkillLock(t, e.home, `{"version":3,"skills":{"unrelated":{"source":"owner/other"}},"dismissed":{"x":true}}`)
	for _, dir := range skillDirs(e.home, "util-skill") {
		if got := readString(t, filepath.Join(dir, "SKILL.md")); got != "---\nname: util-skill\ndescription: test\n---\n" {
			t.Fatalf("restore retry left %s = %q", dir, got)
		}
	}
}

func TestUtilityBulkRefChange(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	quietStdout(t)
	other := filepath.Join(t.TempDir(), "other")
	write(t, filepath.Join(other, "skills", "other-skill", "SKILL.md"), "---\nname: other-skill\ndescription: test\n---\n")
	write(t, filepath.Join(other, utilityManifestName), "schema = \"1\"\nname = \"other\"\nskills = [\"other-skill\"]\n")
	commitAll(t, other)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\", \""+other+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	if err := runAdd(addGlobalArgs(other, "--id", "other")); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.remote, other} {
		cmd := exec.Command("git", "-C", dir, "branch", "beta")
		cmd.Env = gitEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("branch: %v\n%s", err, out)
		}
	}
	config := readString(t, userConfigFile(e.home))
	write(t, userConfigFile(e.home), strings.ReplaceAll(config, "ref = \"master\"", "ref = \"beta\""))
	if err := updateUtilities(""); err != nil {
		t.Fatalf("bulk ref change: %v", err)
	}
	lk, _ := readLock(userConfigDir(e.home))
	if lk.Components["util"].Ref != "beta" || lk.Components["other"].Ref != "beta" {
		t.Fatalf("pins = %+v", lk.Components)
	}
}

func TestUtilityBulkUpdateRepairsLaterCache(t *testing.T) {
	for _, disabledBy := range []string{"enabled", "user", "project"} {
		for _, cache := range []string{"missing", "corrupt"} {
			for _, command := range []string{"bulk", "named"} {
				t.Run(disabledBy+"/"+cache+"/"+command, func(t *testing.T) {
					e := newUtilityEnv(t, declarativeUtility)
					quietStdout(t)
					other := filepath.Join(t.TempDir(), "other")
					const skill = "---\nname: other-skill\ndescription: test\n---\n"
					const manifest = "schema = \"1\"\nname = \"other\"\nskills = [\"other-skill\"]\ncommands = [\"commands/other-cmd.md\"]\n"
					write(t, filepath.Join(other, "skills", "other-skill", "SKILL.md"), skill)
					write(t, filepath.Join(other, "commands", "other-cmd.md"), "Other.\n")
					write(t, filepath.Join(other, utilityManifestName), manifest)
					commitAll(t, other)
					if run(addGlobalArgs("add", e.remote, "--id", "a")) != 0 || run(addGlobalArgs("add", other, "--id", "b")) != 0 {
						t.Fatal("initial installation failed")
					}
					switch disabledBy {
					case "user":
						config := userConfigFile(e.home)
						write(t, config, strings.Replace(readString(t, config), "[components.b]\n", "[components.b]\nenabled = false\n", 1))
					case "project":
						write(t, filepath.Join(e.project, ".gap", "gap.toml"), "[components.b]\nenabled = false\n")
					}
					destinations := append(skillDirs(e.home, "other-skill"), commandDests(e.home, "other-cmd.md")...)
					for _, dest := range destinations {
						if err := os.RemoveAll(dest); err != nil {
							t.Fatal(err)
						}
					}
					lk, err := readLock(userConfigDir(e.home))
					if err != nil {
						t.Fatal(err)
					}
					store := storePath(e.home, "b", lk.Components["b"].Commit)
					if cache == "missing" {
						if err := os.RemoveAll(store); err != nil {
							t.Fatal(err)
						}
					} else {
						write(t, filepath.Join(store, utilityManifestName), "corrupt cache\n")
					}
					args := []string{"update"}
					if command == "named" {
						args = append(args, "b")
					}
					if code := run(args); code != 0 {
						t.Fatalf("update exited %d", code)
					}
					for rel, want := range map[string]string{
						utilityManifestName:           manifest,
						"skills/other-skill/SKILL.md": skill,
						"commands/other-cmd.md":       "Other.\n",
					} {
						if got := readString(t, filepath.Join(store, rel)); got != want {
							t.Errorf("repaired cache %s = %q, want %q", rel, got, want)
						}
					}
					for _, dest := range destinations {
						if disabledBy != "enabled" {
							if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
								t.Errorf("disabled utility installed %s: %v", dest, err)
							}
							continue
						}
						want := "Other.\n"
						if filepath.Base(dest) == "other-skill" {
							dest = filepath.Join(dest, "SKILL.md")
							want = skill
						}
						if got := readString(t, dest); got != want {
							t.Errorf("installed %s = %q, want %q", dest, got, want)
						}
					}
				})
			}
		}
	}
}

func TestUtilityUpdateRetryKeepsBaseline(t *testing.T) {
	gate := "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ninstall = \"true\"\nupdate = \"test -f \\\"$HOME/ok\\\"\"\n"
	e := newUtilityEnv(t, gate)
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), "---\nname: util-skill\ndescription: v2\n---\n")
	commitAll(t, e.remote)
	if err := updateUtilities("util"); err == nil {
		t.Fatal("failing update hook reported success")
	}
	write(t, filepath.Join(e.home, "ok"), "")
	if err := updateUtilities("util"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	for _, dir := range []string{".agents", ".claude"} {
		if !strings.Contains(readString(t, filepath.Join(e.home, dir, "skills", "util-skill", "SKILL.md")), "v2") {
			t.Fatalf("retry left the old %s skill", dir)
		}
	}
}

func TestUtilityList(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w
	err := listUtilities()
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	io.Copy(&buf, r)
	if err != nil || !strings.Contains(buf.String(), "util") || !strings.Contains(buf.String(), "user") || !strings.Contains(buf.String(), "trusted") {
		t.Fatalf("list: %v\n%s", err, buf.String())
	}
}

func TestUtilityRemove(t *testing.T) {
	e := newUtilityEnv(t, hookManifest)
	quietStdout(t)
	write(t, userConfigFile(e.home), "[components.keep]\nenabled = false\n")
	e.tty, e.answers = true, []string{"y"}
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.home, ".agents", "skills", "shared-skill", "SKILL.md"), "distro\n")
	state, _ := readState(e.home)
	owned := state.Components["util"]
	owned.Skills = append(owned.Skills, "shared-skill")
	state.Components["util"] = owned
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.distro]\nrepo = \"github.com/x/y\"\nref = \"master\"\nnames = [\"shared-skill\"]\n")
	edited := filepath.Join(e.home, ".claude", "skills", "util-skill", "SKILL.md")
	write(t, edited, "my edit\n")
	e.answers = []string{"y"}
	if err := removeUtility("util"); err != nil {
		t.Fatal(err)
	}
	if !e.exists("uninstalled") {
		t.Fatal("uninstall hook did not run")
	}
	for _, rel := range []string{".agents/skills/util-skill", ".claude/skills/util-skill", ".claude/commands/util-cmd.md", ".omp/agent/commands/util-cmd.md", ".pi/agent/prompts/util-cmd.md"} {
		if e.exists(rel) {
			t.Fatalf("%s left behind", rel)
		}
	}
	backups, _ := filepath.Glob(filepath.Join(e.home, ".gap", "backups", "*", ".claude", "skills", "util-skill", "SKILL.md"))
	if len(backups) != 1 || readString(t, backups[0]) != "my edit\n" {
		t.Fatalf("edited skill backup: %v", backups)
	}
	if !e.exists(".agents/skills/shared-skill/SKILL.md") {
		t.Fatal("remove took a skill another source selects")
	}
	components := readConfigComponents(t, userConfigFile(e.home))
	keep, _ := components["keep"].(map[string]any)
	if _, remains := components["util"]; remains || keep["enabled"] != false {
		t.Fatalf("user registrations after remove = %+v", components)
	}
	lk, _ := readLock(userConfigDir(e.home))
	state, _ = readState(e.home)
	if _, ok := lk.Components["util"]; ok {
		t.Fatal("lock entry left")
	}
	if _, ok := state.Components["util"]; ok {
		t.Fatal("state entry left")
	}
	if err := removeUtility("util"); err == nil {
		t.Fatal("second remove succeeded")
	}
}

func TestUtilityRemoveWarnsWithoutUninstall(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ninstall = \"true\"\n")
	quietStdout(t)
	e.tty, e.answers = true, []string{"y"}
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	r, w, _ := os.Pipe()
	old := os.Stderr
	os.Stderr = w
	err := removeUtility("util")
	w.Close()
	os.Stderr = old
	var buf bytes.Buffer
	io.Copy(&buf, r)
	if err != nil || !strings.Contains(buf.String(), "no uninstall hook") {
		t.Fatalf("remove: %v\n%s", err, buf.String())
	}
}

func TestUtilityProjectScope(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	first, err := invokingProjectRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := runAdd(addProjectArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	if e.exists(".agents/skills/util-skill") || e.exists(".claude/skills/util-skill") {
		t.Fatal("--project installed the skill under home")
	}
	for _, dir := range skillDirs(first, "util-skill") {
		if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
			t.Fatalf("project skill missing: %v", err)
		}
	}
	user, _ := readConfigComponents(t, userConfigFile(e.home))["util"].(map[string]any)
	project, _ := readConfigComponents(t, projectConfigFile(first))["util"].(map[string]any)
	if user["load"] != "project" || project["load"] != "project" {
		t.Fatalf("scope records: user %+v project %+v", user, project)
	}
	if err := runAdd(addProjectArgs(e.remote, "--id", "util")); err != nil {
		t.Fatalf("repeat project add must merge: %v", err)
	}
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err == nil || !strings.Contains(err.Error(), "per project") {
		t.Fatalf("global add of a per-project utility: %v", err)
	}
	t.Chdir(t.TempDir())
	second, _ := invokingProjectRoot()
	if err := runAdd(addProjectArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	state, _ := readState(e.home)
	for _, root := range []string{first, second} {
		if got := state.Components["util"].ProjectSkills[root]; len(got) != 1 || got[0] != "util-skill" {
			t.Fatalf("project ownership for %s = %v", root, state.Components["util"].ProjectSkills)
		}
	}
	t.Chdir(e.home)
	if err := runAdd(addProjectArgs(e.remote, "--id", "util")); err == nil || !strings.Contains(err.Error(), "run it inside a project") {
		t.Fatalf("project add at home: %v", err)
	}
	if err := removeUtility("util"); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{first, second} {
		for _, dir := range skillDirs(root, "util-skill") {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("%s left behind", dir)
			}
		}
		if _, remains := readConfigComponents(t, projectConfigFile(root))["util"]; remains {
			t.Fatalf("%s still declares util", projectConfigFile(root))
		}
	}
	backups, _ := filepath.Glob(filepath.Join(e.home, ".gap", "backups", "*", "projects", "*"))
	if len(backups) == 0 {
		t.Fatal("project copies were not backed up")
	}
}

func TestUtilityProjectAfterGlobal(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	quietStdout(t)
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
		t.Fatal(err)
	}
	if err := runAdd(addProjectArgs(e.remote, "--id", "util")); err == nil || !strings.Contains(err.Error(), "added globally") {
		t.Fatalf("--project after a global add: %v", err)
	}
	write(t, filepath.Join(e.project, ".gap", "gap.toml"), "[components.util]\nload = \"bogus\"\n")
	if _, _, err := effectivePins(e.repo, e.home, e.project, ""); err == nil {
		t.Fatal("invalid component load accepted")
	}
}

func TestRemoveTOMLComponent(t *testing.T) {
	text := "profile = \"x\"\n\n[components.a] # mine\nrepo = \"r\"\n\n[components.a.skills.s]\nload = \"off\"\n\n[components.ab]\nenabled = false\n"
	got, found := removeTOMLComponent(text, "a")
	doc, err := parseTOML(got)
	if !found || err != nil || doc["profile"] != "x" {
		t.Fatalf("removed configuration: %q, found=%v, error=%v", got, found, err)
	}
	components, _ := doc["components"].(map[string]any)
	keep, _ := components["ab"].(map[string]any)
	if _, remains := components["a"]; remains || keep["enabled"] != false {
		t.Fatalf("component identities after removal: %+v", components)
	}
}
