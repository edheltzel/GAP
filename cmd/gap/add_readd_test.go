package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const readdManifest = "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n"

func expectAddExit(t *testing.T, want int, args []string) string {
	t.Helper()
	var code int
	out, stderr := captureStd(t, func() { code = run(args) })
	if code != want {
		t.Errorf("%v exited %d, want %d:\n%s\n%s", args, code, want, out, stderr)
	}
	return stderr
}

func unchangedRegistration(t *testing.T, e *utilityEnv) func() {
	t.Helper()
	before := map[string]string{}
	for _, path := range []string{projectConfigFile(e.project), userConfigFile(e.home), filepath.Join(userConfigDir(e.home), "gap.lock")} {
		before[path] = readString(t, path)
	}
	return func() {
		t.Helper()
		for path, text := range before {
			if readString(t, path) != text {
				t.Errorf("rejected re-add changed %s", path)
			}
		}
	}
}

func TestReaddDisabledProject(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addProjectArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	path := projectConfigFile(e.project)
	write(t, path, readString(t, path)+"enabled = false\n")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, append(args, "-a", "windsurf"))
	if !strings.Contains(stderr, "package util is disabled") {
		t.Errorf("missing disabled package reason: %s", stderr)
	}
	check()
	if e.exists(".agents/skills/util-skill/SKILL.md") || fileExists(filepath.Join(e.project, ".windsurf", "skills", "util-skill", "SKILL.md")) {
		t.Error("disabled re-add installed a skill")
	}
}

func TestReaddMalformedProject(t *testing.T) {
	for key, override := range map[string]string{
		"color":      "color = false\n",
		"names":      "names = true\n",
		"agents":     "agents = false\n",
		"copy":       "copy = \"false\"\n",
		"load":       "load = \"nowhere\"\n",
		"enabled":    "enabled = \"false\"\n",
		"ref":        "ref = false\n",
		"when.files": "[components.util.skills.util-skill]\nwhen.files = \"not-an-array\"\n",
	} {
		t.Run(key, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			args := addProjectArgs("add", e.remote, "--id", "util")
			expectAddExit(t, 0, args)
			path := projectConfigFile(e.project)
			write(t, path, "[components.util]\n"+override)
			check := unchangedRegistration(t, e)
			stderr := expectAddExit(t, 1, args)
			if !strings.Contains(stderr, path) || !strings.Contains(stderr, key) {
				t.Errorf("error should name %s and %s: %s", path, key, stderr)
			}
			check()
		})
	}
}

func TestReaddCandidateManifest(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	write(t, filepath.Join(e.remote, "skills", "new", "SKILL.md"), "---\nname: new\ndescription: test\n---\n")
	write(t, filepath.Join(e.remote, utilityManifestName), "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"new\"]\n")
	next, _ := commitAll(t, e.remote)
	if err := setComponentFields(userConfigFile(e.home), "util", []configField{{"names", []string{"new"}}}); err != nil {
		t.Fatal(err)
	}
	expectAddExit(t, 0, append(args, "-s", "new"))
	assertUtilRefs(t, e, "master", next)
	if !e.exists(".agents/skills/new/SKILL.md") {
		t.Error("re-add did not install the candidate skill")
	}
}

func TestReaddImplicitSkillConflict(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	other := t.TempDir()
	writeUtilityRepo(t, other, readdManifest)
	commitAll(t, other)
	expectAddExit(t, 0, addGlobalArgs("add", other, "--id", "other", "--rename", "shared"))
	write(t, filepath.Join(e.remote, utilityManifestName), "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"shared\"]\n")
	write(t, filepath.Join(e.remote, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: candidate\n---\n")
	commitAll(t, e.remote)
	write(t, projectConfigFile(e.project), "[components.util.skills.shared]\nload = \"off\"\n")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, append(args, "-s", "util-skill"))
	if !strings.Contains(stderr, "skill shared is already installed by other") || !strings.Contains(stderr, "names") || !strings.Contains(stderr, "per-skill overrides") || strings.Contains(stderr, "--rename") {
		t.Errorf("missing owner or recovery advice: %s", stderr)
	}
	check()
	if err := setComponentFields(userConfigFile(e.home), "util", []configField{{"names", []string{"util-skill"}}}); err != nil {
		t.Fatal(err)
	}
	if stderr := expectAddExit(t, 1, append(args, "-s", "util-skill")); !strings.Contains(stderr, "shared is not in package util") {
		t.Fatalf("expected excluded override to block names-only recovery: %s", stderr)
	}
	write(t, projectConfigFile(e.project), "")
	expectAddExit(t, 0, append(args, "-s", "util-skill"))
}

func TestReaddOppositeHomeOwners(t *testing.T) {
	for _, candidateBase := range []string{"always", "off"} {
		t.Run(candidateBase, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			args := addGlobalArgs("add", e.remote, "--id", "util")
			expectAddExit(t, 0, args)
			write(t, filepath.Join(e.remote, utilityManifestName), "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"shared\"]\n")
			write(t, filepath.Join(e.remote, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: candidate\n---\n")
			commitAll(t, e.remote)
			otherBase := "off"
			if candidateBase == "off" {
				otherBase = "always"
			}
			load := func(id, value string) string {
				return fmt.Sprintf("[components.%s.skills.shared]\nload = %q\n", id, value)
			}
			user := userConfigFile(e.home)
			write(t, user, readString(t, user)+load("util", candidateBase))
			write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"shared\"]\n"+load("dist", otherBase))
			write(t, projectConfigFile(e.project), load("util", otherBase)+load("dist", candidateBase))
			check := unchangedRegistration(t, e)
			stderr := expectAddExit(t, 1, append(args, "-s", "util-skill"))
			if !strings.Contains(stderr, "skill shared is already installed by dist") || e.exists(".agents/skills/shared/SKILL.md") {
				t.Errorf("expected conflicting home skill to be refused before installing: %s", stderr)
			}
			check()
		})
	}
}

func TestReaddConfiguredSkillScope(t *testing.T) {
	for _, scope := range []string{"global", "project"} {
		t.Run(scope, func(t *testing.T) {
			e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"shared\"]\n")
			write(t, filepath.Join(e.remote, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: candidate\n---\n")
			commitAll(t, e.remote)
			args := addGlobalArgs("add", e.remote, "--id", "util")
			if scope == "project" {
				args = addProjectArgs("add", e.remote, "--id", "util")
			}
			expectAddExit(t, 0, args)
			write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"shared\"]\n[components.dist.skills.shared]\nload = \"project\"\nwhen.files = [\"not-here\"]\n")
			path := projectConfigFile(e.project)
			text, err := readOptional(path)
			if err != nil {
				t.Fatal(err)
			}
			write(t, path, text+"\n[components.dist.skills.shared]\nwhen.files = [\"astro.config.*\"]\n")
			write(t, filepath.Join(e.project, "astro.config.mjs"), "")
			if scope == "global" {
				expectAddExit(t, 0, append(args, "-s", "util-skill"))
				return
			}
			check := unchangedRegistration(t, e)
			stderr := expectAddExit(t, 1, append(args, "-s", "util-skill"))
			if !strings.Contains(stderr, "skill shared is already installed by dist") {
				t.Errorf("missing project owner: %s", stderr)
			}
			check()
		})
	}
}

func globalReaddWithNewSharedSkill(t *testing.T, e *utilityEnv) []string {
	t.Helper()
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	write(t, filepath.Join(e.remote, utilityManifestName), "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"shared\"]\n")
	write(t, filepath.Join(e.remote, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: candidate\n---\nreplacement\n")
	commitAll(t, e.remote)
	return append(args, "-s", "shared")
}

func TestGlobalReaddManifestOnlyHomeOwner(t *testing.T) {
	for _, mode := range []string{"both-present", "store-missing", "record-missing", "both-missing", "both-missing-implicit", "both-missing-home-rule", "both-missing-moved-agent", "both-missing-no-lock", "both-missing-no-marker", "both-missing-disabled-here", "both-missing-home-ref", "unoccupied"} {
		t.Run(mode, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			if mode == "both-missing-disabled-here" {
				e.home = filepath.Join(e.home, "user's home")
				if err := os.Mkdir(e.home, 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("HOME", e.home)
			}
			args := globalReaddWithNewSharedSkill(t, e)
			dist := t.TempDir()
			const original = "---\nname: shared\ndescription: distro\n---\noriginal distro skill\n"
			write(t, filepath.Join(dist, utilityManifestName), "schema = \"1\"\nname = \"dist\"\nskills = [\"shared\"]\n")
			write(t, filepath.Join(dist, "skills", "shared", "SKILL.md"), original)
			commit, tree := commitAll(t, dist)
			config := fmt.Sprintf("schema = \"2\"\n[components.dist]\nrepo = %q\nref = \"master\"\nagents = [\"codex\"]\n", dist)
			const rule = "[components.dist.skills.shared]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n"
			if mode == "both-missing-home-rule" {
				write(t, projectConfigFile(e.home), rule)
			} else {
				config += rule
			}
			write(t, filepath.Join(e.repo, "gap.toml"), config)
			write(t, filepath.Join(e.repo, "gap.lock"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nref = \"master\"\ncommit = %q\ntree = %q\n", commit, tree))
			write(t, filepath.Join(e.home, "astro.config.mjs"), "")
			t.Chdir(e.home)
			expectAddExit(t, 0, []string{"restore", "dist"})
			dir := filepath.Join(e.home, ".agents", "skills", "shared")
			path := filepath.Join(dir, "SKILL.md")
			if got := readString(t, path); got != original {
				t.Fatalf("restore installed %q", got)
			}
			if mode != "both-present" && mode != "record-missing" {
				if err := os.Rename(storePath(e.home, "dist", commit), filepath.Join(t.TempDir(), "store")); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "both-present" && mode != "store-missing" {
				state, err := readState(e.home)
				if err != nil {
					t.Fatal(err)
				}
				delete(state.Components, "dist")
				if err := writeState(e.home, state); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(e.project)
			if mode == "unoccupied" {
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				expectAddExit(t, 0, args)
				return
			}
			recovery := "gap restore dist"
			project := ""
			switch mode {
			case "both-missing-implicit":
				args[len(args)-1] = "util-skill"
			case "both-missing-moved-agent":
				write(t, filepath.Join(e.repo, "gap.toml"), strings.Replace(config, "agents = [\"codex\"]", "agents = [\"claude-code\"]\ncopy = true", 1))
			case "both-missing-no-lock":
				write(t, filepath.Join(e.repo, "gap.lock"), "schema = \"2\"\n")
				recovery = "gap pin dist@master"
			case "both-missing-no-marker":
				if err := os.Remove(filepath.Join(e.home, "astro.config.mjs")); err != nil {
					t.Fatal(err)
				}
			case "both-missing-home-ref":
				write(t, projectConfigFile(e.home), "[components.dist]\nref = \"next\"\n")
				recovery = "cd " + quoteRepairWord(e.home) + " && gap pin dist@next"
			case "both-missing-disabled-here":
				project = "[components.dist]\nenabled = false\n"
				recovery = "cd " + quoteRepairWord(e.home) + " && " + recovery
			}
			write(t, projectConfigFile(e.project), project)
			check := unchangedRegistration(t, e)
			stderr := expectAddExit(t, 1, args)
			if !strings.Contains(stderr, "shared") || !strings.Contains(stderr, "dist") || strings.HasPrefix(mode, "both-missing") && !strings.Contains(stderr, recovery) {
				t.Errorf("missing ownership diagnostic: %s", stderr)
			}
			if mode == "both-missing-no-marker" && (!strings.Contains(stderr, "when.files") || !strings.Contains(stderr, "astro.config.*")) {
				t.Errorf("restore advice omitted the missing file rule: %s", stderr)
			}
			if got := readString(t, path); got != original {
				t.Errorf("re-add replaced restored skill: %q", got)
			}
			check()
		})
	}
}

func TestGlobalReaddPreservesDormantOwnerWithStaleLedger(t *testing.T) {
	for _, mode := range []string{"current", "retired", "move-own-copy", "keep-edited-copy", "identical-without-records"} {
		t.Run(mode, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code"}
			if mode == "move-own-copy" || mode == "keep-edited-copy" {
				args = append(args, "--copy")
			}
			expectAddExit(t, 0, args)
			dist := t.TempDir()
			original := "---\nname: util-skill\ndescription: distro\n---\nrestored distro bytes\n"
			if mode == "identical-without-records" {
				original = readString(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"))
				if err := os.RemoveAll(filepath.Join(e.home, ".agents", "skills", "util-skill")); err != nil {
					t.Fatal(err)
				}
			}
			write(t, filepath.Join(dist, utilityManifestName), readdManifest)
			write(t, filepath.Join(dist, "skills", "util-skill", "SKILL.md"), original)
			commit, tree := commitAll(t, dist)
			write(t, filepath.Join(e.repo, "gap.toml"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nrepo = %q\nref = \"master\"\nagents = [\"claude-code\"]\n[components.dist.skills.util-skill]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n", dist))
			write(t, filepath.Join(e.repo, "gap.lock"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nref = \"master\"\ncommit = %q\ntree = %q\n", commit, tree))
			if mode == "move-own-copy" || mode == "keep-edited-copy" {
				old := filepath.Join(e.home, ".claude", "skills", "util-skill")
				before := readString(t, filepath.Join(old, "SKILL.md"))
				if mode == "keep-edited-copy" {
					write(t, filepath.Join(old, "SKILL.md"), "manual edits\n")
				}
				newAgent := filepath.Join(e.home, "new-claude")
				t.Setenv("CLAUDE_CONFIG_DIR", newAgent)
				expectAddExit(t, 0, args)
				if got := readString(t, filepath.Join(newAgent, "skills", "util-skill", "SKILL.md")); got != before {
					t.Fatalf("new Claude copy differs: %q", got)
				}
				if mode == "keep-edited-copy" {
					if got := readString(t, filepath.Join(old, "SKILL.md")); got != "manual edits\n" {
						t.Fatalf("retired edits changed: %q", got)
					}
				} else if _, err := os.Lstat(old); !os.IsNotExist(err) {
					t.Fatalf("unchanged old copy was not retired: %v", err)
				}
				return
			}
			marker := filepath.Join(e.home, "astro.config.mjs")
			write(t, marker, "")
			t.Chdir(e.home)
			expectAddExit(t, 0, []string{"restore", "dist"})
			path := filepath.Join(e.home, ".claude", "skills", "util-skill", "SKILL.md")
			if got := readString(t, path); got != original {
				t.Fatalf("restore installed %q", got)
			}
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			delete(state.Components, "dist")
			if mode == "identical-without-records" {
				delete(state.Components, "util")
				write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), original+"\nnew utility version\n")
				commitAll(t, e.remote)
			}
			if err := writeState(e.home, state); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}
			if mode == "retired" {
				if err := os.Rename(storePath(e.home, "dist", commit), filepath.Join(t.TempDir(), "store")); err != nil {
					t.Fatal(err)
				}
				t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "new-claude"))
				args = append(args, "--copy")
			}
			t.Chdir(e.project)
			write(t, projectConfigFile(e.project), "")
			check := unchangedRegistration(t, e)
			stderr := expectAddExit(t, 1, args)
			if !strings.Contains(stderr, "reinstate a matching file") || !strings.Contains(stderr, "exclude util-skill") || strings.Contains(stderr, "mv ") {
				t.Errorf("expected file-rule guidance without moving the dormant skill: %s", stderr)
			}
			if got := readString(t, path); got != original {
				t.Errorf("re-add displaced the distro copy: %q", got)
			}
			check()
		})
	}
}

func TestGlobalReaddPreservesUnclaimedHomeDestination(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := globalReaddWithNewSharedSkill(t, e)
	path := filepath.Join(e.home, ".claude", "skills", "shared", "SKILL.md")
	write(t, path, "original unclaimed skill\n")
	write(t, projectConfigFile(e.project), "")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, args)
	if !strings.Contains(stderr, "shared") || readString(t, path) != "original unclaimed skill\n" {
		t.Errorf("unclaimed skill was not preserved: %s", stderr)
	}
	check()
	_, command, ok := strings.Cut(strings.TrimSpace(stderr), "move it aside before re-adding: ")
	if !ok {
		t.Fatalf("no move-aside command: %s", stderr)
	}
	if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
		t.Fatalf("move-aside failed: %v: %s", err, out)
	}
	expectAddExit(t, 0, args)
	saved, err := filepath.Glob(filepath.Join(e.home, ".gap", "saved-skill.*", "shared", "SKILL.md"))
	if err != nil || len(saved) != 1 || readString(t, saved[0]) != "original unclaimed skill\n" {
		t.Fatalf("manual copy not preserved: %v, %v", saved, err)
	}
}

func TestGlobalReaddPreservesSkillCategory(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := globalReaddWithNewSharedSkill(t, e)
	nested := filepath.Join(e.home, ".agents", "skills", "shared", "nested", "SKILL.md")
	write(t, nested, "manual nested skill\n")
	write(t, projectConfigFile(e.project), "")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, args)
	if !strings.Contains(stderr, "category directory with nested skills (nested)") || strings.Contains(stderr, "mv ") || !strings.Contains(stderr, "exclude") {
		t.Errorf("expected category and exclusion guidance: %s", stderr)
	}
	if readString(t, nested) != "manual nested skill\n" {
		t.Fatal("nested skill changed")
	}
	check()
}

func TestGlobalReaddKeepsCategoryAtFormerAgentDir(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
	expectAddExit(t, 0, args)
	old := filepath.Join(e.home, ".claude", "skills", "util-skill")
	original := readString(t, filepath.Join(old, "SKILL.md"))
	if err := os.Remove(filepath.Join(old, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(old, "nested", "SKILL.md")
	write(t, nested, "manual nested skill\n")
	newAgent := filepath.Join(e.home, "new-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", newAgent)
	expectAddExit(t, 0, args)
	if got := readString(t, filepath.Join(newAgent, "skills", "util-skill", "SKILL.md")); got != original {
		t.Fatalf("new Claude copy differs: %q", got)
	}
	if got := readString(t, nested); got != "manual nested skill\n" {
		t.Fatalf("old nested skill changed: %q", got)
	}
}

func TestGlobalReaddMoveAsideKeepsRelativeLink(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := append(globalReaddWithNewSharedSkill(t, e), "-a", "windsurf")
	target := filepath.Join(e.home, "user's manual skill")
	write(t, filepath.Join(target, "SKILL.md"), "manual skill\n")
	dir := filepath.Join(e.home, ".codeium", "windsurf", "skills")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "shared")
	if err := os.Symlink("../../../user's manual skill", link); err != nil {
		t.Fatal(err)
	}
	stderr := expectAddExit(t, 1, args)
	_, command, ok := strings.Cut(strings.TrimSpace(stderr), "move it aside before re-adding: ")
	if !ok {
		t.Fatalf("no move-aside command: %s", stderr)
	}
	if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
		t.Fatalf("move-aside failed: %v: %s", err, out)
	}
	expectAddExit(t, 0, args)
	var saved []string
	for _, pattern := range []string{filepath.Join(dir, ".saved-skill.*"), filepath.Join(e.home, ".gap", "saved-skill.*", "shared")} {
		paths, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		saved = append(saved, paths...)
	}
	if len(saved) != 1 || !sameFile(saved[0], target) || readString(t, filepath.Join(saved[0], "SKILL.md")) != "manual skill\n" {
		t.Fatalf("saved link no longer reaches the manual skill: %v", saved)
	}
}

func TestGlobalReaddVerifiesPreviousInstallWithoutLedger(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args[:len(args)-1])
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	delete(state.Components, "util")
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	lk, err := readLock(userConfigDir(e.home))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(storePath(e.home, "util", lk.Components["util"].Commit), filepath.Join(t.TempDir(), "store")); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(e.home, ".agents", "skills", "util-skill", "metadata.json")
	write(t, extra, "local bytes\n")
	expectAddExit(t, 1, args)
	if got := readString(t, extra); got != "local bytes\n" {
		t.Fatalf("re-add replaced local metadata: %q", got)
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	expectAddExit(t, 0, args)
	if info, err := os.Lstat(filepath.Join(e.home, ".claude", "skills", "util-skill")); err != nil || !info.IsDir() {
		t.Fatalf("re-add did not convert the verified link to a copy: %v", err)
	}
}

func TestGlobalReaddAfterRecordLoss(t *testing.T) {
	for _, mode := range []string{"project-enabled", "edited-link-target"} {
		t.Run(mode, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "-a", "windsurf"}
			expectAddExit(t, 0, args)
			user := userConfigFile(e.home)
			project := projectConfigFile(e.project)
			write(t, project, "")
			if mode == "project-enabled" {
				write(t, user, readString(t, user)+"[components.util.skills.util-skill]\nload = \"off\"\n")
				write(t, project, "[components.util.skills.util-skill]\nload = \"always\"\n")
				expectAddExit(t, 0, args)
			}
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			delete(state.Components, "util")
			if err := writeState(e.home, state); err != nil {
				t.Fatal(err)
			}
			canonical := filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md")
			claude := filepath.Join(e.home, ".claude", "skills", "util-skill", "SKILL.md")
			if mode == "project-enabled" {
				updated := readString(t, canonical) + "\nupdated upstream\n"
				write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), updated)
				commitAll(t, e.remote)
				expectAddExit(t, 0, append(args, "--copy"))
				if readString(t, claude) != updated {
					t.Fatal("project-selected skill was not updated")
				}
				return
			}
			check := unchangedRegistration(t, e)
			write(t, canonical, "local edit\n")
			expectAddExit(t, 1, append(args, "--copy"))
			for _, path := range []string{claude, filepath.Join(e.home, ".codeium", "windsurf", "skills", "util-skill", "SKILL.md")} {
				if readString(t, path) != "local edit\n" {
					t.Errorf("agent no longer sees its edit at %s", path)
				}
			}
			check()
		})
	}
}

func TestGlobalReaddAllowsProjectSkillWhenHomeIsNestedInCheckout(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	outer := t.TempDir()
	write(t, filepath.Join(outer, "marker"), "outer\n")
	commitAll(t, outer)
	e.home = filepath.Join(outer, "nested-home")
	if err := os.MkdirAll(e.home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", e.home)
	args := globalReaddWithNewSharedSkill(t, e)
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"shared\"]\n[components.dist.skills.shared]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n")
	write(t, filepath.Join(e.home, "astro.config.mjs"), "")
	t.Chdir(e.home)
	resolved, err := invokingProjectRoot()
	if err != nil || !sameInstallRoot(resolved, outer) {
		t.Fatalf("home resolves to %q, want %q: %v", resolved, outer, err)
	}
	t.Chdir(e.project)
	expectAddExit(t, 0, args)
	if got := readString(t, filepath.Join(e.home, ".agents", "skills", "shared", "SKILL.md")); !strings.Contains(got, "replacement") {
		t.Fatalf("re-add did not install candidate: %q", got)
	}
}

func TestGlobalReaddPreservesConfiguredHomeSkillFromSeparateProject(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := globalReaddWithNewSharedSkill(t, e)
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"shared\"]\n[components.dist.skills.shared]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n")
	write(t, filepath.Join(e.home, "astro.config.mjs"), "")
	path := filepath.Join(e.home, ".agents", "skills", "shared", "SKILL.md")
	const original = "---\nname: shared\ndescription: home owner\n---\noriginal home skill\n"
	write(t, path, original)

	for _, root := range []string{e.home, e.project} {
		t.Chdir(root)
		stderr := expectAddExit(t, 1, args)
		if !strings.Contains(stderr, "skill shared is already installed by dist") {
			t.Errorf("re-add from %s did not name the configured owner: %s", root, stderr)
		}
		if got := readString(t, path); got != original {
			t.Errorf("re-add from %s replaced the home skill with %q", root, got)
		}
	}
}

func TestReaddMaskedProjectOwnerAtHome(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	e.project = e.home
	t.Chdir(e.home)
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"util-skill\"]\n[components.dist.skills.util-skill]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n")
	write(t, filepath.Join(e.home, "astro.config.mjs"), "")
	write(t, projectConfigFile(e.home), "[components.dist.skills.util-skill]\nload = \"off\"\n")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, append(args, "-a", "windsurf"))
	if !strings.Contains(stderr, "skill util-skill is already installed by dist") || e.exists(".codeium/windsurf/skills/util-skill/SKILL.md") {
		t.Errorf("expected masked project owner to block home install: %s", stderr)
	}
	check()
}

func TestGlobalAddFromHomePreservesProjectSkill(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	t.Chdir(e.home)
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"util-skill\"]\n[components.dist.skills.util-skill]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n")
	write(t, filepath.Join(e.home, "astro.config.mjs"), "")
	path := filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md")
	const original = "project-owned skill\n"
	write(t, path, original)

	expectHomeSkillProtected(t, e, path, original)
}

func TestRemoveReleasesRetainedFormerSkill(t *testing.T) {
	for _, category := range []string{"root", "deep", "none"} {
		t.Run("category-"+category, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
			expectAddExit(t, 0, args)
			old := filepath.Join(e.home, ".claude", "skills", "util-skill")
			if category != "none" {
				if err := os.Remove(filepath.Join(old, "SKILL.md")); err != nil {
					t.Fatal(err)
				}
			}
			nested := filepath.Join(old, "nested", "SKILL.md")
			if category == "deep" {
				nested = filepath.Join(old, "topic", "child", "SKILL.md")
			}
			write(t, nested, "---\nname: nested\ndescription: manually installed\n---\nunrelated user's nested skill\n")
			asset := filepath.Join(old, "nested", "tool.sh")
			write(t, asset, "#!/bin/sh\nprintf 'original user bytes\\n'\n")
			if err := os.Chmod(asset, 0751); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("tool.sh", filepath.Join(old, "nested", "tool-link")); err != nil {
				t.Fatal(err)
			}
			before := reviewSnapshot(t, old)
			newAgent := filepath.Join(e.home, "new-claude")
			t.Setenv("CLAUDE_CONFIG_DIR", newAgent)
			expectAddExit(t, 0, args)
			if !sameSnapshot(before, reviewSnapshot(t, old)) {
				t.Fatal("re-add modified the retained former copy")
			}
			newSkill := filepath.Join(newAgent, "skills", "util-skill", "SKILL.md")
			if !fileExists(newSkill) {
				t.Fatal("new destination was not installed")
			}
			installed := readString(t, newSkill)
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"remove", "util"}) })
			if code != 0 {
				t.Fatalf("remove failed: %s\n%s", stderr, out)
			}
			if !strings.Contains(out, "Kept "+old) {
				t.Fatalf("remove did not say it kept the former copy:\n%s", out)
			}
			if !sameSnapshot(before, reviewSnapshot(t, old)) {
				t.Fatal("remove moved or changed the retained former copy")
			}
			if _, err := os.Lstat(filepath.Dir(newSkill)); !os.IsNotExist(err) {
				t.Fatalf("new managed copy was not removed: %v", err)
			}
			backups, _ := filepath.Glob(filepath.Join(e.home, ".gap", "backups", "*", "new-claude", "skills", "util-skill", "SKILL.md"))
			if len(backups) != 1 || readString(t, backups[0]) != installed {
				t.Fatalf("managed copy backup: %v", backups)
			}
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			if _, remains := state.Components["util"]; remains {
				t.Fatal("removed package stayed registered")
			}
		})
	}
}

func TestGlobalReaddInstallsPastUnhashableFormerCopy(t *testing.T) {
	for _, failure := range []string{"nested-uncommitted-git", "unreadable-file"} {
		t.Run(failure, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
			expectAddExit(t, 0, args)
			dist := t.TempDir()
			write(t, filepath.Join(dist, utilityManifestName), readdManifest)
			write(t, filepath.Join(dist, "skills", "util-skill", "SKILL.md"), "---\nname: util-skill\ndescription: distro\n---\ndormant distro\n")
			commit, tree := commitAll(t, dist)
			write(t, filepath.Join(e.repo, "gap.toml"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nrepo = %q\nref = \"master\"\nnames = [\"util-skill\"]\nagents = [\"claude-code\"]\n[components.dist.skills.util-skill]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n", dist))
			write(t, filepath.Join(e.repo, "gap.lock"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nref = \"master\"\ncommit = %q\ntree = %q\n", commit, tree))
			old := filepath.Join(e.home, ".claude", "skills", "util-skill")
			skill := filepath.Join(old, "SKILL.md")
			original := readString(t, skill)
			if failure == "nested-uncommitted-git" {
				nested := filepath.Join(old, "nested-repo")
				if err := os.MkdirAll(nested, 0700); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("git", "init", "-q", "-b", "master", nested)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("nested git init failed: %v %s", err, out)
				}
				write(t, filepath.Join(nested, "uncommitted.txt"), "uncommitted local work\n")
			} else {
				if err := os.Chmod(skill, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(skill, 0644) })
				if _, err := os.ReadFile(skill); err == nil {
					t.Skip("this process can read a mode 000 file")
				}
			}
			if _, err := treeHash(old); err == nil {
				t.Fatal("fingerprint error not established")
			}
			newAgent := filepath.Join(e.home, "new-claude")
			t.Setenv("CLAUDE_CONFIG_DIR", newAgent)
			expectAddExit(t, 0, args)
			installed := filepath.Join(newAgent, "skills", "util-skill", "SKILL.md")
			if !fileExists(installed) {
				t.Fatal("free destination was not installed")
			}
			if failure == "unreadable-file" {
				if err := os.Chmod(skill, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if readString(t, skill) != original {
				t.Fatal("former skill bytes changed")
			}
			if failure == "nested-uncommitted-git" && readString(t, filepath.Join(old, "nested-repo", "uncommitted.txt")) != "uncommitted local work\n" {
				t.Fatal("uncommitted nested work changed")
			}
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(state.Components["util"].Dests[e.home]["util-skill"], old) {
				t.Fatal("unhashable former copy was dropped from the record")
			}
			if failure != "nested-uncommitted-git" {
				return
			}
			write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n")
			before := reviewSnapshot(t, old)
			installedText := readString(t, installed)
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"remove", "util"}) })
			if code != 0 {
				t.Fatalf("remove failed: %s\n%s", stderr, out)
			}
			if !strings.Contains(out, "Kept "+old) || !sameSnapshot(before, reviewSnapshot(t, old)) {
				t.Fatalf("remove did not keep the unhashable former copy:\n%s", out)
			}
			if _, err := os.Lstat(filepath.Dir(installed)); !os.IsNotExist(err) {
				t.Fatalf("new managed copy was not removed: %v", err)
			}
			backups, _ := filepath.Glob(filepath.Join(e.home, ".gap", "backups", "*", "new-claude", "skills", "util-skill", "SKILL.md"))
			if len(backups) != 1 || readString(t, backups[0]) != installedText {
				t.Fatalf("managed copy backup: %v", backups)
			}
		})
	}
}

func TestRemoveKeepsBundledNestedSkill(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), "---\nname: example\ndescription: bundled\n---\nbundled example\n")
	commitAll(t, e.remote)
	expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
	dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
	if !fileExists(filepath.Join(dir, "examples", "SKILL.md")) {
		t.Fatal("bundled nested skill was not installed")
	}
	var code int
	out, stderr := captureStd(t, func() { code = run([]string{"remove", "util"}) })
	if code != 0 {
		t.Fatalf("remove failed: %s\n%s", stderr, out)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("matching bundled copy stayed installed: %v\n%s", err, out)
	}
}

func TestReaddRefusesNestedSkillAtCurrentDestination(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
	expectAddExit(t, 0, args)
	dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
	nested := filepath.Join(dir, "nested", "SKILL.md")
	write(t, nested, "---\nname: nested\ndescription: manual\n---\nmanual nested skill\n")
	away := filepath.Join(e.home, "away-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", away)
	expectAddExit(t, 0, args)
	if readString(t, nested) != "---\nname: nested\ndescription: manual\n---\nmanual nested skill\n" {
		t.Fatal("former nested skill changed")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	stderr := expectAddExit(t, 1, args)
	if !strings.Contains(stderr, "nested skills") || !strings.Contains(stderr, "exclude util-skill") {
		t.Fatalf("expected nested-skill refusal: %s", stderr)
	}
	if readString(t, nested) != "---\nname: nested\ndescription: manual\n---\nmanual nested skill\n" {
		t.Fatal("current destination nested skill changed")
	}
}

func TestProjectReaddRefusesChangedNestedSkill(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addProjectArgs("add", e.remote, "--id", "util", "-y", "-a", "claude-code", "--copy")
	expectAddExit(t, 0, args)
	dir := filepath.Join(e.project, ".claude", "skills", "util-skill")
	nested := filepath.Join(dir, "examples", "SKILL.md")
	write(t, nested, "---\nname: example\ndescription: local\n---\nlocal nested skill\n")
	write(t, filepath.Join(dir, "note.txt"), "local note\n")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, args)
	if !strings.Contains(stderr, "nested skills the record does not") || !strings.Contains(stderr, "exclude util-skill") {
		t.Fatalf("expected nested-skill refusal after the parent changed: %s", stderr)
	}
	if readString(t, nested) != "---\nname: example\ndescription: local\n---\nlocal nested skill\n" {
		t.Fatal("project nested skill changed")
	}
	check()
}

func sharedReaddOwners(t *testing.T, e *utilityEnv) string {
	t.Helper()
	quietStdout(t)
	expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
	write(t, userConfigFile(e.home), readString(t, userConfigFile(e.home))+fmt.Sprintf("[components.other]\nrepo = %q\nref = \"master\"\nagents = [\"claude-code\"]\ncopy = true\n", e.remote))
	if code := run([]string{"update", "other"}); code != 0 {
		t.Fatalf("update other exited %d", code)
	}
	return filepath.Join(e.home, ".claude", "skills", "util-skill")
}

func TestRemoveSharedOwnersKeepNestedSkillTheRecordLacks(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	dir := sharedReaddOwners(t, e)
	nested := filepath.Join(dir, "examples", "SKILL.md")
	write(t, nested, "---\nname: example\ndescription: manual\n---\nmanual nested skill\n")
	for _, id := range []string{"util", "other"} {
		if code := run([]string{"remove", id}); code != 0 {
			t.Fatalf("remove %s exited %d", id, code)
		}
	}
	if readString(t, nested) != "---\nname: example\ndescription: manual\n---\nmanual nested skill\n" {
		t.Fatal("removing both owners moved the nested skill")
	}
}

func TestRemoveSharedOwnersBackUpEditedBundledNestedSkill(t *testing.T) {
	for _, records := range []string{"current", "mixed"} {
		t.Run(records, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), "---\nname: example\ndescription: bundled\n---\nbundled example\n")
			commitAll(t, e.remote)
			dir := sharedReaddOwners(t, e)
			write(t, filepath.Join(dir, "note.txt"), "local note\n")
			if records == "mixed" {
				state, err := readState(e.home)
				if err != nil {
					t.Fatal(err)
				}
				other := state.Components["other"]
				other.DestNested = nil
				state.Components["other"] = other
				if err := writeState(e.home, state); err != nil {
					t.Fatal(err)
				}
			}
			if code := run([]string{"remove", "util"}); code != 0 {
				t.Fatal("remove util failed")
			}
			if _, err := os.Lstat(filepath.Join(dir, "note.txt")); err != nil {
				t.Fatalf("shared transfer moved the destination: %v", err)
			}
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := state.Components["other"].DestNested[realOr(dir)]; !ok {
				t.Fatal("shared transfer dropped the nested-skill record")
			}
			var code int
			out, stderr := captureStd(t, func() { code = run([]string{"remove", "other"}) })
			if code != 0 || !strings.Contains(out, "Kept your edited copy at") {
				t.Fatalf("last owner did not back up the edited copy: code %d\n%s\n%s", code, out, stderr)
			}
			if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("edited copy with a bundled nested skill stayed in place: %v", err)
			}
		})
	}
}

type reviewEntry struct {
	Mode os.FileMode
	Data string
}

func reviewSnapshot(t *testing.T, root string) map[string]reviewEntry {
	t.Helper()
	entries := map[string]reviewEntry{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		entry := reviewEntry{Mode: info.Mode()}
		if info.Mode()&os.ModeSymlink != 0 {
			entry.Data, err = os.Readlink(path)
		} else if info.Mode().IsRegular() {
			var data []byte
			data, err = os.ReadFile(path)
			entry.Data = string(data)
		}
		if err != nil {
			return err
		}
		entries[rel] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func sameSnapshot(a, b map[string]reviewEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for name, entry := range a {
		if b[name] != entry {
			return false
		}
	}
	return true
}

func TestGlobalAddFromHomePreservesRecordedProjectSkill(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	t.Chdir(e.home)
	dist := t.TempDir()
	const original = "---\nname: util-skill\ndescription: distro\n---\noriginal\n"
	write(t, filepath.Join(dist, "skills", "util-skill", "SKILL.md"), original)
	commit, tree := commitAll(t, dist)
	write(t, filepath.Join(e.repo, "gap.toml"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nrepo = %q\nref = \"master\"\nnames = [\"util-skill\"]\nagents = [\"codex\"]\n[components.dist.skills.util-skill]\nload = \"project\"\nwhen.files = [\"astro.config.*\"]\n", dist))
	write(t, filepath.Join(e.repo, "gap.lock"), fmt.Sprintf("schema = \"2\"\n[components.dist]\nref = \"master\"\ncommit = %q\ntree = %q\n", commit, tree))
	write(t, filepath.Join(e.home, "astro.config.mjs"), "")
	expectAddExit(t, 0, []string{"restore", "dist"})
	path := filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md")
	if got := readString(t, path); got != original {
		t.Fatalf("restore installed %q", got)
	}
	root, err := invokingProjectRoot()
	if err != nil {
		t.Fatal(err)
	}
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(state.Components["dist"].ProjectSkills[root], "util-skill") {
		t.Fatal("restore did not record the project skill")
	}
	write(t, projectConfigFile(e.home), "[components.dist.skills.util-skill]\nload = \"off\"\n")
	expectHomeSkillProtected(t, e, path, original)
}

func expectHomeSkillProtected(t *testing.T, e *utilityEnv, path, original string) {
	t.Helper()
	stderr := expectAddExit(t, 1, addGlobalArgs("add", e.remote, "--id", "util"))
	if !strings.Contains(stderr, "skill util-skill is already installed by dist") {
		t.Errorf("missing project owner: %s", stderr)
	}
	if got := readString(t, path); got != original {
		t.Errorf("global add replaced project skill with %q", got)
	}
	if fileExists(userConfigFile(e.home)) || fileExists(filepath.Join(userConfigDir(e.home), "gap.lock")) {
		t.Error("rejected add wrote a registration or lock")
	}
}

func TestAddProjectCannotMaskGlobalOwner(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = \"fixture/dist\"\nref = \"master\"\nnames = [\"util-skill\"]\n")
	write(t, projectConfigFile(e.project), "[components.dist]\nenabled = false\n")
	stderr := expectAddExit(t, 1, addGlobalArgs("add", e.remote, "--id", "util"))
	if !strings.Contains(stderr, "skill util-skill is already installed by dist") || fileExists(userConfigFile(e.home)) {
		t.Errorf("masked owner should prevent registration: %s", stderr)
	}
}

func TestReaddMalformedUserConfigPath(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	path := userConfigFile(e.home)
	text := readString(t, path) + "enabled = \"false\"\n"
	write(t, path, text)
	stderr := expectAddExit(t, 1, args)
	if !strings.Contains(stderr, path) || !strings.Contains(stderr, "enabled") || readString(t, path) != text {
		t.Errorf("malformed user setting not preserved and identified: %s", stderr)
	}
}

func TestReaddDuplicateUserKeyNamesPath(t *testing.T) {
	e := newUtilityEnv(t, readdManifest)
	args := addGlobalArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, args)
	path := userConfigFile(e.home)
	text := readString(t, path) + "ref = \"other\"\n"
	write(t, path, text)
	stderr := expectAddExit(t, 1, args)
	if !strings.Contains(stderr, path) || !strings.Contains(stderr, "duplicate") || !strings.Contains(stderr, "ref") || readString(t, path) != text {
		t.Errorf("duplicate user key not preserved and identified: %s", stderr)
	}
}

func TestReaddMaskedGlobalSource(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"moved\"]\n")
	source := filepath.Join(e.remote, "skills")
	write(t, filepath.Join(source, "moved", "SKILL.md"), "---\nname: moved\ndescription: test\n---\n")
	commitAll(t, e.remote)
	args := addGlobalArgs("add", source, "--id", "util")
	expectAddExit(t, 0, args)
	if err := os.Rename(filepath.Join(source, "moved"), filepath.Join(e.remote, "moved")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, e.remote)
	write(t, projectConfigFile(e.project), "[components.util.skills.moved]\nload = \"off\"\n")
	check := unchangedRegistration(t, e)
	stderr := expectAddExit(t, 1, append(args, "-s", "util-skill"))
	if !strings.Contains(stderr, "no source for selected skill moved") {
		t.Errorf("missing source not identified: %s", stderr)
	}
	check()
}

const bundledExample = "---\nname: example\ndescription: bundled\n---\nbundled example\n"

func bundledUtilEnv(t *testing.T) *utilityEnv {
	t.Helper()
	e := newUtilityEnv(t, readdManifest)
	write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), bundledExample)
	write(t, filepath.Join(e.remote, "skills", "util-skill", "topic", "child", "SKILL.md"), bundledExample)
	commitAll(t, e.remote)
	return e
}

func removeUtil(t *testing.T) string {
	t.Helper()
	var code int
	out, stderr := captureStd(t, func() { code = run([]string{"remove", "util"}) })
	if code != 0 {
		t.Fatalf("remove failed: %s\n%s", stderr, out)
	}
	return out
}

func linkNestedSkill(t *testing.T, dir, how string) string {
	t.Helper()
	ext := t.TempDir()
	write(t, filepath.Join(ext, "SKILL.md"), "---\nname: linked\ndescription: user\n---\nlinked skill\n")
	if how == "dir" {
		if err := os.Symlink(ext, filepath.Join(dir, "linked")); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(dir, "linked", "SKILL.md")
	}
	if err := os.MkdirAll(filepath.Join(dir, "mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(ext, "SKILL.md"), filepath.Join(dir, "mine", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "mine", "SKILL.md")
}

func TestRemoveKeepsSkillCategory(t *testing.T) {
	for _, child := range []string{"bundled", "deep", "dir", "manifest"} {
		t.Run(child, func(t *testing.T) {
			e := bundledUtilEnv(t)
			expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
			dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
			if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
				t.Fatal(err)
			}
			nested := filepath.Join(dir, "examples", "SKILL.md")
			if child == "deep" {
				if err := os.RemoveAll(filepath.Join(dir, "examples")); err != nil {
					t.Fatal(err)
				}
				nested = filepath.Join(dir, "topic", "child", "SKILL.md")
			} else if child != "bundled" {
				if err := os.RemoveAll(filepath.Join(dir, "examples")); err != nil {
					t.Fatal(err)
				}
				nested = linkNestedSkill(t, dir, child)
			}
			out := removeUtil(t)
			if !fileExists(nested) || !strings.Contains(out, "it became a skill category") {
				t.Fatalf("remove moved the category's nested skill or hid why:\n%s", out)
			}
		})
	}
}

func TestRemoveKeepsLinkedNestedSkill(t *testing.T) {
	for _, how := range []string{"dir", "manifest"} {
		t.Run(how, func(t *testing.T) {
			e := newUtilityEnv(t, readdManifest)
			expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
			dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
			nested := linkNestedSkill(t, dir, how)
			out := removeUtil(t)
			if !fileExists(nested) || !strings.Contains(out, "Kept "+dir) {
				t.Fatalf("remove moved a linked nested skill:\n%s", out)
			}
		})
	}
}

func dropNestedRecord(t *testing.T, home string) {
	t.Helper()
	state, err := readState(home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["util"]
	entry.DestNested = nil
	state.Components["util"] = entry
	if err := writeState(home, state); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveKeepsNewNestedSkillWithOlderRecord(t *testing.T) {
	for _, layout := range []string{"global", "project", "rename"} {
		t.Run(layout, func(t *testing.T) {
			e := bundledUtilEnv(t)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
			dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
			switch layout {
			case "project":
				args = addProjectArgs("add", e.remote, "--id", "util", "-y", "-a", "claude-code", "--copy")
				dir = filepath.Join(e.project, ".claude", "skills", "util-skill")
			case "rename":
				args = append(args, "-s", "util-skill", "--rename", "alias")
				dir = filepath.Join(e.home, ".claude", "skills", "alias")
			}
			expectAddExit(t, 0, args)
			dropNestedRecord(t, e.home)
			write(t, filepath.Join(dir, "mine", "SKILL.md"), "---\nname: mine\ndescription: user\n---\nmine\n")
			out := removeUtil(t)
			if !fileExists(filepath.Join(dir, "mine", "SKILL.md")) || !strings.Contains(out, "it holds nested skills the record does not") {
				t.Fatalf("remove moved a new nested skill under an older record:\n%s", out)
			}
		})
	}
}

func unverifiableRecord(t *testing.T, home, dir string) {
	t.Helper()
	dropNestedRecord(t, home)
	state, err := readState(home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["util"]
	entry.DestTrees[realOr(dir)] = strings.Repeat("0", 40)
	state.Components["util"] = entry
	if err := writeState(home, state); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveKeepsCopyWhoseOlderRecordNoStoreRenders(t *testing.T) {
	e := bundledUtilEnv(t)
	expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
	dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
	unverifiableRecord(t, e.home, dir)
	out := removeUtil(t)
	if !fileExists(filepath.Join(dir, "examples", "SKILL.md")) || !strings.Contains(out, "it holds nested skills the record does not") {
		t.Fatalf("remove moved nested skills it could not verify:\n%s", out)
	}
}

func TestRemoveBacksUpEditedAliasMovedToAnotherSource(t *testing.T) {
	for _, layout := range []string{"own-name", "linked-manifest"} {
		t.Run(layout, func(t *testing.T) {
			manifest := "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"alias\"]\n"
			if layout == "linked-manifest" {
				manifest = ""
			}
			e := newUtilityEnv(t, manifest)
			write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), bundledExample)
			write(t, filepath.Join(e.remote, "skills", "alias", "SKILL.md"), "---\nname: alias\ndescription: other\n---\nother\n")
			if layout == "linked-manifest" {
				src := filepath.Join(e.remote, "skills", "util-skill")
				write(t, filepath.Join(src, "doc", "main.md"), readString(t, filepath.Join(src, "SKILL.md")))
				if err := os.Remove(filepath.Join(src, "SKILL.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join("doc", "main.md"), filepath.Join(src, "SKILL.md")); err != nil {
					t.Fatal(err)
				}
			}
			commitAll(t, e.remote)
			base := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
			expectAddExit(t, 0, append(slices.Clone(base), "-s", "util-skill", "--rename", "alias"))
			dir := filepath.Join(e.home, ".claude", "skills", "alias")
			if !fileExists(filepath.Join(dir, "examples", "SKILL.md")) {
				t.Fatal("bundled nested skill was not installed")
			}
			dropNestedRecord(t, e.home)
			write(t, filepath.Join(dir, "SKILL.md"), readString(t, filepath.Join(dir, "SKILL.md"))+"local edit\n")
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "claude-next"))
			expectAddExit(t, 0, append(slices.Clone(base), "-s", "alias"))
			out := removeUtil(t)
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Fatalf("an edited alias with unchanged bundled skills stayed installed: %v\n%s", err, out)
			}
		})
	}
}

func TestReaddProjectKeepsBaseRegistrationForLaterSkill(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"z-skill\", \"other\"]\n")
	write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), bundledExample)
	write(t, filepath.Join(e.remote, "skills", "z-skill", "SKILL.md"), "---\nname: z-skill\ndescription: z\n---\nz\n")
	write(t, filepath.Join(e.remote, "skills", "other", "SKILL.md"), "---\nname: other\ndescription: other\n---\nother\n")
	commitAll(t, e.remote)
	expectAddExit(t, 0, addProjectArgs("add", e.remote, "--id", "util", "-y", "-a", "claude-code", "--copy", "-s", "util-skill"))
	util := filepath.Join(e.project, ".claude", "skills", "util-skill")
	if !fileExists(filepath.Join(util, "examples", "SKILL.md")) {
		t.Fatal("project copy was not installed")
	}
	for _, root := range []string{".claude", ".agents"} {
		write(t, filepath.Join(e.project, root, "skills", "z-skill", "SKILL.md"), readString(t, filepath.Join(e.remote, "skills", "z-skill", "SKILL.md")))
	}
	dropNestedRecord(t, e.home)
	var code int
	out, stderr := captureStd(t, func() {
		code = run(addProjectArgs("add", e.remote, "--id", "util", "-y", "-a", "claude-code", "--copy", "-s", "other", "--rename", "z-skill"))
	})
	if code != 0 || strings.Contains(stderr, "cannot verify ownership") || !fileExists(filepath.Join(e.project, ".claude", "skills", "z-skill", "SKILL.md")) {
		t.Fatalf("re-add refused a copy that matches the locked render: code %d\n%s\n%s", code, out, stderr)
	}
	if strings.Contains(stderr, "z-skill") && strings.Contains(stderr, "refus") {
		t.Fatalf("re-add refused a copy that matches the previous lock: %s", stderr)
	}
}

func TestRemoveKeepsUserSkillInAliasMovedToAnotherSource(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"other-skill\"]\n")
	write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), bundledExample)
	write(t, filepath.Join(e.remote, "skills", "other-skill", "SKILL.md"), "---\nname: other-skill\ndescription: other\n---\nother\n")
	commitAll(t, e.remote)
	base := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy", "--rename", "alias"}
	expectAddExit(t, 0, append(slices.Clone(base), "-s", "util-skill"))
	dir := filepath.Join(e.home, ".claude", "skills", "alias")
	dropNestedRecord(t, e.home)
	mine := filepath.Join(dir, "mine", "SKILL.md")
	write(t, mine, "---\nname: mine\ndescription: user\n---\nmine\n")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "claude-next"))
	expectAddExit(t, 0, append(slices.Clone(base), "-s", "other-skill"))
	out := removeUtil(t)
	if !fileExists(mine) {
		t.Fatalf("remove moved a user skill out of a retained alias:\n%s", out)
	}
}

func TestRemoveKeepsLinkedNestedSkillWithUnverifiableRecord(t *testing.T) {
	e := bundledUtilEnv(t)
	expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
	dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
	unverifiableRecord(t, e.home, dir)
	nested := linkNestedSkill(t, dir, "dir")
	out := removeUtil(t)
	if !fileExists(nested) || !strings.Contains(out, "it holds nested skills the record does not") {
		t.Fatalf("remove moved a linked nested skill under an unverifiable record:\n%s", out)
	}
}

func TestReaddRefusesNestedSkillWithUnverifiableRecord(t *testing.T) {
	for _, record := range []string{"unrendered", "no-tree"} {
		t.Run(record, func(t *testing.T) {
			e := bundledUtilEnv(t)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
			expectAddExit(t, 0, args)
			dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
			unverifiableRecord(t, e.home, dir)
			if record == "no-tree" {
				state, err := readState(e.home)
				if err != nil {
					t.Fatal(err)
				}
				delete(state.Components["util"].DestTrees, realOr(dir))
				if err := writeState(e.home, state); err != nil {
					t.Fatal(err)
				}
			}
			mine := filepath.Join(dir, "mine", "SKILL.md")
			write(t, mine, "---\nname: mine\ndescription: user\n---\nmine\n")
			stderr := expectAddExit(t, 1, args)
			if !fileExists(mine) || !strings.Contains(stderr, "nested skills the record does not") {
				t.Fatalf("re-add replaced a copy it could not verify: %s", stderr)
			}
		})
	}
}

func TestReaddAliasToAnotherSkillVerifiesOlderRecordWithPriorSource(t *testing.T) {
	for _, layout := range []string{"global", "project", "dropped-source", "project-named", "dropped-source-named"} {
		t.Run(layout, func(t *testing.T) {
			named := strings.HasSuffix(layout, "-named")
			layout = strings.TrimSuffix(layout, "-named")
			e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"other-skill\"]\n")
			if named {
				write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), "---\nname: Utility Helper\ndescription: util\n---\nutil\n")
			}
			write(t, filepath.Join(e.remote, "skills", "util-skill", "examples", "SKILL.md"), bundledExample)
			write(t, filepath.Join(e.remote, "skills", "other-skill", "SKILL.md"), "---\nname: other-skill\ndescription: other\n---\nother\n")
			commitAll(t, e.remote)
			base := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy", "--rename", "alias"}
			dir := filepath.Join(e.home, ".claude", "skills", "alias")
			if layout == "project" {
				base = addProjectArgs("add", e.remote, "--id", "util", "-y", "-a", "claude-code", "--copy", "--rename", "alias")
				dir = filepath.Join(e.project, ".claude", "skills", "alias")
			}
			expectAddExit(t, 0, append(slices.Clone(base), "-s", "util-skill"))
			if !fileExists(filepath.Join(dir, "examples", "SKILL.md")) {
				t.Fatal("bundled nested skill was not installed")
			}
			dropNestedRecord(t, e.home)
			write(t, filepath.Join(dir, "SKILL.md"), readString(t, filepath.Join(dir, "SKILL.md"))+"local edit\n")
			if layout == "dropped-source" {
				write(t, filepath.Join(e.remote, "gap-utility.toml"), "schema = \"1\"\nname = \"util\"\nskills = [\"other-skill\"]\n")
				commitAll(t, e.remote)
				captureStd(t, func() { run([]string{"update", "util"}) })
			}
			stderr := expectAddExit(t, 0, append(slices.Clone(base), "-s", "other-skill"))
			if strings.Contains(stderr, "nested skills the record does not") {
				t.Fatalf("re-add could not verify bundled children with the prior source: %s", stderr)
			}
		})
	}
}

func TestRemoveKeepsCategoryWithoutRecordedTree(t *testing.T) {
	for _, child := range []string{"regular", "linked"} {
		t.Run(child, func(t *testing.T) { removeKeepsCategoryWithoutRecordedTree(t, child) })
	}
}

func removeKeepsCategoryWithoutRecordedTree(t *testing.T, kind string) {
	e := bundledUtilEnv(t)
	expectAddExit(t, 0, []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"})
	dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["util"]
	delete(entry.DestTrees, realOr(dir))
	delete(entry.DestNested, realOr(dir))
	state.Components["util"] = entry
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "topic", "child", "SKILL.md")
	if kind == "linked" {
		ext := filepath.Join(t.TempDir(), "SKILL.md")
		write(t, ext, "---\nname: child\ndescription: user\n---\nchild\n")
		if err := os.MkdirAll(filepath.Dir(child), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(ext, child); err != nil {
			t.Fatal(err)
		}
	} else {
		write(t, child, "---\nname: child\ndescription: user\n---\nchild\n")
	}
	out := removeUtil(t)
	if !fileExists(child) || !strings.Contains(out, "it became a skill category") {
		t.Fatalf("remove moved a category the record has no tree for:\n%s", out)
	}
}

func TestRemoveBacksUpEditedCopyWithBundledSkill(t *testing.T) {
	for _, layout := range []string{"project", "older-pin", "metadata", "rename", "upgraded-project", "upgraded-older-pin", "upgraded-metadata", "upgraded-rename"} {
		t.Run(layout, func(t *testing.T) {
			upgraded := strings.HasPrefix(layout, "upgraded-")
			layout = strings.TrimPrefix(layout, "upgraded-")
			e := bundledUtilEnv(t)
			args := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy"}
			dir := filepath.Join(e.home, ".claude", "skills", "util-skill")
			switch layout {
			case "project":
				args = addProjectArgs("add", e.remote, "--id", "util", "-y", "-a", "claude-code", "--copy")
				dir = filepath.Join(e.project, ".claude", "skills", "util-skill")
			case "metadata":
				write(t, filepath.Join(e.remote, "skills", "util-skill", "metadata.json"), "{}\n")
				commitAll(t, e.remote)
			case "rename":
				args = append(args, "-s", "util-skill", "--rename", "alias")
				dir = filepath.Join(e.home, ".claude", "skills", "alias")
			}
			expectAddExit(t, 0, args)
			if !fileExists(filepath.Join(dir, "examples", "SKILL.md")) {
				t.Fatal("bundled nested skill was not installed")
			}
			write(t, filepath.Join(dir, "note.txt"), "local note\n")
			if layout == "older-pin" {
				write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), "---\nname: util-skill\ndescription: newer\n---\nnewer body\n")
				commitAll(t, e.remote)
				t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.home, "new-claude"))
				expectAddExit(t, 0, args)
			}
			if upgraded {
				dropNestedRecord(t, e.home)
			}
			out := removeUtil(t)
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Fatalf("edited copy with an unchanged bundled skill stayed installed: %v\n%s", err, out)
			}
		})
	}
}

func dropDestRecord(t *testing.T, home, name string) {
	t.Helper()
	state, err := readState(home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["util"]
	found := false
	for _, dests := range entry.Dests {
		for _, dir := range dests[name] {
			found = true
			delete(entry.DestTrees, realOr(dir))
			delete(entry.DestNested, realOr(dir))
		}
		delete(dests, name)
	}
	if !found {
		t.Fatalf("no destination record for %s", name)
	}
	state.Components["util"] = entry
	if err := writeState(home, state); err != nil {
		t.Fatal(err)
	}
}

func expectAliasReplaced(t *testing.T, stderr, dir, body string) {
	t.Helper()
	if strings.Contains(stderr, "cannot verify ownership") || !strings.Contains(readString(t, filepath.Join(dir, "SKILL.md")), body) {
		t.Fatalf("re-add refused an unrecorded alias that matches the prior render:\n%s", stderr)
	}
}

func TestReaddProjectAliasWithoutDestRecord(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"old-source\", \"other\"]\n")
	write(t, filepath.Join(e.remote, "skills", "old-source", "SKILL.md"), "---\nname: old-source\ndescription: old\n---\nold\n")
	write(t, filepath.Join(e.remote, "skills", "other", "SKILL.md"), "---\nname: other\ndescription: other\n---\nother body\n")
	commitAll(t, e.remote)
	base := addProjectArgs("add", e.remote, "--id", "util")
	expectAddExit(t, 0, append(slices.Clone(base), "-s", "util-skill"))
	expectAddExit(t, 0, append(slices.Clone(base), "-s", "old-source", "--rename", "z-skill"))
	if !strings.Contains(readString(t, projectConfigFile(e.project)), "from = \"old-source\"") || strings.Contains(readString(t, userConfigFile(e.home)), "old-source") {
		t.Fatal("the alias mapping is not only in the project config")
	}
	dropDestRecord(t, e.home, "z-skill")
	stderr := expectAddExit(t, 0, append(slices.Clone(base), "-s", "other", "--rename", "z-skill"))
	expectAliasReplaced(t, stderr, filepath.Join(e.project, ".claude", "skills", "z-skill"), "other body")
}

func lockedCommit(t *testing.T, home string) string {
	t.Helper()
	lk, err := readLock(userConfigDir(home))
	if err != nil {
		t.Fatal(err)
	}
	return lk.Components["util"].Commit
}

func readdAfterDroppedSource(t *testing.T, title string) {
	t.Helper()
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\", \"other-skill\"]\n")
	write(t, filepath.Join(e.remote, "skills", "util-skill", "SKILL.md"), "---\nname: "+title+"\ndescription: util\n---\nutil\n")
	write(t, filepath.Join(e.remote, "skills", "other-skill", "SKILL.md"), "---\nname: other-skill\ndescription: other\n---\nother body\n")
	commitAll(t, e.remote)
	base := []string{"add", e.remote, "--id", "util", "-g", "-y", "-a", "claude-code", "--copy", "--rename", "alias"}
	expectAddExit(t, 0, append(slices.Clone(base), "-s", "util-skill"))
	before := lockedCommit(t, e.home)
	write(t, filepath.Join(e.remote, "gap-utility.toml"), "schema = \"1\"\nname = \"util\"\nskills = [\"other-skill\"]\n")
	commitAll(t, e.remote)
	captureStd(t, func() { run([]string{"update", "util"}) })
	if lockedCommit(t, e.home) == before {
		t.Fatal("update did not advance the lock past the dropped source")
	}
	dropDestRecord(t, e.home, "alias")
	stderr := expectAddExit(t, 0, append(slices.Clone(base), "-s", "other-skill"))
	expectAliasReplaced(t, stderr, filepath.Join(e.home, ".claude", "skills", "alias"), "other body")
}

func TestReaddDroppedSourceAliasWithoutDestRecord(t *testing.T) {
	readdAfterDroppedSource(t, "util-skill")
}

func TestReaddManifestNamedSourceAliasWithoutDestRecord(t *testing.T) {
	readdAfterDroppedSource(t, "Utility Helper")
}
