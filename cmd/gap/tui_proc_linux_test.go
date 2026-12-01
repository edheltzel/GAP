package main

import (
	"bytes"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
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
	if killGroup(pid) {
		t.Fatal("reported SIGKILL for a group containing only a zombie")
	}
	if err := c.Wait(); err == nil || c.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("hook wait status = %v, error = %v", c.ProcessState, err)
	}
	if err := c.settle(); err != nil {
		t.Fatalf("cleanup after reaping the hook: %v", err)
	}
}
