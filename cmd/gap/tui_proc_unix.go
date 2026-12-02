//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func foregroundGroup(cmd *exec.Cmd) (func() error, error) {
	ownGroup(cmd)
	noop := func() error { return nil }
	f, ok := cmd.Stdin.(*os.File)
	if !ok {
		return noop, nil
	}
	fd := int(f.Fd())
	pg, e := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if errors.Is(e, unix.ENOTTY) {
		return noop, nil
	}
	if e != nil {
		return nil, e
	}
	if pg != unix.Getpgrp() {
		return nil, errors.New("terminal belongs to a different foreground process group")
	}
	cmd.SysProcAttr.Foreground = true
	cmd.SysProcAttr.Ctty = fd
	return func() error {
		ignored := signal.Ignored(syscall.SIGTTOU)
		if !ignored {
			signal.Ignore(syscall.SIGTTOU)
			defer signal.Reset(syscall.SIGTTOU)
		}
		return unix.IoctlSetPointerInt(fd, unix.TIOCSPGRP, pg)
	}, nil
}

const tuiCancelFD = "GAP_TUI_CANCEL_FD"

func init() {
	raw, ok := os.LookupEnv(tuiCancelFD)
	if !ok {
		return
	}
	os.Unsetenv(tuiCancelFD)
	fd, err := strconv.Atoi(raw)
	var stat unix.Stat_t
	if err != nil || fd < 3 || unix.Fstat(fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFIFO {
		return
	}
	unix.CloseOnExec(fd)
	w := os.NewFile(uintptr(fd), "terminal cancellation")
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, terminationSignals...)
	go func() {
		<-sigs
		signal.Stop(sigs)
		w.Write([]byte{1})
		w.Close()
	}()
}

func (c *childCmd) startForegroundProcess() error {
	if !isRefHandoff(c.Cmd) || c.SysProcAttr == nil || !c.SysProcAttr.Foreground {
		return c.Start()
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer w.Close()
	c.Env = append(c.Environ(), tuiCancelFD+"="+strconv.Itoa(3+len(c.ExtraFiles)))
	c.ExtraFiles = append(c.ExtraFiles, w)
	if err := c.Start(); err != nil {
		r.Close()
		return err
	}
	go func() {
		defer r.Close()
		var b [1]byte
		if _, err := io.ReadFull(r, b[:]); err == nil {
			c.interrupt()
		}
	}()
	return nil
}

var foregroundStopped func(int) bool

func waitForeground(ctx context.Context, cmd *childCmd) error {
	var events chan os.Signal
	if foregroundStopped != nil {
		events = make(chan os.Signal, 1)
		signal.Notify(events, syscall.SIGCHLD)
		defer signal.Stop(events)
	}
	stop, err := cmd.startForeground(ctx)
	if err != nil {
		return err
	}
	defer stop()
	if events == nil {
		return cmd.Wait()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var stopped error
	for {
		select {
		case e := <-done:
			return errors.Join(stopped, e)
		case <-events:
			if foregroundStopped(cmd.Process.Pid) {
				if e := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); e != nil {
					continue
				}
				if e := syscall.Kill(-cmd.Process.Pid, syscall.SIGCONT); e != nil {
					continue
				}
				stopped = errors.New("stopped foreground command cancelled")
				cmd.mu.Lock()
				cmd.armEscalation()
				cmd.signalled = true
				cmd.mu.Unlock()
			}
		}
	}
}

func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func interruptGroup(pgid int) error {
	term := syscall.Kill(-pgid, syscall.SIGTERM)
	intr := syscall.Kill(-pgid, syscall.SIGINT)
	if term != nil {
		return intr
	}
	return term
}

type groupObservation uint8

const (
	groupUnobserved groupObservation = iota
	groupLive
	groupZombies
)

var observeGroup = func(int) groupObservation { return groupUnobserved }

func confirmedZombieGroup(pgid int) bool {
	return observeGroup(pgid) == groupZombies && observeGroup(pgid) == groupZombies
}

func killGroup(pgid int) bool {
	zombies := confirmedZombieGroup(pgid)
	err := syscall.Kill(-pgid, syscall.SIGKILL)
	return err == nil && !zombies
}

var groupAlive = func(pgid int) bool {
	return syscall.Kill(-pgid, 0) != syscall.ESRCH
}

// runOnPty runs cmd with its stdout on a pty, so gap status draws the framed table instead of the
// piped lines. The returned text is the screen with ANSI stripped. ok is false when no pty is available.
var runOnPty = func(cmd *childCmd, cols int) ([]byte, error, bool) {
	// pty.StartWithSize sets Setsid and Setctty, which puts the child in its own process group
	// (pgid == pid). Clear Setpgid first so Start does not conflict with Setsid.
	cmd.SysProcAttr = nil
	if cols < 1 {
		cols = 80
	}
	tty, err := pty.StartWithSize(cmd.Cmd, &pty.Winsize{Rows: 40, Cols: uint16(cols)})
	if err != nil {
		ownGroup(cmd.Cmd)
		return nil, nil, false
	}
	var raw bytes.Buffer
	_, copyErr := io.Copy(&raw, tty)
	_ = tty.Close()
	waitErr := cmd.Wait()
	text := strings.ReplaceAll(ansi.Strip(raw.String()), "\r\n", "\n")
	if copyErr != nil && !errors.Is(copyErr, syscall.EIO) {
		return []byte(text), copyErr, true
	}
	return []byte(text), waitErr, true
}

func groupGone(pgid int, wait time.Duration) bool {
	return waitGroup(pgid, wait, groupAlive)
}

func groupSettled(pgid int, wait time.Duration) bool {
	return waitGroup(pgid, wait, func(pgid int) bool {
		return groupAlive(pgid) && !confirmedZombieGroup(pgid)
	})
}

func waitGroup(pgid int, wait time.Duration, alive func(int) bool) bool {
	if wait == 0 {
		return !alive(pgid)
	}
	var quiet time.Time
	for end := time.Now().Add(wait); ; time.Sleep(20 * time.Millisecond) {
		now := time.Now()
		if alive(pgid) {
			if now.After(end) {
				return false
			}
			quiet = time.Time{}
		} else if quiet.IsZero() {
			quiet = now
		} else if now.Sub(quiet) >= 200*time.Millisecond {
			return true
		}
	}
}
