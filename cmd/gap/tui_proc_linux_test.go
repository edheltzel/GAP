package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const exitedLeaderHook = "gap-test-exited-thread-leader"

func init() {
	if len(os.Args) != 2 || os.Args[1] != exitedLeaderHook {
		return
	}
	runtime.LockOSThread()
	signal.Ignore(syscall.SIGTERM, syscall.SIGINT)
	time.AfterFunc(30*time.Second, func() { os.Exit(2) })
	syscall.Syscall(syscall.SYS_EXIT, 0, 0, 0)
}

func TestTUIRunProcGroupObservation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  groupObservation
	}{
		{"empty", nil, groupUnobserved},
		{"unrelated", map[string]string{"8/stat": "8 (other) S 1 8"}, groupUnobserved},
		{"live", map[string]string{"9/stat": "9 (live) S 1 7"}, groupLive},
		{"missing tasks", map[string]string{"9/stat": "9 (leader) Z 1 7"}, groupUnobserved},
		{"unreadable worker state", map[string]string{"9/stat": "9 (leader) Z 1 7", "9/task/10/stat": ""}, groupUnobserved},
		{"zombie only", map[string]string{"9/stat": "9 (leader) Z 1 7", "9/task/9/stat": "9 (leader) Z 1 7"}, groupZombies},
		{"live worker", map[string]string{"9/stat": "9 (leader) Z 1 7", "9/task/10/stat": "10 (worker) S 1 7"}, groupLive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proc := localProcFixture()
			for path, stat := range tc.files {
				proc[path] = &fstest.MapFile{Data: []byte(stat)}
			}
			if got := linuxObserveGroup(proc, 7); got != tc.want {
				t.Fatalf("observation = %v, want %v", got, tc.want)
			}
		})
	}
}

func localProcFixture() fstest.MapFS {
	return fstest.MapFS{
		"self/status":    {Data: []byte("NStgid:\t" + strconv.Itoa(os.Getpid()) + "\n")},
		"self/mountinfo": {Data: []byte("27 1 0:5 / /proc rw,nosuid,nodev,noexec,relatime - proc proc rw\n")},
	}
}

func zombieProcFixture(group int) fstest.MapFS {
	proc := localProcFixture()
	pid := strconv.Itoa(os.Getpid() + 1)
	stat := &fstest.MapFile{Data: []byte(pid + " (hook) Z 1 " + strconv.Itoa(group))}
	proc[pid+"/stat"], proc[pid+"/task/"+pid+"/stat"] = stat, stat
	return proc
}

func TestTUIRunProcGroupNeedsLocalNamespace(t *testing.T) {
	pid := strconv.Itoa(os.Getpid())
	for _, status := range []string{"", "NStgid:\t" + strconv.Itoa(os.Getpid()+1), "NStgid:\t" + pid + "\t" + pid} {
		proc := zombieProcFixture(7)
		proc["self/status"].Data = []byte(status)
		if got := linuxObserveGroup(proc, 7); got != groupUnobserved {
			t.Errorf("self/status %q: observation = %v, want inconclusive", status, got)
		}
	}
}

func TestTUIRunForeignProcDoesNotHideHook(t *testing.T) {
	probe := observeGroup
	t.Cleanup(func() { observeGroup = probe })
	observeGroup = func(pgid int) groupObservation {
		proc := zombieProcFixture(pgid)
		proc["self/status"].Data = []byte("NStgid:\t1\t" + strconv.Itoa(os.Getpid()) + "\n")
		hook := strconv.Itoa(os.Getpid() + 2)
		proc[hook+"/stat"] = &fstest.MapFile{Data: []byte(hook + " (hook) S 1 " + strconv.Itoa(pgid+1))}
		return linuxObserveGroup(proc, pgid)
	}
	checkResistantHookCleanup(t)
}

func TestTUIRunProcGroupNeedsCompleteListing(t *testing.T) {
	const mount = "27 1 0:5 / /proc rw shared:1 - proc proc "
	for _, tc := range []struct {
		mountinfo string
		want      groupObservation
	}{
		{mount + "rw,hidepid=off", groupZombies},
		{mount + "rw,hidepid=0", groupZombies},
		{mount + "rw,hidepid=invisible", groupUnobserved},
		{mount + "rw,hidepid=2", groupUnobserved},
		{mount + "rw,hidepid=ptraceable,gid=42", groupUnobserved},
		{mount + "rw,hidepid=4", groupUnobserved},
		{mount + "rw,hidepid=unknown", groupUnobserved},
		{"28 1 0:6 / /other rw - proc proc rw", groupUnobserved},
		{mount + "rw,hidepid=ptraceable\n28 1 0:6 / /other rw - proc proc rw", groupUnobserved},
		{mount + "rw\n28 27 0:6 / /proc/8 rw - tmpfs tmpfs rw", groupUnobserved},
		{mount + "rw\n28 27 0:6 / /proc/8/stat rw - tmpfs tmpfs rw", groupUnobserved},
		{mount + "rw\n28 27 0:6 / /proc/sys ro - proc proc rw", groupZombies},
		{"", groupUnobserved},
	} {
		proc := zombieProcFixture(7)
		if tc.mountinfo == "" {
			delete(proc, "self/mountinfo")
		} else {
			proc["self/mountinfo"].Data = []byte(tc.mountinfo)
		}
		if got := linuxObserveGroup(proc, 7); got != tc.want {
			t.Errorf("mountinfo %q: got %v, want %v", tc.mountinfo, got, tc.want)
		}
		proc["8/stat"] = &fstest.MapFile{Data: []byte("8 (visible) S 1 7")}
		if got := linuxObserveGroup(proc, 7); got != groupLive {
			t.Errorf("mountinfo %q: visible hook not reported live: %v", tc.mountinfo, got)
		}
	}
}

func TestTUIRunHiddenHookDoesNotEscapeCleanup(t *testing.T) {
	probe := observeGroup
	t.Cleanup(func() { observeGroup = probe })
	observeGroup = func(pgid int) groupObservation {
		proc := zombieProcFixture(pgid)
		proc["self/mountinfo"].Data = []byte("27 1 0:5 / /proc rw - proc proc rw,hidepid=ptraceable\n")
		return linuxObserveGroup(proc, pgid)
	}
	checkResistantHookCleanup(t)
}

type deniedStatFS struct {
	fstest.MapFS
	denied string
}

func (f deniedStatFS) ReadFile(path string) ([]byte, error) {
	if path == f.denied {
		return nil, fs.ErrPermission
	}
	return f.MapFS.ReadFile(path)
}

func TestTUIRunProcGroupRestrictedStat(t *testing.T) {
	pid := strconv.Itoa(os.Getpid())
	group := syscall.Getpgrp()
	for _, tc := range []struct {
		pid  string
		pgid int
		want groupObservation
	}{{pid, group + 1, groupZombies}, {pid, group, groupUnobserved}, {"2147483647", group, groupUnobserved}} {
		proc := zombieProcFixture(tc.pgid)
		path := tc.pid + "/stat"
		proc[path] = &fstest.MapFile{}
		if got := linuxObserveGroup(deniedStatFS{proc, path}, tc.pgid); got != tc.want {
			t.Errorf("reading restricted %s, target group %d: got %v, want %v", path, tc.pgid, got, tc.want)
		}
	}
}

func TestTUIRunReapsOwnedZombie(t *testing.T) {
	home := t.TempDir()
	c := &childCmd{Cmd: exec.Command("/bin/true")}
	ownGroup(c.Cmd)
	var err error
	c.releaseMutation, err = giveTUILock(t.Context(), c.Cmd, home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.releaseMutation)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if c.ProcessState == nil {
			c.Wait()
		}
	}()
	waitZombie(t, c.Process.Pid, c.Process.Pid)
	proc := os.DirFS("/proc")
	wantReport := !localProcNamespace(proc) || !procListsAllPIDs(proc)
	if reported := killGroup(c.Process.Pid); reported != wantReport {
		t.Fatalf("SIGKILL reported for unreaped group: %t, want %t", reported, wantReport)
	}
	useFilteredProc(t)
	if err := c.settle(testTUILocks(t)); err != nil || c.ProcessState == nil || !c.ProcessState.Success() {
		t.Fatalf("direct child not reaped cleanly: status=%v err=%v", c.ProcessState, err)
	}
	release, err := tryLockGapMutations(home)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func useFilteredProc(t *testing.T) {
	t.Helper()
	oldGrace, oldObserve := tuiStopGrace, observeGroup
	tuiStopGrace = 50 * time.Millisecond
	if procListsAllPIDs(os.DirFS("/proc")) {
		observeGroup = func(pgid int) groupObservation {
			proc := zombieProcFixture(pgid)
			proc["self/mountinfo"].Data = []byte("27 1 0:5 / /proc rw - proc proc rw,hidepid=ptraceable\n")
			return linuxObserveGroup(proc, pgid)
		}
	}
	t.Cleanup(func() { tuiStopGrace, observeGroup = oldGrace, oldObserve })
}

func waitZombie(t *testing.T, pid, pgid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; {
		state, err := linuxTaskState(os.DirFS("/proc"), strconv.Itoa(pid), strconv.Itoa(pgid))
		if state == "Z" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pid %d in group %d did not exit: state=%q err=%v", pid, pgid, state, err)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTUIRunRetainedMutationLock(t *testing.T) {
	const key = "GAP_TEST_ZOMBIE_GROUP"
	if arg := os.Getenv(key); arg != "" {
		pgid, err := strconv.Atoi(arg)
		if err != nil || pgid <= 0 {
			t.Fatal("invalid group", arg)
		}
		child := exec.Command("/bin/true")
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: pgid}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		waitZombie(t, child.Process.Pid, pgid)
		fmt.Fprintln(os.Stdout, "zombie ready")
		io.Copy(io.Discard, os.Stdin)
		if err := child.Wait(); err != nil {
			t.Fatal(err)
		}
		return
	}
	useFilteredProc(t)
	for _, scenario := range []string{"reap", "quit", "handoff-quit"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			script := filepath.Join(home, "job")
			write(t, script, "#!/bin/sh\necho $$ > \"$HOME/group\"\nwhile [ ! -f \"$HOME/ready\" ]; do sleep .02; done\n")
			if err := os.Chmod(script, 0700); err != nil {
				t.Fatal(err)
			}
			old := tuiExecutable
			t.Cleanup(func() { tuiExecutable = old })
			tuiExecutable = func() (string, error) { return script, nil }
			m := newTUIModel(home, t.TempDir(), "", darkPalette)
			runner := m.runner.(*execRunner)
			done := make(chan error, 1)
			var terminal bytes.Buffer
			if scenario == "handoff-quit" {
				h := &handoff{cmd: exec.Command(script, "check"), in: strings.NewReader("\n"), out: &terminal, err: &terminal}
				go func() { done <- h.Run() }()
			} else {
				runner.start([]tuiJob{{args: []string{"check"}}}, func(msg tea.Msg) {
					if job, ok := msg.(jobDoneMsg); ok {
						done <- job.err
					}
				})
			}
			var pgid string
			for deadline := time.Now().Add(5 * time.Second); pgid == ""; {
				b, _ := os.ReadFile(filepath.Join(home, "group"))
				pgid = strings.TrimSpace(string(b))
				if time.Now().After(deadline) {
					t.Fatal("job did not start")
				}
				time.Sleep(time.Millisecond)
			}
			finishParent := holdGroupZombie(t, key, pgid)
			write(t, filepath.Join(home, "ready"), "")
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "SIGKILL") {
					t.Fatalf("settlement: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("unconfirmed group blocked the TUI")
			}
			if scenario == "handoff-quit" && !strings.Contains(terminal.String(), "group "+pgid+" exit unconfirmed") {
				t.Error(terminal.String())
			}
			for _, mode := range []tuiMode{modeSummary, modeBrowse} {
				m.mode, m.width = mode, 42
				view := strings.Join(strings.Fields(ansi.Strip(m.render())), " ")
				for _, text := range []string{"Lock held", "group " + pgid, "exit unconfirmed", "Quit and reopen gap"} {
					if !strings.Contains(view, text) {
						t.Errorf("missing %q: %s", text, view)
					}
				}
			}
			if release, err := tryLockGapMutations(home); !errors.Is(err, errGapMutationBusy) {
				if release != nil {
					release()
				}
				t.Fatal("lock not retained", err)
			}
			if scenario != "reap" {
				runner.cancel()
				runner.wait()
				m.children.close()
			} else {
				finishParent()
			}
			for deadline := time.Now().Add(3 * time.Second); ; {
				release, err := tryLockGapMutations(home)
				if err == nil {
					release()
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("lock not released", err)
				}
				time.Sleep(20 * time.Millisecond)
			}
			if strings.Contains(m.render(), "Lock held") {
				t.Error("stale lock status")
			}
		})
	}
}

func holdGroupZombie(t *testing.T, key, pgid string) func() {
	t.Helper()
	parent := exec.Command(os.Args[0], "-test.run=^TestTUIRunRetainedMutationLock$", "-test.timeout=30s")
	parent.Env = append(os.Environ(), key+"="+pgid)
	in, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	parent.Stderr = os.Stderr
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	finish := sync.OnceFunc(func() {
		in.Close()
		if err := parent.Wait(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(finish)
	s := bufio.NewScanner(out)
	if !s.Scan() || s.Text() != "zombie ready" {
		t.Fatalf("parent: %s %v", s.Text(), s.Err())
	}
	return finish
}

func TestTUIRunEscalatesAfterThreadLeaderExits(t *testing.T) {
	c := &childCmd{Cmd: exec.Command(os.Args[0], exitedLeaderHook)}
	ownGroup(c.Cmd)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if c.ProcessState == nil {
			c.Process.Kill()
			c.Wait()
		}
	})
	pid := c.Process.Pid
	for deadline := time.Now().Add(5 * time.Second); ; {
		status, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(status, []byte("\nState:\tZ")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("hook leader did not become a zombie")
		}
		time.Sleep(time.Millisecond)
	}
	old := tuiStopGrace
	t.Cleanup(func() { tuiStopGrace = old })
	tuiStopGrace = 100 * time.Millisecond
	locks := testTUILocks(t)
	if err := c.settle(locks); err == nil || !strings.Contains(err.Error(), "group was sent SIGKILL") {
		t.Fatalf("cleanup with a surviving worker: %v", err)
	}
	if c.ProcessState == nil || c.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("hook wait status = %v", c.ProcessState)
	}
	if err := c.settle(locks); err != nil {
		t.Fatalf("cleanup after reaping the hook: %v", err)
	}
}
