package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"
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
	if err := c.settle(); err == nil || !strings.Contains(err.Error(), "group was sent SIGKILL") {
		t.Fatalf("cleanup with a surviving worker: %v", err)
	}
	proc := os.DirFS("/proc")
	wantReport := !localProcNamespace(proc) || !procListsAllPIDs(proc)
	if reported := killGroup(pid); reported != wantReport {
		t.Fatalf("SIGKILL reported for unreaped group: %t, want %t", reported, wantReport)
	}
	if err := c.Wait(); err == nil || c.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("hook wait status = %v, error = %v", c.ProcessState, err)
	}
	if err := c.settle(); err != nil {
		t.Fatalf("cleanup after reaping the hook: %v", err)
	}
}
