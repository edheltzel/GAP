//go:build unix

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func testTUILocks(t *testing.T) *retainedMutation {
	t.Helper()
	locks := &retainedMutation{}
	t.Cleanup(locks.close)
	return locks
}

func TestTUIForegroundCancellationAtStart(t *testing.T) {
	for _, before := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		c := childCmd{Cmd: exec.Command("sleep", "10")}
		ownGroup(c.Cmd)
		if before {
			cancel()
		}
		stop, err := c.startForeground(ctx)
		cancel()
		if before {
			if !errors.Is(err, context.Canceled) || c.Process != nil {
				t.Fatalf("cancel before start: process=%v err=%v", c.Process, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		wait := c.Wait()
		stop()
		if err := c.settle(testTUILocks(t)); err != nil || wait == nil || c.ProcessState == nil {
			t.Fatalf("cancel after start: state=%v wait=%v settle=%v", c.ProcessState, wait, err)
		}
	}
}

func TestTUIRefSaveCancellation(t *testing.T) {
	const phase = "GAP_TEST_CANCEL_REF_PHASE"
	if when := os.Getenv(phase); when != "" {
		home := os.Getenv("HOME")
		pin, next := refWriterPins()
		ack := make(chan os.Signal, 1)
		signal.Notify(ack, syscall.SIGTERM)
		defer signal.Stop(ack)
		err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
			if when == "hook" {
				return nil
			}
			fmt.Println(os.Getpid())
			switch when {
			case "stopped":
				if err := syscall.Kill(os.Getpid(), syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}
			case "stuck", "crash":
				select {}
			}
			<-ack
			signal.Stop(ack)
			fmt.Println("cancel received")
			return nil
		})
		if when != "hook" {
			if err == nil {
				t.Fatal("cancelled save did not roll back")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		hook := exec.Command("sh", "-c", `trap '' INT TERM; echo $$; exec sleep 10`)
		hook.Stdout = os.Stdout
		_ = hook.Run()
		return
	}
	old := tuiStopGrace
	tuiStopGrace = 100 * time.Millisecond
	t.Cleanup(func() { tuiStopGrace = old })
	for _, when := range []string{"saving", "stopped", "stuck", "crash", "hook"} {
		t.Run(when, func(t *testing.T) {
			if when == "saving" {
				tuiStopGrace = old
				t.Cleanup(func() { tuiStopGrace = 100 * time.Millisecond })
			}
			if when == "stopped" {
				probe := foregroundStopped
				foregroundStopped = func(int) bool { return false }
				t.Cleanup(func() { foregroundStopped = probe })
			}
			home := refWriterFixture(t)
			dir := t.TempDir()
			write(t, filepath.Join(dir, "update"), "exec "+shellQuote(os.Args[0])+" -test.run='^TestTUIRefSaveCancellation$'\n")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cmd := exec.Command("sh", "update", "--tui-from-ref=master", "--tui-to-ref=next")
			cmd.Env = append(os.Environ(), phase+"="+when)
			cmd.Dir = dir
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			cmd.Stdout, cmd.Stderr = w, os.Stderr
			done := make(chan error, 1)
			go func() {
				var err error
				if when == "crash" {
					err = cmd.Run()
				} else {
					err = testTUILocks(t).runForeground(ctx, cmd)
				}
				w.Close()
				done <- err
			}()
			if err := r.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			rd := bufio.NewReader(r)
			line, err := rd.ReadString('\n')
			pid, parseErr := strconv.Atoi(strings.TrimSpace(line))
			if err != nil || parseErr != nil || pid <= 0 {
				t.Fatalf("%s not ready: %q, %v", when, line, err)
			}
			if when == "stopped" {
				for end := time.Now().Add(2 * time.Second); ; {
					state, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "stat=").Output()
					if err == nil && strings.HasPrefix(strings.TrimSpace(string(state)), "T") {
						break
					}
					if time.Now().After(end) {
						t.Fatalf("child did not stop: %q %v", state, err)
					}
				}
			}
			if when == "crash" {
				if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			if when == "saving" {
				if line, err := rd.ReadString('\n'); line != "cancel received\n" || err != nil {
					t.Fatalf("missing cancellation acknowledgement: %q %v", line, err)
				}
			}
			select {
			case err := <-done:
				if when == "crash" || when == "stuck" || when == "stopped" {
					var exit *exec.ExitError
					if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
						t.Fatalf("no SIGKILL acknowledgement: %v", err)
					}
				}
				if when == "crash" {
					if err := testTUILocks(t).runForeground(ctx, exec.Command("true", "update")); err != nil {
						t.Fatal(err)
					}
				} else if !errors.Is(err, context.Canceled) {
					t.Fatalf("handoff: %v", err)
				}
			case <-time.After(4 * time.Second):
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatal("cancelled ref handoff did not clean up its group")
			}
			want := "master"
			if when == "hook" {
				want = "next"
				if err := r.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
					t.Fatal(err)
				}
				if _, err := io.Copy(io.Discard, rd); err != nil {
					t.Fatalf("hook still holds its output pipe: %v", err)
				}
			}
			if _, err := os.Lstat(refSavePath(home)); !os.IsNotExist(err) {
				t.Fatalf("ref save journal not retired: %v", err)
			}
			cc, ok, err := readComponentConfig(readString(t, userConfigFile(home)), "demo")
			lk, le := readLock(userConfigDir(home))
			if !ok || err != nil || le != nil || cc.Ref != want || lk.Components["demo"].Ref != want {
				t.Fatalf("want both refs %s: config=%s lock=%s (%v, %v)", want, cc.Ref, lk.Components["demo"].Ref, err, le)
			}
		})
	}
}

func TestTUIRefSaveRejectsNonregularOverride(t *testing.T) {
	home := refWriterFixture(t)
	project := t.TempDir()
	path := projectConfigFile(project)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.DevNull, path); err != nil {
		t.Fatal(err)
	}
	pin, next := refWriterPins()
	err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
		return checkSharedRef(home, project, project, "demo", "next")
	})
	lk, le := readLock(userConfigDir(home))
	if err == nil || !strings.Contains(err.Error(), path) || le != nil || lk.Components["demo"] != pin || readString(t, userConfigFile(home)) != refWriterConfig {
		t.Fatalf("nonregular override: save=%v lock=%v (%v)", err, lk, le)
	}
}

func TestTUIHandoffInterruptsLockWait(t *testing.T) {
	const helper = "GAP_TEST_HANDOFF_LOCK_WAIT"
	if os.Getenv(helper) == "1" {
		cmd := exec.Command("true", "update")
		h := handoff{cmd: cmd, in: strings.NewReader("\n"), out: os.Stdout, err: os.Stderr}
		err := h.Run()
		if !errors.Is(err, context.Canceled) || cmd.Process != nil {
			t.Fatalf("interrupted handoff: process=%v error=%v", cmd.Process, err)
		}
		return
	}
	home := t.TempDir()
	release, err := lockGapMutations(home)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTUIHandoffInterruptsLockWait$")
	child.Env = append(os.Environ(), "HOME="+home, helper+"=1")
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(out)
	if line, err := r.ReadString('\n'); err != nil || line != "gap update\n" {
		t.Fatalf("handoff not ready: %q, %v", line, err)
	}
	if err := child.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	tail, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("handoff: %v: %s", err, tail)
	}
}

func TestTUIRefRecoveryUsesPublicationState(t *testing.T) {
	for _, completed := range []bool{false, true} {
		t.Run(strconv.FormatBool(completed), func(t *testing.T) {
			home := refWriterFixture(t)
			dir := userConfigDir(home)
			pin, next := refWriterPins()
			if completed {
				pin = next
			}
			if err := writeLock(dir, lockFile{Components: map[string]lockEntryM1{"demo": pin}}); err != nil {
				t.Fatal(err)
			}
			cfg := strings.Replace(refWriterConfig, "master", "next", 1)
			lock := writeLockTOML(map[string]lockEntryM1{"demo": next})
			j := refSave{ID: "demo", Ref: "next", Config: []byte(refWriterConfig), Previous: pin}
			if err := j.prepare(home, cfg, lock); err != nil {
				t.Fatal(err)
			}
			if completed {
				for _, name := range []string{"gap.toml", "gap.lock"} {
					if err := os.Rename(filepath.Join(refSavePath(home), name), filepath.Join(dir, name)); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				write(t, userConfigFile(home), cfg)
			}
			req := gapMutationRequest{Home: home, Allowed: true, Confirm: true, Operation: "update", ID: "interrupted-ref-save"}
			r := executeGapMutation(t.Context(), req, nil)
			if r.Code != "MUTATION_CONFLICT" || r.Mutated {
				t.Fatalf("MCP did not defer recovery to the local writer: %+v", r)
			}
			if err := testTUILocks(t).runForeground(t.Context(), exec.Command("true", "update")); err != nil {
				t.Fatal(err)
			}
			lk, err := readLock(dir)
			if err != nil || lk.Components["demo"] != pin || readString(t, userConfigFile(home)) != cfg {
				t.Fatalf("overwrote external or committed pair: lock=%+v %v", lk, err)
			}
			if _, err := os.Stat(refSavePath(home)); !os.IsNotExist(err) {
				t.Fatalf("transaction staging not retired: %v", err)
			}
		})
	}
}

func TestTUIRefTerminalCancellation(t *testing.T) {
	const mode = "GAP_TEST_REF_TERMINAL"
	if m := os.Getenv(mode); m != "" {
		if m == "driver" {
			tuiStopGrace = 200 * time.Millisecond
			cmd := exec.Command("sh", "update", "--tui-from-ref=master", "--tui-to-ref=next")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			cmd.Env = append(os.Environ(), mode+"=saver")
			var exit *exec.ExitError
			if err := testTUILocks(t).runForeground(t.Context(), cmd); !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("stuck foreground saver: %v", err)
			}
			return
		}
		pin, next := refWriterPins()
		err := saveSelectedPin(os.Getenv("HOME"), "demo", "example/demo", "master", "next", pin, next, func() error {
			fmt.Println(os.Getpid())
			select {}
		})
		t.Fatal(err)
	}
	for _, key := range []byte{3, 26} {
		t.Run(strconv.Itoa(int(key)), func(t *testing.T) {
			home := refWriterFixture(t)
			dir := t.TempDir()
			write(t, filepath.Join(dir, "update"), "exec "+shellQuote(os.Args[0])+" -test.run='^TestTUIRefTerminalCancellation$'\n")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			driver := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTUIRefTerminalCancellation$")
			driver.Env = append(os.Environ(), mode+"=driver")
			driver.Dir = dir
			out, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			driver.Stdout, driver.Stderr = w, w
			tty, err := pty.Start(driver)
			w.Close()
			if err != nil {
				t.Fatal(err)
			}
			defer tty.Close()
			go io.Copy(io.Discard, tty)
			if err := out.SetReadDeadline(time.Now().Add(6 * time.Second)); err != nil {
				t.Fatal(err)
			}
			r := bufio.NewReader(out)
			line, err := r.ReadString('\n')
			pid, parseErr := strconv.Atoi(strings.TrimSpace(line))
			if err != nil || parseErr != nil || pid <= 0 {
				t.Fatalf("foreground saver: %q %v", line, err)
			}
			if _, err := tty.Write([]byte{key}); err != nil {
				t.Fatal(err)
			}
			if err := driver.Wait(); err != nil {
				_ = syscall.Kill(-pid, syscall.SIGKILL)
				out, _ := io.ReadAll(r)
				t.Fatalf("terminal cancellation: %v: %s", err, out)
			}
			lk, err := readLock(userConfigDir(home))
			if err != nil || lk.Components["demo"].Ref != "master" || readString(t, userConfigFile(home)) != refWriterConfig {
				t.Fatalf("terminal left a partial save: %+v %v", lk, err)
			}
		})
	}
}

func TestMCPServerForegroundStoppedChild(t *testing.T) {
	_, base := mcpReadFixture(t)
	script := filepath.Join(base, "gap")
	write(t, script, "#!/bin/sh\ntrap 'echo completed > \"$HOME/finished-save\"; exit 1' TERM\nkill -STOP $$\nexit 0\n")
	if e := os.Chmod(script, 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, script, "update", "--tui-from-ref=old", "--tui-to-ref=new")
	if e := testTUILocks(t).runForeground(ctx, cmd); e == nil || ctx.Err() != nil {
		t.Fatal("handoff did not cancel a stopped child", e, ctx.Err())
	}
	if _, e := os.Stat(filepath.Join(os.Getenv("HOME"), "finished-save")); e != nil {
		t.Fatal("stopped ref edit did not reach its guarded boundary", e)
	}
}

func TestMCPServerForegroundTerminalSettlement(t *testing.T) {
	if script := os.Getenv("GAP_FOREGROUND_FIXTURE"); script != "" {
		if !testTempPath(script) {
			t.Fatal("not a fixture")
		}
		fg := func() int {
			pg, e := unix.IoctlGetInt(0, unix.TIOCGPGRP)
			if e != nil {
				t.Fatal(e)
			}
			return pg
		}
		prior := fg()
		cmd := exec.Command(script, "update")
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		tuiStopGrace = 100 * time.Millisecond
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		cmd.ExtraFiles = []*os.File{w}
		e := testTUILocks(t).runForeground(t.Context(), cmd)
		w.Close()
		if err := r.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(r); err != nil || string(b) != "ready" {
			t.Fatal("descendant retained its lifetime pipe", string(b), err)
		}
		if e == nil || !strings.Contains(e.Error(), "a hook process kept running") || cmd.ProcessState.ExitCode() != 0 || fg() != prior {
			t.Fatal(e, cmd.ProcessState, fg(), prior)
		}
		return
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	script := filepath.Join(home, "gap")
	write(t, script, "#!/bin/sh\nread -r answer || exit 2\n[ \"$answer\" = ok ] || exit 3\n/bin/sleep 8 </dev/null >/dev/null 2>&1 &\nprintf ready >&3\n")
	if e := os.Chmod(script, 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPServerForegroundTerminalSettlement$")
	child.Env = append(os.Environ(), "GAP_FOREGROUND_FIXTURE="+script)
	tty, e := pty.Start(child)
	if e != nil {
		t.Fatal(e)
	}
	defer tty.Close()
	if _, e = io.WriteString(tty, "ok\n"); e != nil {
		t.Fatal(e)
	}
	output, e := io.ReadAll(tty)
	if e != nil && !errors.Is(e, syscall.EIO) {
		t.Fatal(e)
	}
	if e = child.Wait(); e != nil {
		t.Fatalf("foreground session: %v: %s", e, output)
	}
}

func TestTUIRunCancelStopsDescendants(t *testing.T) {
	dir := tuiHook(t, 300*time.Millisecond, `
(trap '' INT TERM; exec 3>life; echo > ready; exec /bin/sleep 30) >/dev/null 2>&1 &
read ok < ready
echo started
wait
`)
	life := hookLifetime(t, dir)
	r := &execRunner{}
	msgs := collect(t, r, []tuiJob{{label: "remove ua", args: []string{"remove", "--", "ua"}}}, func(msg tea.Msg) {
		if o, ok := msg.(jobOutputMsg); ok && o.line == "started" {
			r.cancel()
		}
	})
	done := doneOf(msgs)
	if len(done) != 1 || !done[0].cancelled {
		t.Fatalf("done = %+v", done)
	}
	if err := life(false); err != io.EOF {
		t.Fatalf("descendant still holds its pipe after Stop: %v", err)
	}
}

func TestTUIRunCleanExitStopsDescendants(t *testing.T) {
	checkResistantHookCleanup(t)
}

func TestTUIRunKillsUnobservedHookGroup(t *testing.T) {
	probe := observeGroup
	t.Cleanup(func() { observeGroup = probe })
	observeGroup = func(int) groupObservation { return groupUnobserved }
	checkResistantHookCleanup(t)
}

func TestTUIRunRechecksZombieGroupBeforeSkippingHook(t *testing.T) {
	probe := observeGroup
	t.Cleanup(func() { observeGroup = probe })
	first := true
	observeGroup = func(pgid int) groupObservation {
		if first {
			first = false
			return groupZombies
		}
		return probe(pgid)
	}
	checkResistantHookCleanup(t)
}

func TestTUIStopZombieObservationDoesNotVetoSignal(t *testing.T) {
	probe := observeGroup
	t.Cleanup(func() { observeGroup = probe })
	observeGroup = func(int) groupObservation { return groupZombies }
	cmd := exec.Command("/bin/sleep", "2")
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if killGroup(cmd.Process.Pid) {
		t.Error("reported escalation for an observed zombie-only group")
	}
	if err := cmd.Wait(); err == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("expected SIGKILL despite stale observation, got %v", err)
	}
}

func TestTUIRunZombieObservationDoesNotDisarmCleanup(t *testing.T) {
	probe := observeGroup
	t.Cleanup(func() { observeGroup = probe })
	observeGroup = func(int) groupObservation { return groupZombies }
	checkHookCleanupReport(t, "")
}

func checkResistantHookCleanup(t *testing.T) {
	t.Helper()
	checkHookCleanupReport(t, "group was sent SIGKILL")
}

func checkHookCleanupReport(t *testing.T, report string) {
	t.Helper()
	dir := tuiHook(t, 300*time.Millisecond, `
(trap '' INT TERM; exec 3>life; echo > ready; exec /bin/sleep 30) >/dev/null 2>&1 &
read ok < ready
`)
	life := hookLifetime(t, dir)
	msgs := collect(t, &execRunner{}, []tuiJob{{label: "update ua", args: []string{"update", "--", "ua"}}}, nil)
	done := doneOf(msgs)
	if len(done) != 1 {
		t.Fatalf("expected one completed step, got %+v", done)
	}
	if report == "" {
		if done[0].code != 0 || done[0].err != nil || done[0].cancelled {
			t.Errorf("expected no live hook report, got %+v", done)
		}
	} else if done[0].cancelled || done[0].code == 0 || done[0].err == nil || !strings.Contains(done[0].err.Error(), report) {
		t.Errorf("expected cleanup report %q, got %+v (error: %v)", report, done, done[0].err)
	}
	if err := life(false); err != io.EOF {
		t.Fatalf("descendant still holds its pipe after the step was reported done: %v", err)
	}
}

func TestTUIRunCleanExitFailsWhenAHookExitsOnSignal(t *testing.T) {
	dir := tuiHook(t, 2*time.Second, `
(trap 'echo TERM > received; exit 0' TERM; trap '' INT; exec 3<>gate; echo > ready; read -r ok <&3) >/dev/null 2>&1 &
echo "$$,$!" > pids
read ok < ready
`)
	fifo(t, filepath.Join(dir, "gate"))
	msgs := collect(t, &execRunner{}, []tuiJob{{label: "update ua", args: []string{"update", "--", "ua"}}}, nil)
	done := doneOf(msgs)
	ack, err := os.ReadFile(filepath.Join(dir, "received"))
	if len(done) != 1 || done[0].code == 0 || done[0].err == nil || !strings.Contains(done[0].err.Error(), "group was sent an interrupt") || string(ack) != "TERM\n" {
		if pids, e := os.ReadFile(filepath.Join(dir, "pids")); e == nil {
			ids := strings.TrimSpace(string(pids))
			states, psErr := exec.Command("ps", "-o", "pid,ppid,pgid,stat,comm", "-p", ids).CombinedOutput()
			t.Logf("process states for %s (%v):\n%s", ids, psErr, states)
		}
		t.Fatalf("cleanup: %v; done = %+v; TERM acknowledgment = %q (%v)", done[0].err, done, ack, err)
	}
}

func TestTUIRunFailedCommandKeepsExitStatusAfterCleanup(t *testing.T) {
	tuiHook(t, 300*time.Millisecond, `
(echo > ready; exec /bin/sleep 30) &
read ok < ready
exit 7
`)
	done := doneOf(collect(t, &execRunner{}, []tuiJob{{label: "failed command"}}, nil))[0]
	var exit *exec.ExitError
	if done.code != 7 || !errors.As(done.err, &exit) || exit.ExitCode() != 7 || !strings.Contains(done.err.Error(), "hook process") {
		t.Fatalf("exit code = %d, error = %v", done.code, done.err)
	}
}

func TestTUIRunStaleGroupObservationDoesNotReportAnInterrupt(t *testing.T) {
	tuiHook(t, time.Second, `exit 0`)
	probe := groupAlive
	t.Cleanup(func() { groupAlive = probe })
	first := true
	groupAlive = func(pgid int) bool {
		if first {
			first = false
			return true
		}
		return probe(pgid)
	}
	done := doneOf(collect(t, &execRunner{}, []tuiJob{{label: "clean exit"}}, nil))[0]
	if done.code != 1 || done.err == nil || !strings.Contains(done.err.Error(), "exited before a signal could be sent") {
		t.Fatalf("exit code = %d, error = %v", done.code, done.err)
	}
}

func TestTUIRunForeignGroupDoesNotHoldTheBatch(t *testing.T) {
	const key = "GAP_TEST_FOREIGN_WRITER_PIDFILE"
	if pidFile := os.Getenv(key); pidFile != "" {
		writer := exec.Command("/bin/sh", "-c", `exec 3>"$1"; echo 'writer ready'; exec /bin/sleep 30`, "sh", filepath.Join(filepath.Dir(pidFile), "life"))
		ownGroup(writer)
		writer.Stdout = os.Stdout
		if err := writer.Start(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pidFile, []byte(strconv.Itoa(writer.Process.Pid)), 0o600); err != nil {
			writer.Process.Kill()
			writer.Wait()
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	life := hookLifetime(t, dir)
	t.Setenv(key, pidFile)
	t.Cleanup(func() {
		pid, err := strconv.Atoi(strings.TrimSpace(readString(t, pidFile)))
		if err == nil && pid > 0 {
			syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	start := time.Now()
	var ready bool
	msgs := collect(t, &execRunner{}, []tuiJob{{args: []string{"-test.run=^" + t.Name() + "$"}}}, func(msg tea.Msg) {
		if o, ok := msg.(jobOutputMsg); ok && o.line == "writer ready" {
			ready = true
		}
	})
	if !ready {
		t.Fatalf("writer did not report ready on the job pipe: %+v", msgs)
	}
	if time.Since(start) > 6*time.Second {
		t.Fatalf("a writer outside the process group held the batch for %v", time.Since(start))
	}
	pid, err := strconv.Atoi(strings.TrimSpace(readString(t, pidFile)))
	if err != nil || pid <= 0 {
		t.Fatalf("writer PID = %d: %v", pid, err)
	}
	if pgid, err := syscall.Getpgid(pid); err != nil || pgid != pid {
		t.Fatalf("writer %d not alive in its own group at batch finish: pgid = %d, err = %v", pid, pgid, err)
	}
	if err := life(false); err != syscall.EAGAIN {
		t.Fatalf("foreign writer did not keep its pipe open through batch finish: %v", err)
	}
	if done := doneOf(msgs); len(done) != 1 || done[0].code != 0 {
		t.Fatalf("done = %+v", done)
	}
}

func TestTUIRunCancelEndsWithinOneGrace(t *testing.T) {
	tuiHook(t, time.Second, `
trap '' INT TERM
(echo > ready; exec /bin/sleep 30) &
read ok < ready
echo started
wait
`)
	r := &execRunner{}
	var at time.Time
	msgs := collect(t, r, []tuiJob{{label: "remove ua", args: []string{"remove", "--", "ua"}}}, func(msg tea.Msg) {
		if o, ok := msg.(jobOutputMsg); ok && o.line == "started" {
			at = time.Now()
			r.cancel()
		}
	})
	took := time.Since(at)
	done := doneOf(msgs)
	if at.IsZero() || len(done) != 1 || !done[0].cancelled {
		t.Fatalf("done = %+v", done)
	}
	var exit *exec.ExitError
	if !errors.As(done[0].err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("hook did not require SIGKILL: %v", done[0].err)
	}
	if took > 1700*time.Millisecond {
		t.Fatalf("stop took %v with a %v grace", took, tuiStopGrace)
	}
}

func TestTUIStopGraceExpiresDuringQuietWindow(t *testing.T) {
	old := tuiStopGrace
	t.Cleanup(func() { tuiStopGrace = old })
	tuiStopGrace = 100 * time.Millisecond
	c := &childCmd{Cmd: exec.Command("/bin/sh", "-c", `trap 'exit 0' TERM; trap '' INT; echo ready; while :; do :; done`)}
	ownGroup(c.Cmd)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if c.ProcessState == nil {
			c.Process.Kill()
			c.Wait()
		}
	}()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("hook readiness = %q: %v", line, err)
	}
	synctest.Test(t, func(t *testing.T) {
		defer c.disarm()
		if err := c.interrupt(); err != nil {
			t.Fatal(err)
		}
		if err := c.Wait(); err != nil {
			t.Fatalf("hook did not exit on TERM: %v", err)
		}
		gone := groupGone(c.Process.Pid, tuiStopGrace)
		killSent, _ := c.disarm()
		if !gone || killSent {
			t.Fatal("hook exited on TERM but SIGKILL was reported during the quiet window")
		}
	})
}

func TestTUIRunLateCancelStopsDescendants(t *testing.T) {
	dir := tuiHook(t, 300*time.Millisecond, `
(trap 'trap "" TERM; echo started; exec /bin/sleep 30' TERM; trap '' INT; exec 3>life; /bin/sleep 30 & echo > ready; wait) &
read ok < ready
`)
	life := hookLifetime(t, dir)
	r := &execRunner{}
	ch := make(chan tea.Msg, 64)
	jobs := []tuiJob{{label: "remove ua", args: []string{"remove", "--", "ua"}}, {label: "queued", fn: func() error { return nil }}}
	r.start(jobs, func(msg tea.Msg) {
		if o, ok := msg.(jobOutputMsg); ok && o.line == "started" {
			r.cancel()
		}
		ch <- msg
	})
	var stopped bool
	for msg := range ch {
		if s, ok := msg.(jobStartedMsg); ok && s.i == 1 {
			t.Error("queued job started after late Stop")
		}
		if o, ok := msg.(jobOutputMsg); ok && o.line == "started" {
			stopped = true
		}
		if _, ok := msg.(jobsFinishedMsg); ok {
			break
		}
	}
	if !stopped {
		t.Fatal("hook never acknowledged the interrupt after its parent exited")
	}
	if err := life(false); err != io.EOF {
		t.Fatalf("descendant still holds its pipe after late Stop: %v", err)
	}
}

func TestTUIRunStopDuringOutputStartsGraceAtOnce(t *testing.T) {
	dir := tuiHook(t, time.Second, `
(trap '' INT TERM; exec 3>life; echo > ready; exec /bin/sleep 30) >/dev/null 2>&1 &
read ok < ready
echo started
wait
`)
	life := hookLifetime(t, dir)
	r := &execRunner{}
	ch := make(chan tea.Msg, 64)
	var stopped time.Time
	var dead time.Duration
	var readErr error
	r.start([]tuiJob{{label: "remove ua", args: []string{"remove", "--", "ua"}}}, func(msg tea.Msg) {
		if o, ok := msg.(jobOutputMsg); ok && o.line == "started" {
			stopped = time.Now()
			r.cancel()
			readErr = life(true)
			dead = time.Since(stopped)
		}
		ch <- msg
	})
	for msg := range ch {
		if _, ok := msg.(jobsFinishedMsg); ok {
			break
		}
	}
	if stopped.IsZero() || readErr != io.EOF || dead > 1600*time.Millisecond {
		t.Fatalf("descendant pipe after Stop during output: %v after %v (grace %v)", readErr, dead, tuiStopGrace)
	}
}

func tuiHook(t *testing.T, grace time.Duration, body string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), `hook '"$dir`)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	fifo(t, filepath.Join(dir, "ready"))
	script := filepath.Join(dir, "gap")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nset -eu\ncd \"${0%/*}\"\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	oldExe, oldGrace := tuiExecutable, tuiStopGrace
	t.Cleanup(func() { tuiExecutable, tuiStopGrace = oldExe, oldGrace })
	tuiStopGrace = grace
	tuiExecutable = func() (string, error) { return script, nil }
	return dir
}

func hookLifetime(t *testing.T, dir string) func(bool) error {
	t.Helper()
	fd, err := unix.Open(fifo(t, filepath.Join(dir, "life")), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	return func(wait bool) error {
		if err := unix.SetNonblock(fd, !wait); err != nil {
			return err
		}
		for {
			n, err := unix.Read(fd, make([]byte, 1))
			if err == unix.EINTR {
				continue
			}
			if n == 0 && err == nil {
				return io.EOF
			}
			return err
		}
	}
}

func fifo(t *testing.T, path string) string {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTUIReadyNeedsTerminalStdout(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if !isTerminal(null) {
		t.Skip("/dev/null is not a character device here")
	}
	old := os.Stdout
	os.Stdout = null
	defer func() { os.Stdout = old }()
	if stdoutIsTerminal() {
		t.Fatal("/dev/null on stdout counts as a terminal")
	}
}
