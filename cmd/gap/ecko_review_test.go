package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEckoReviewNeverInstalledSurvivor(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["ecko"]
	entry.Installed = ""
	state.Components["ecko"] = entry
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	if err := removeUtility("echo"); err != nil {
		t.Fatal(err)
	}
	if !e.exists("uninstalled") {
		t.Fatal("installed owner was retired without uninstalling; survivor never installed")
	}
}

func TestEckoReviewCredentialFreeRefusal(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	var err error
	_, stderr := captureStd(t, func() { err = runAdd(addGlobalArgs("https://alice:review-secret@github.com/edheltzel/Ecko.git")) })
	if err == nil {
		t.Fatal("duplicate accepted")
	}
	if strings.Contains(err.Error()+stderr, "review-secret") || strings.Contains(err.Error()+stderr, "alice:") {
		t.Fatalf("credentials exposed: %v %s", err, stderr)
	}
}

func TestEckoReviewIdentity(t *testing.T) {
	for _, repo := range []string{"ssh://git@github.com:22/edheltzel/Ecko.git", "ssh://git@github.com:0022/edheltzel/Ecko.git", "https://github.com:443/edheltzel/Echo.git", "https://github.com:0443/edheltzel/Echo.git", "https://alice:secret@github.com/edheltzel/Ecko.git", "git@github.com:edheltzel/Ecko.git"} {
		if !eckoRepo(repo) {
			t.Errorf("identity bypass: %s", repo)
		}
	}
	for _, repo := range []string{"https://github.com.evil/edheltzel/Ecko", "ssh://git@github.com:2222/edheltzel/Ecko.git", "github.com/someone/Ecko"} {
		if eckoRepo(repo) {
			t.Errorf("foreign source accepted: %s", repo)
		}
	}
}

func TestEckoReviewMirrorRewriteAfterRefetch(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	config := filepath.Join(t.TempDir(), "gitconfig")
	write(t, config, "[url \""+e.remote+"\"]\n\tinsteadOf = https://github.com/edheltzel/Ecko.git\n")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	d, lk, err := registeredPins(e.repo, e.home)
	if err != nil {
		t.Fatal(err)
	}
	pin := lk.Components["ecko"]
	fetched, err := fetchCommit(e.home, d.Components["ecko"], pin)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := git(fetched, "remote", "get-url", "origin")
	if err != nil || origin != e.remote {
		t.Fatalf("mirror rewrite not active: origin=%q err=%v", origin, err)
	}
	store := storePath(e.home, "ecko", pin.Commit)
	if err := os.Rename(store, filepath.Join(e.home, "previous-store")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fetched, store); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"doctor"}); code != 0 {
		t.Fatalf("doctor rejected refetched store with mirror rewrite: exit %d", code)
	}
	commit, adapters, present := voiceAdapters(t, e.home, "ecko")
	if !e.exists("probed") || !present || commit != pin.Commit || strings.Join(adapters, ",") != "claude,codex" {
		t.Fatalf("refetched store not probed: present=%v commit=%s adapters=%v", present, commit, adapters)
	}
}

func TestEckoReviewRepoOnlyTrustChange(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, false)
	e.tty, e.answers = true, []string{"y"}
	if err := runAdd(addGlobalArgs(e.remote, "--id", "ecko")); err != nil {
		t.Fatal(err)
	}
	path := userConfigFile(e.home)
	write(t, path, strings.ReplaceAll(readString(t, path), e.remote, "github.com/edheltzel/Ecko")+"\n[trust]\nrepos = [\"edheltzel/*\"]\n")
	e.tty = false
	if err := doctorAll(); err == nil {
		t.Fatal("doctor accepted source whose origin differs from trusted repository")
	}
	if e.exists("probed") {
		t.Fatal("old local installer executed under official repository trust")
	}
}

func TestEckoReviewLocalOriginDuplicate(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	if _, err := git(e.remote, "remote", "add", "origin", "ssh://git@github.com:22/edheltzel/Ecko.git"); err != nil {
		t.Fatal(err)
	}
	if err := runAdd(addGlobalArgs(e.remote, "--id", "local-ecko")); err == nil {
		t.Fatal("local canonical-origin checkout bypassed service ownership")
	}
}

func TestEckoReviewSymlinkReport(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	script := filepath.Join(e.remote, "scripts", "install.sh")
	external := filepath.Join(t.TempDir(), "report.sh")
	write(t, external, eckoInstallScript)
	if err := os.Chmod(external, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, script); err != nil {
		t.Fatal(err)
	}
	commitAll(t, e.remote)
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	if err := doctorAll(); err == nil {
		t.Fatal("doctor accepted a report executable outside the verified tree")
	}
	if e.exists("probed") {
		t.Fatal("external report executable ran")
	}
}

func TestEckoReviewSkipsUnusedHistoricalStore(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["echo"]
	entry.Installed = strings.Repeat("a", 40)
	state.Components["echo"] = entry
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	if err := removeUtility("echo"); err != nil {
		t.Fatalf("redundant removal fetched an unused historical store: %v", err)
	}
	if e.exists("uninstalled") {
		t.Fatal("surviving service uninstalled")
	}
}

func TestEckoReviewRetirementBeforeCleanupFailure(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	path := filepath.Join(e.home, ".gap", "published.json")
	write(t, path, "broken ledger")
	if err := removeUtility("echo"); err == nil {
		t.Fatal("expected interrupted cleanup")
	}
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	if state.Components["echo"].Installed != "" {
		t.Fatal("retired alias still claims installed lifecycle ownership")
	}
	if e.exists("uninstalled") {
		t.Fatal("surviving service uninstalled")
	}
	write(t, path, "{}\n")
	if err := removeUtility("echo"); err != nil {
		t.Fatal(err)
	}
	if err := removeUtility("ecko"); err != nil {
		t.Fatal(err)
	}
	if !e.exists("uninstalled") {
		t.Fatal("final owner lost cleanup responsibility")
	}
}

func TestEckoReviewRefusesDualLifecycle(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	d, lk, err := registeredPins(e.repo, e.home)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := componentEntries(e.home, e.project, d, lk.Components); err == nil {
		t.Fatal("dual service owners accepted by install lifecycle")
	}
	before := readString(t, filepath.Join(userConfigDir(e.home), "gap.lock"))
	if err := updateUtilities("echo"); err == nil || !strings.Contains(err.Error(), "redundant") {
		t.Fatalf("update did not refuse dual owners before fetching: %v", err)
	}
	if got := readString(t, filepath.Join(userConfigDir(e.home), "gap.lock")); got != before {
		t.Fatal("refused update changed the lock")
	}
}

func TestEckoReviewExplicitPortAdd(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	for _, source := range []string{"ssh://git@github.com:22/edheltzel/Ecko.git", "https://github.com:443/edheltzel/Ecko.git"} {
		err := runAdd(addGlobalArgs(source, "--id", "new-ecko"))
		if err == nil || !strings.Contains(err.Error(), "already added as echo") {
			t.Fatalf("explicit port bypassed duplicate refusal: %v", err)
		}
	}
}

func TestEckoReviewDefaultOwnerRepair(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.echo]\nrepo = \"github.com/edheltzel/Echo\"\nref = \"master\"\n")
	err := runAdd(addGlobalArgs("github.com/edheltzel/Ecko"))
	if err == nil || !strings.Contains(err.Error(), "default package") || strings.Contains(err.Error(), "gap remove echo") {
		t.Fatalf("default owner has an impossible repair: %v", err)
	}
	if strings.Contains(err.Error(), "latest Ecko") || !strings.Contains(err.Error(), "selected ref") {
		t.Fatalf("repair promises to ignore pinned refs: %v", err)
	}
}

func TestEckoReviewSelectedSync(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	if _, err := git(e.repo, "init", "-q", "-b", "master"); err != nil {
		t.Fatal(err)
	}
	commitAll(t, e.repo)
	for _, args := range [][]string{{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}, {"update-ref", "refs/remotes/origin/master", "HEAD"}} {
		if _, err := git(e.repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	err := syncAll(syncOptions{Only: []string{"echo"}, Yes: true})
	if err == nil || !strings.Contains(err.Error(), "redundant") {
		t.Fatalf("selected sync bypassed full service ownership: %v", err)
	}
}

func TestEckoReviewDisabledInstalledOwner(t *testing.T) {
	for _, action := range []string{"sync", "install", "update"} {
		t.Run(action, func(t *testing.T) {
			e := newEckoEnv(t, eckoInstaller, true)
			e.addAs(t, "echo", "github.com/edheltzel/Echo")
			e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			entry := state.Components["ecko"]
			entry.Installed = ""
			state.Components["ecko"] = entry
			if err := writeState(e.home, state); err != nil {
				t.Fatal(err)
			}
			write(t, projectConfigFile(e.project), "[components.echo]\nenabled = false\n")
			if _, err := git(e.repo, "init", "-q", "-b", "master"); err != nil {
				t.Fatal(err)
			}
			commitAll(t, e.repo)
			for _, args := range [][]string{{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master"}, {"update-ref", "refs/remotes/origin/master", "HEAD"}} {
				if _, err := git(e.repo, args...); err != nil {
					t.Fatal(err)
				}
			}
			before := readString(t, statePath(e.home))
			switch action {
			case "sync":
				err = syncAll(syncOptions{Only: []string{"ecko"}, Yes: true})
			case "install":
				err = installUtility(e.home, e.repo, e.project, "ecko", "", nil)
			case "update":
				err = updateUtilities("ecko")
			}
			if err == nil || !strings.Contains(err.Error(), "redundant") {
				t.Fatalf("%s hid installed Echo owner behind project override: %v", action, err)
			}
			if got := readString(t, statePath(e.home)); got != before {
				t.Fatal("refused lifecycle changed installed state")
			}
		})
	}
}

func TestEckoReviewMovedLocalOwner(t *testing.T) {
	for _, action := range []string{"add", "remove-old", "remove-new", "legacy-add", "legacy-remove-old", "legacy-remove-new"} {
		t.Run(action, func(t *testing.T) {
			e := newEckoEnv(t, eckoInstaller, true)
			if _, err := git(e.remote, "remote", "add", "origin", "https://github.com/edheltzel/Echo.git"); err != nil {
				t.Fatal(err)
			}
			if err := runAdd(addGlobalArgs(e.remote, "--id", "echo")); err != nil {
				t.Fatal(err)
			}
			legacy := strings.HasPrefix(action, "legacy-")
			if legacy {
				state, err := readState(e.home)
				if err != nil {
					t.Fatal(err)
				}
				entry := state.Components["echo"]
				if entry.Installed == "" {
					t.Fatal("legacy fixture must have an installed owner")
				}
				entry.Service = ""
				state.Components["echo"] = entry
				if err := writeState(e.home, state); err != nil {
					t.Fatal(err)
				}
			}
			action = strings.TrimPrefix(action, "legacy-")
			moved := filepath.Join(t.TempDir(), "moved-echo")
			if err := os.Rename(e.remote, moved); err != nil {
				t.Fatal(err)
			}
			if action == "add" {
				err := runAdd(addGlobalArgs("github.com/edheltzel/Ecko", "--id", "ecko"))
				want := "already added as echo"
				if legacy {
					want = "restore its local source"
				}
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("moved installed checkout lost duplicate protection: %v", err)
				}
				return
			}
			lk, err := readLock(userConfigDir(e.home))
			if err != nil {
				t.Fatal(err)
			}
			pin := lk.Components["echo"]
			write(t, userConfigFile(e.home), readString(t, userConfigFile(e.home))+"\n[components.ecko]\nrepo = \"github.com/edheltzel/Ecko\"\nref = \"master\"\n")
			if err := setUserPin(e.home, "ecko", pin); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(storePath(e.home, "ecko", pin.Commit)), 0755); err != nil {
				t.Fatal(err)
			}
			if err := copyTree(storePath(e.home, "echo", pin.Commit), storePath(e.home, "ecko", pin.Commit)); err != nil {
				t.Fatal(err)
			}
			if _, err := git(storePath(e.home, "ecko", pin.Commit), "remote", "set-url", "origin", "https://github.com/edheltzel/Ecko.git"); err != nil {
				t.Fatal(err)
			}
			state, err := readState(e.home)
			if err != nil {
				t.Fatal(err)
			}
			state.Components["ecko"] = stateEntry{Installed: pin.Commit}
			if err := writeState(e.home, state); err != nil {
				t.Fatal(err)
			}
			id := "echo"
			if action == "remove-new" {
				id = "ecko"
			}
			beforeConfig := readString(t, userConfigFile(e.home))
			beforeState := readString(t, statePath(e.home))
			err = removeUtility(id)
			if legacy {
				if err == nil || !strings.Contains(err.Error(), "restore its local source") {
					t.Fatalf("unverifiable legacy removal did not require recovery: %v", err)
				}
				if readString(t, userConfigFile(e.home)) != beforeConfig || readString(t, statePath(e.home)) != beforeState {
					t.Fatal("unverifiable removal changed registration or ownership")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if e.exists("uninstalled") {
				t.Fatal("moving local owner allowed shared service uninstall")
			}
		})
	}
}

func TestEckoReviewSingleStoreOrigin(t *testing.T) {
	for _, origin := range []string{"missing", "matching-first", "matching-last", "duplicate", "global-only", "included-only"} {
		t.Run(origin, func(t *testing.T) {
			e := newEckoEnv(t, eckoInstaller, true)
			e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
			lk, err := readLock(userConfigDir(e.home))
			if err != nil {
				t.Fatal(err)
			}
			store := storePath(e.home, "ecko", lk.Components["ecko"].Commit)
			url := "https://github.com/edheltzel/Ecko.git"
			switch origin {
			case "matching-first":
				_, err = git(store, "config", "--add", "remote.origin.url", "https://github.com/someone/Ecko.git")
			case "matching-last":
				if _, err := git(store, "config", "remote.origin.url", "https://github.com/someone/Ecko.git"); err != nil {
					t.Fatal(err)
				}
				_, err = git(store, "config", "--add", "remote.origin.url", url)
			case "duplicate":
				_, err = git(store, "config", "--add", "remote.origin.url", url)
			case "missing", "global-only", "included-only":
				_, err = git(store, "config", "--unset-all", "remote.origin.url")
			}
			if err != nil {
				t.Fatal(err)
			}
			if origin == "global-only" {
				config := filepath.Join(t.TempDir(), "gitconfig")
				write(t, config, "[remote \"origin\"]\nurl = "+url+"\n")
				t.Setenv("GIT_CONFIG_GLOBAL", config)
			}
			if origin == "included-only" {
				config := filepath.Join(t.TempDir(), "upstream.gitconfig")
				write(t, config, "[remote \"origin\"]\nurl = "+url+"\n")
				if _, err := git(store, "config", "include.path", config); err != nil {
					t.Fatal(err)
				}
			}
			if eckoSourceMatches(store, "github.com/edheltzel/Ecko") {
				t.Fatal("accepted missing or ambiguous repository-local origin")
			}
		})
	}
}

func TestEckoReviewBackfillsLocalService(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", e.remote)
	if _, err := git(e.remote, "remote", "add", "origin", "https://github.com/edheltzel/Echo.git"); err != nil {
		t.Fatal(err)
	}
	if err := installUtility(e.home, e.repo, e.project, "echo", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.remote, filepath.Join(t.TempDir(), "moved-echo")); err != nil {
		t.Fatal(err)
	}
	err := runAdd(addGlobalArgs("github.com/edheltzel/Ecko"))
	if err == nil || !strings.Contains(err.Error(), "already added as echo") {
		t.Fatalf("existing installed registration lost ownership after sync and move: %v", err)
	}
}

func TestEckoReviewIncludedLocalOrigin(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "echo", e.remote)
	config := filepath.Join(t.TempDir(), "upstream.gitconfig")
	write(t, config, "[remote \"origin\"]\nurl = https://github.com/edheltzel/Echo.git\n")
	if _, err := git(e.remote, "config", "include.path", config); err != nil {
		t.Fatal(err)
	}
	before := readString(t, userConfigFile(e.home))
	err := runAdd(addGlobalArgs("github.com/edheltzel/Ecko"))
	if err == nil || !strings.Contains(err.Error(), "already added as echo") {
		t.Fatalf("included local upstream lost ownership: %v", err)
	}
	if got := readString(t, userConfigFile(e.home)); got != before {
		t.Fatal("refused duplicate changed registration")
	}
}

func TestEckoReviewUnrelatedInstallWithDisabledOwner(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "unrelated", "github.com/someone/tool")
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["unrelated"]
	entry.Installed = ""
	state.Components["unrelated"] = entry
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	write(t, projectConfigFile(e.project), "[components.echo]\nenabled = false\n")
	if err := installUtility(e.home, e.repo, e.project, "unrelated", "", nil); err != nil {
		t.Fatalf("Ecko ownership blocked unrelated install: %v", err)
	}
	state, err = readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	if state.Components["unrelated"].Installed == "" {
		t.Fatal("unrelated package was not installed")
	}
}

func TestEckoReviewUncertainMovedSource(t *testing.T) {
	for _, action := range []string{"unrelated-survivor", "custom-add", "custom-remove-old", "custom-remove-new", "empty-survivor", "nested-survivor"} {
		t.Run(action, func(t *testing.T) {
			e := newEckoEnv(t, eckoInstaller, true)
			id := "local-voice"
			if action == "unrelated-survivor" {
				id = "echo"
			}
			e.addAs(t, id, e.remote)
			if action != "custom-add" {
				e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
				text, err := updatedConfig(userConfigFile(e.home), "", id, func(cc componentConfig, declared bool) componentConfig {
					cc.Repo = e.remote
					return cc
				})
				if err != nil {
					t.Fatal(err)
				}
				write(t, userConfigFile(e.home), text)
			}
			if action != "unrelated-survivor" {
				if _, err := git(e.remote, "remote", "add", "origin", "https://github.com/edheltzel/Echo.git"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Rename(e.remote, filepath.Join(t.TempDir(), "moved-source")); err != nil {
				t.Fatal(err)
			}
			if action == "empty-survivor" || action == "nested-survivor" {
				if err := os.MkdirAll(e.remote, 0755); err != nil {
					t.Fatal(err)
				}
				if action == "nested-survivor" {
					if _, err := git(filepath.Dir(e.remote), "init", "-q", "-b", "master"); err != nil {
						t.Fatal(err)
					}
				}
			}
			beforeConfig := readString(t, userConfigFile(e.home))
			beforeState := readString(t, statePath(e.home))
			var err error
			switch action {
			case "custom-add":
				err = runAdd(addGlobalArgs("github.com/edheltzel/Ecko"))
			case "custom-remove-old":
				err = removeUtility(id)
			default:
				err = removeUtility("ecko")
			}
			if err == nil || !strings.Contains(err.Error(), "restore its local source") {
				t.Fatalf("unverifiable source did not require recovery: %v", err)
			}
			if readString(t, userConfigFile(e.home)) != beforeConfig || readString(t, statePath(e.home)) != beforeState {
				t.Fatal("unverifiable operation changed registration or ownership")
			}
			if e.exists("uninstalled") {
				t.Fatal("unverifiable source allowed an uninstall")
			}
		})
	}
}

func TestEckoReviewUnrelatedUpdateWithMissingOwner(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "unrelated", e.remote)
	e.addAs(t, "legacy", e.remote)
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	for id, repo := range map[string]string{"unrelated": e.remote, "legacy": filepath.Join(t.TempDir(), "missing-source")} {
		text, err := updatedConfig(userConfigFile(e.home), "", id, func(cc componentConfig, declared bool) componentConfig {
			cc.Repo = repo
			return cc
		})
		if err != nil {
			t.Fatal(err)
		}
		write(t, userConfigFile(e.home), text)
	}
	write(t, filepath.Join(e.remote, "updated.txt"), "new unrelated pin\n")
	commitAll(t, e.remote)
	want, err := git(e.remote, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if err := updateUtilities("unrelated"); err != nil {
		t.Fatalf("Ecko recovery blocked unrelated update: %v", err)
	}
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	lk, err := readLock(userConfigDir(e.home))
	if err != nil {
		t.Fatal(err)
	}
	if state.Components["unrelated"].Installed != want || lk.Components["unrelated"].Commit != want {
		t.Fatal("unrelated update did not install and record the new pin")
	}
}

func TestEckoReviewHealthyBareSource(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, true)
	e.addAs(t, "local", e.remote)
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	bare := filepath.Join(t.TempDir(), "local.git \t")
	if _, err := git(e.project, "clone", "--bare", e.remote, bare); err != nil {
		t.Fatal(err)
	}
	text, err := updatedConfig(userConfigFile(e.home), "", "local", func(cc componentConfig, declared bool) componentConfig {
		cc.Repo = bare
		return cc
	})
	if err != nil {
		t.Fatal(err)
	}
	write(t, userConfigFile(e.home), text)
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	entry := state.Components["local"]
	entry.Installed = ""
	state.Components["local"] = entry
	if err := writeState(e.home, state); err != nil {
		t.Fatal(err)
	}
	e.tty, e.answers = true, []string{"y"}
	if err := updateUtilities("local"); err != nil {
		t.Fatalf("bare source did not install: %v", err)
	}
	if err := removeUtility("ecko"); err != nil {
		t.Fatalf("healthy bare source blocked Ecko removal: %v", err)
	}
	if !e.exists("uninstalled") {
		t.Fatal("last Ecko owner did not uninstall")
	}
	state, err = readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	if state.Components["local"].Installed == "" || readConfigComponents(t, userConfigFile(e.home))["local"] == nil {
		t.Fatal("Ecko removal changed the unrelated bare-source installation")
	}
}

func TestEckoReviewLocalOriginDoesNotGrantTrust(t *testing.T) {
	e := newEckoEnv(t, eckoInstaller, false)
	if _, err := git(e.remote, "remote", "add", "origin", "https://github.com/edheltzel/Echo.git"); err != nil {
		t.Fatal(err)
	}
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\"edheltzel/*\"]\n")
	if err := runAdd(addGlobalArgs(e.remote, "--id", "echo")); err == nil {
		t.Fatal("canonical origin granted trust to an unapproved local source")
	}
	state, err := readState(e.home)
	if err != nil {
		t.Fatal(err)
	}
	if entry := state.Components["echo"]; entry.Installed != "" || entry.Service != "" {
		t.Fatalf("unapproved local hook recorded lifecycle ownership: %+v", entry)
	}
}
