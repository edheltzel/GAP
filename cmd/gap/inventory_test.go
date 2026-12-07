package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func inventoryRow(t *testing.T, rows []itemRow, id string) itemRow {
	t.Helper()
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no row %s in %+v", id, rows)
	return itemRow{}
}

func TestInventoryMatchesStatus(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	compare := func(wantDrift int) {
		t.Helper()
		rows, err := inventory(e.home, e.repo, e.project, nil)
		if err != nil {
			t.Fatal(err)
		}
		r := inventoryRow(t, rows, "util")
		if r.Source != "user" || r.Scope != "global" || r.Store != storeOK || r.Drift != wantDrift || !r.Pinned {
			t.Fatalf("row = %+v", r)
		}
		status, _ := captureStd(t, func() { _ = statusAll() })
		want := fmt.Sprintf("util ref=%s commit=%s store=%s", r.Ref, r.Commit, r.Store)
		if !strings.Contains(status, want) || strings.Contains(status, "util-skill drift=") != (wantDrift > 0) || wantDrift > 0 && !strings.Contains(status, fmt.Sprintf("util-skill drift=%d", wantDrift)) {
			t.Fatalf("status does not match inventory %q:\n%s", want, status)
		}
		list, _ := captureStd(t, func() { _ = listUtilities() })
		if !strings.Contains(list, r.Commit) || !strings.Contains(list, "trusted") {
			t.Fatalf("list does not match inventory:\n%s", list)
		}
	}
	compare(0)
	write(t, filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md"), "edited\n")
	compare(1)
}

func TestInventoryDisabledDistro(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n\n[components.dist]\nrepo = \""+e.remote+"\"\nref = \"master\"\n")
	write(t, userConfigFile(e.home), "[components.dist]\nenabled = false\n")
	rows, err := inventory(e.home, e.repo, e.project, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := inventoryRow(t, rows, "dist")
	if r.Source != "default" || !r.Disabled || r.Pinned || r.Store != storeUnpinned {
		t.Fatalf("row = %+v", r)
	}
}

func TestProjectInventoryMissingRoot(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	v := projectInventory(e.home, e.repo, projectRecord{Root: filepath.Join(e.project, "gone")}, nil)
	if !v.Missing || v.Err != nil {
		t.Fatalf("view = %+v", v)
	}
}

func TestProjectInventoryProjectScope(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addProjectArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	list, err := readProjects(e.home)
	if err != nil || len(list) != 1 {
		t.Fatalf("registry = %v %v", list, err)
	}
	v := projectInventory(e.home, e.repo, list[0], nil)
	if v.Missing || v.Err != nil || len(v.Items) != 1 || v.Items[0].ID != "util" || v.Items[0].Drift != 0 {
		t.Fatalf("view = %+v", v)
	}
}

func addedUtility(t *testing.T, e *utilityEnv, args []string) lockEntryM1 {
	t.Helper()
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(args); err != nil {
			t.Fatal(err)
		}
	})
	lk, err := readLock(userConfigDir(e.home))
	if err != nil {
		t.Fatal(err)
	}
	return lk.Components["util"]
}

func TestProjectInventoryKeepsItemWithoutStore(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	pin := addedUtility(t, e, addProjectArgs(e.remote, "--id", "util"))
	list, err := readProjects(e.home)
	if err != nil || len(list) != 1 {
		t.Fatalf("registry = %v %v", list, err)
	}
	if err := os.RemoveAll(storePath(e.home, "util", pin.Commit)); err != nil {
		t.Fatal(err)
	}
	v := projectInventory(e.home, e.repo, list[0], nil)
	if v.Err != nil || len(v.Items) != 1 || v.Items[0].ID != "util" || v.Items[0].Store != storeMissing || !v.unchecked() {
		t.Fatalf("view = %+v", v)
	}
	m := newTUIModel(e.home, e.repo, e.project, darkPalette)
	m.Update(tea.WindowSizeMsg{Width: 240, Height: 30})
	m.Update(loadedMsg{projects: []projectView{v}})
	press(m, "3")
	s := screen(m)
	if !strings.Contains(s, "unchecked") || strings.Contains(s, " ok") || !strings.Contains(s, "store missing: drift not checked") || strings.Contains(s, "No project-scope skills") {
		t.Fatalf("projects view:\n%s", s)
	}
}

func TestDistroPinRefRoundTrips(t *testing.T) {
	for _, shell := range []string{"sh", "fish"} {
		path, err := exec.LookPath(shell)
		if err != nil && shell != "sh" {
			continue
		}
		for _, ref := range []string{`owner's-branch`, `slash\'quote`} {
			fix := lockRepair("dist", component{Ref: ref})
			args := []string{"-c", `printf '<%s>' ` + strings.TrimPrefix(fix, "gap pin ")}
			if shell == "fish" {
				args = append([]string{"--no-config"}, args...)
			}
			if out, err := exec.Command(path, args...).CombinedOutput(); err != nil || string(out) != "<dist@"+ref+">" {
				t.Errorf("%s ref %q: %q (%v)", shell, ref, out, err)
			}
		}
	}
}

func TestTUIProjectsLockRepairHintNamesFolder(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	pin := addedUtility(t, e, addGlobalArgs(e.remote, "--id", "util"))
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n[components.dist]\nrepo = "+tomlString(e.remote)+"\nref = \"master\"\n")
	if err := writeLock(e.repo, lockFile{Components: map[string]lockEntryM1{"dist": pin}}); err != nil {
		t.Fatal(err)
	}
	if _, err := git(e.remote, "branch", "next"); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), `my $proj'ect\\end\`)
	repo := canonicalRoot(t.TempDir())
	if _, err := git(repo, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub")
	for _, root := range []string{e.project, other, sub} {
		write(t, projectConfigFile(root), "[components.util]\nref = \"beta\"\n")
	}
	here, there := canonicalRoot(e.project), canonicalRoot(other)
	write(t, projectConfigFile(repo), "[components.dist]\nref = \"master\"\n")
	dist := filepath.Join(repo, "dist")
	write(t, projectConfigFile(dist), "[components.dist]\nref = \"next\"\n")
	if err := writeProjects(e.home, []projectRecord{{Root: here}, {Root: there}, {Root: sub}, {Root: dist}}); err != nil {
		t.Fatal(err)
	}
	m := newTUIModel(e.home, e.repo, e.project, darkPalette)
	m.Update(tea.WindowSizeMsg{Width: 600, Height: 30})
	m.Update(m.loadProjects(nil))
	press(m, "3")
	want := map[string]string{
		here:  "run `gap update util`",
		there: " && gap update util`",
		sub:   "inside the Git repo " + repo + ",",
		dist:  "run `cd " + shellQuote(dist) + " && gap pin dist@next`",
	}
	copies := map[string]string{here: "gap update util", sub: "", dist: "cd " + shellQuote(dist) + " && gap pin dist@next"}
	for i, p := range m.projects {
		m.sel[tabProjects] = i
		s := screen(m)
		if !strings.Contains(s, want[p.Root]) || (p.Root == here && strings.Contains(s, "cd ")) || strings.Contains(s, projectConfigFile(p.Root)) {
			t.Fatalf("hint for %s, want %q:\n%s", p.Root, want[p.Root], s)
		}
		if p.Root == dist && !strings.Contains(s, "requests master at the enclosing Git root") {
			t.Fatalf("missing shared pin warning: %s", s)
		}
		cmd := m.key(tea.KeyPressMsg{Code: 'y', Text: "y"})
		got := ""
		if cmd != nil {
			got = fmt.Sprint(cmd())
		}
		if p.Root == there {
			if got == "" || !strings.Contains(s, "run `"+got+"`") {
				t.Fatalf("displayed and copied commands differ: %q\n%s", got, s)
			}
			bin := t.TempDir()
			stub := filepath.Join(bin, "gap")
			write(t, stub, "#!/bin/sh\n[ \"$#:$1:$2\" = 2:update:util ] && pwd -P\n")
			if err := os.Chmod(stub, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, shell := range []string{"sh", "bash", "zsh", "fish"} {
				path, err := exec.LookPath(shell)
				if err != nil && shell != "sh" {
					continue
				}
				args := []string{"-c", got}
				if shell == "fish" {
					args = append([]string{"--no-config"}, args...)
				}
				cmd := exec.Command(path, args...)
				cmd.Env = append(os.Environ(), "PATH="+bin)
				if out, err := cmd.CombinedOutput(); err != nil || string(out) != there+"\n" {
					t.Errorf("%s -c %q: %v: %q, want folder %q", shell, got, err, out, there)
				}
			}
			copies[there] = got
		}
		if got != copies[p.Root] {
			t.Fatalf("y on %s copied %q, want %q", p.Root, got, copies[p.Root])
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	for i, p := range m.projects {
		m.sel[tabProjects] = i
		press(m, "enter")
		if m.mode != modeDetail {
			t.Fatalf("enter on %s left mode %v", p.Root, m.mode)
		}
		if help := m.helpBody(60); !strings.Contains(help, "copy fix") {
			t.Fatalf("detail help lacks y:\n%s", help)
		}
		cmd := m.key(tea.KeyPressMsg{Code: 'y', Text: "y"})
		got := ""
		if cmd != nil {
			got = fmt.Sprint(cmd())
		}
		if got != copies[p.Root] {
			t.Fatalf("y in detail on %s copied %q, want %q", p.Root, got, copies[p.Root])
		}
		press(m, "esc")
	}
	if len(m.projects) != 4 {
		t.Fatalf("projects = %+v", m.projects)
	}
	if code := run([]string{"pin", "dist@next"}); code != 0 {
		t.Fatalf("pin from outside the nested project exited %d", code)
	}
	if row := projectInventory(e.home, e.repo, projectRecord{Root: dist}, nil); row.Err != nil {
		t.Fatalf("distro pin did not repair the nested project: %v", row.Err)
	}
}

func TestProjectGitRootPreservesTrailingSpace(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	addedUtility(t, e, addGlobalArgs(e.remote, "--id", "util"))
	for _, name := range []string{"project ", "project\n"} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			root := filepath.Join(canonicalRoot(t.TempDir()), name)
			write(t, projectConfigFile(root), "[components.util]\nref = \"beta\"\n")
			if err := writeProjects(e.home, []projectRecord{{Root: root}}); err != nil {
				t.Fatal(err)
			}
			if _, err := git(root, "init", "-q"); err != nil {
				t.Fatal(err)
			}
			msg := loadTUIProjects(e.home, e.repo, e.project, nil)
			if msg.projErr != nil || len(msg.projects) != 1 {
				t.Fatalf("load projects: %+v", msg)
			}
			if got := repairCommand(msg.projects[0].Err); got != "cd "+shellQuote(root)+" && gap update util" {
				t.Errorf("missing repair command for %q: %v", root, msg.projects[0].Err)
			}
			if strings.Contains(name, "\n") {
				m := newTUIModel(e.home, e.repo, e.project, darkPalette)
				m.Update(tea.WindowSizeMsg{Width: 600, Height: 30})
				m.Update(msg)
				press(m, "3")
				hint := strings.Join(m.projectDetailLines(), "\n")
				if !strings.Contains(hint, "y copies") || strings.Contains(hint, "run `cd ") {
					t.Fatalf("expected copy guidance instead of a partial command: %s", hint)
				}
				cmd := m.key(tea.KeyPressMsg{Code: 'y', Text: "y"})
				if cmd == nil || fmt.Sprint(cmd()) != "cd "+shellQuote(root)+" && gap update util" {
					t.Fatal("copy did not preserve the full command")
				}
			}
			t.Chdir(filepath.Join(root, ".gap"))
			if got, err := invokingProjectRoot(); err != nil || got != root {
				t.Errorf("CLI project root = %q, %v; want %q", got, err, root)
			}
		})
	}
}

func TestInventoryUsesEffectiveRef(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	pin := addedUtility(t, e, addGlobalArgs(e.remote, "--id", "util"))
	machine := inventoryRow(t, mustInventory(t, e), "util").Ref
	pin.Ref = "beta"
	if machine == pin.Ref {
		t.Fatalf("machine ref already %s", machine)
	}
	if err := writeLock(userConfigDir(e.home), lockFile{Components: map[string]lockEntryM1{"util": pin}}); err != nil {
		t.Fatal(err)
	}
	write(t, projectConfigFile(e.project), "[components.util]\nref = \"beta\"\n")
	r := inventoryRow(t, mustInventory(t, e), "util")
	if r.Ref != "beta" || r.Commit != pin.Commit[:7] || r.Store != storeOK || r.Inactive {
		t.Fatalf("row = %+v", r)
	}
}

func TestInventoryProjectDisabledKeepsPinAndStore(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	pin := addedUtility(t, e, addGlobalArgs(e.remote, "--id", "util"))
	write(t, projectConfigFile(e.project), "[components.util]\nenabled = false\n")
	r := inventoryRow(t, mustInventory(t, e), "util")
	if !r.Inactive || r.Disabled || !r.Off || r.Store != storeOK || r.Commit != pin.Commit[:7] || !r.Pinned {
		t.Fatalf("row = %+v", r)
	}
	m := newTUIModel(e.home, e.repo, e.project, darkPalette)
	m.Update(loadedMsg{items: []itemRow{r}})
	if s := screen(m); strings.Contains(s, "unpinned") || !strings.Contains(s, "off here") {
		t.Fatalf("items view:\n%s", s)
	}
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	typeKeys(m, "e")
	if s := screen(m); !strings.Contains(s, "This project") {
		t.Fatalf("form for a project-disabled item does not start on This project:\n%s", s)
	}
	typeKeys(m, "enter", "down", "enter", "enter", "enter", "enter")
	if got := readString(t, projectConfigFile(e.project)); !strings.Contains(got, "enabled = true") {
		t.Fatalf("re-enabling in the project wrote:\n%s", got)
	}
	if _, err := os.Stat(userConfigFile(e.home)); err == nil && strings.Contains(readString(t, userConfigFile(e.home)), "enabled") {
		t.Fatalf("re-enabling in the project touched the global config:\n%s", readString(t, userConfigFile(e.home)))
	}
	r = inventoryRow(t, mustInventory(t, e), "util")
	if r.Off || r.Inactive {
		t.Fatalf("after re-enabling, row = %+v", r)
	}
}

func TestInventoryDamagedInactiveStoreKeepsOtherRows(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	pin := addedUtility(t, e, addGlobalArgs(e.remote, "--id", "util"))
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n\n[components.dist]\nrepo = \""+e.remote+"\"\nref = \"master\"\n")
	write(t, projectConfigFile(e.project), "[components.util]\nenabled = false\n")
	if err := os.RemoveAll(filepath.Join(storePath(e.home, "util", pin.Commit), ".git")); err != nil {
		t.Fatal(err)
	}
	rows := mustInventory(t, e)
	if r := inventoryRow(t, rows, "util"); !r.Inactive || r.Store != storeUnreadable {
		t.Fatalf("util row = %+v", r)
	}
	if r := inventoryRow(t, rows, "dist"); r.Store != storeUnpinned || r.Inactive {
		t.Fatalf("dist row = %+v", r)
	}
}

func mustInventory(t *testing.T, e *utilityEnv) []itemRow {
	t.Helper()
	rows, err := inventory(e.home, e.repo, e.project, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestInventoryUnpinnedCheckCount(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, filepath.Join(e.repo, "gap.toml"), "schema = \"2\"\n\n[components.dist]\nrepo = \""+e.remote+"\"\nref = \"master\"\n")
	if err := writeChecks(e.home, map[string]checkRecord{"dist": {Pin: "", New: 1}}); err != nil {
		t.Fatal(err)
	}
	if r := inventoryRow(t, mustInventory(t, e), "dist"); r.Pinned || r.New != 1 {
		t.Fatalf("row = %+v", r)
	}
	if err := writeChecks(e.home, map[string]checkRecord{"dist": {Pin: strings.Repeat("a", 40), New: 4}}); err != nil {
		t.Fatal(err)
	}
	if r := inventoryRow(t, mustInventory(t, e), "dist"); r.New != 0 {
		t.Fatalf("stale record shown: %+v", r)
	}
}

func TestTUILoadVerifiesEachStoreOnce(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	addedUtility(t, e, addProjectArgs(e.remote, "--id", "util"))
	if err := os.RemoveAll(filepath.Join(e.home, ".gap", "state")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := recordProject(e.home, t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	verify := verifyStore
	verifyStore = func(dir, tree string) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return verify(dir, tree)
	}
	t.Cleanup(func() { verifyStore = verify })
	stores := newStoreCache()
	var items, projects loadedMsg
	var wg sync.WaitGroup
	itemsDone := make(chan struct{})
	wg.Go(func() {
		defer close(itemsDone)
		items = loadTUIItems(e.home, e.repo, e.project, stores)
	})
	select {
	case <-started:
	case <-itemsDone:
		t.Fatalf("Items finished without checking a store: %v", items.err)
	}
	wg.Go(func() { projects = loadTUIProjects(e.home, e.repo, e.project, stores) })
	waiting := false
	for deadline := time.Now().Add(5 * time.Second); !waiting && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		stores.mu.Lock()
		waiting = stores.waits > 0
		stores.mu.Unlock()
	}
	close(release)
	wg.Wait()
	if !waiting {
		t.Fatal("Projects never asked for the pin Items is verifying")
	}
	if items.err != nil || projects.err != nil || len(projects.projects) != 4 {
		t.Fatalf("items %v projects %+v", items.err, projects)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("verified one pin %d times while loads overlapped, want 1", n)
	}
}

func TestLoadTUIItemsKeepsInventoryError(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, checkPath(e.home), "not json\n")
	msg := loadTUIItems(e.home, e.repo, e.project, nil)
	if msg.err == nil || strings.Contains(msg.err.Error(), "%!w") || !strings.Contains(msg.err.Error(), "check.json") {
		t.Fatalf("err = %v", msg.err)
	}
}
