package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

type tuiJob struct {
	label   string
	name    string
	color   color.Color
	args    []string
	removes string
	fn      func() error
}

type jobStartedMsg struct{ i int }

type jobOutputMsg struct {
	i    int
	line string
}

type jobDoneMsg struct {
	i         int
	code      int
	err       error
	cancelled bool
}

type jobsFinishedMsg struct{}

type statusTextMsg struct {
	gen, req int
	cols     int
	text     string
	err      error
}

var (
	tuiExecutable    = os.Executable
	tuiStopGrace     = 5 * time.Second
	reapExitedLeader = func(*childCmd) {}
)

type childCmd struct {
	*exec.Cmd
	releaseMutation func()
	mu              sync.Mutex
	kill            *time.Timer
	stopDeadline    time.Time
	out             io.Closer
	in              io.Closer
	killSent        bool
	done            bool
	signalled       bool
}

type handedBackMsg struct {
	err    error
	edited string
	note   string
	after  func(error) string
}

// handoff runs a gap command on the real terminal, so its picker, progress bar, and prompts work, then waits for enter.
type handoff struct {
	cmd      *exec.Cmd
	locks    *retainedMutation
	in       io.Reader
	out, err io.Writer
	after    func(error) string
	note     string
	ran      bool
}

func (h *handoff) SetStdin(r io.Reader)  { h.in = r }
func (h *handoff) SetStderr(w io.Writer) { h.err = w }

func (h *handoff) SetStdout(w io.Writer) {
	if out, ok := w.(*confirmOutput); ok {
		w = out.File
	}
	h.out = w
}

// Run gives the terminal to the command. ctrl+c reaches the command but not gap tui, so after
// always runs, before the enter prompt, even when the command is interrupted.
func (h *handoff) Run() error {
	h.ran = true
	h.cmd.Stdin, h.cmd.Stdout, h.cmd.Stderr = h.in, h.out, h.err
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	if len(h.cmd.Args) > 1 {
		fmt.Fprintf(h.out, "gap %s\n\n", h.cmd.Args[1])
	}
	runErr := h.locks.runForeground(ctx, h.cmd)
	stop()
	if h.after != nil {
		h.note = h.after(runErr)
	}
	if warning := h.locks.warning(); warning != "" {
		fmt.Fprintln(h.out, warning)
	}
	fmt.Fprint(h.out, "\nPress enter to return to gap tui.")
	buf := make([]byte, 1)
	for {
		if n, err := h.in.Read(buf); err != nil || (n == 1 && (buf[0] == '\n' || buf[0] == '\r')) {
			break
		}
	}
	return runErr
}

func isRefHandoff(cmd *exec.Cmd) bool {
	return len(cmd.Args) >= 4 && cmd.Args[1] == "update" && strings.HasPrefix(cmd.Args[2], "--tui-from-ref=") && strings.HasPrefix(cmd.Args[3], "--tui-to-ref=")
}

func lockTUICommand(ctx context.Context, cmd *exec.Cmd) (func(), error) {
	if len(cmd.Args) > 1 {
		switch cmd.Args[1] {
		case "update", "remove", "check", "sync", "add", "restore", "pin", "doctor", "init", "uninstall", "self-update":
			home, e := os.UserHomeDir()
			if e != nil {
				return nil, e
			}
			return giveTUILock(ctx, cmd, home)
		}
	}
	return nil, nil
}

const lockRecovery = "Quit and reopen gap to release it."

type retainedMutation struct {
	mu      sync.Mutex
	pgid    int
	release func()
	timer   *time.Timer
}

func (l *retainedMutation) hold(pgid int, release func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pgid, l.release = pgid, release
	quiet := false
	l.timer = time.AfterFunc(time.Second, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.pgid != pgid {
			return
		}
		settled := groupSettled(pgid, 0)
		if settled && (quiet || groupGone(pgid, 0)) {
			l.clear()
		} else {
			quiet = settled
			l.timer.Reset(time.Second)
		}
	})
}

func (l *retainedMutation) warning() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pgid == 0 {
		return ""
	}
	return fmt.Sprintf("Lock held: group %d exit unconfirmed. %s", l.pgid, lockRecovery)
}

func (l *retainedMutation) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clear()
}

func (l *retainedMutation) clear() {
	if l.release != nil {
		l.timer.Stop()
		l.release()
		l.pgid, l.release, l.timer = 0, nil, nil
	}
}

func (c *childCmd) startForeground(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.startForegroundProcess(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		c.interrupt()
	})
	return func() {
		if !stop() {
			<-done
		}
	}, nil
}

func (locks *retainedMutation) runForeground(ctx context.Context, cmd *exec.Cmd) (err error) {
	release, e := lockTUICommand(ctx, cmd)
	if e != nil {
		return e
	}
	if release == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return cmd.Run()
	}
	c := childCmd{Cmd: cmd, releaseMutation: release}
	restore, e := foregroundGroup(cmd)
	if e != nil {
		release()
		return e
	}
	cmd.WaitDelay = tuiStopGrace
	err = waitForeground(ctx, &c)
	var repair error
	if isRefHandoff(cmd) {
		var home string
		if home, repair = os.UserHomeDir(); repair == nil {
			repair = recoverRefSave(home)
		}
	}
	return errors.Join(err, ctx.Err(), repair, c.settle(locks), restore())
}

func gapCommand(ctx context.Context, args ...string) (*childCmd, error) {
	exe, err := tuiExecutable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	ownGroup(cmd)
	c := &childCmd{Cmd: cmd}
	cmd.Cancel = c.interrupt
	cmd.WaitDelay = tuiStopGrace + time.Second
	return c, nil
}

func (c *childCmd) armEscalation() bool {
	if c.done || c.kill != nil || c.Process == nil {
		return false
	}
	pgid := c.Process.Pid
	c.stopDeadline = time.Now().Add(tuiStopGrace)
	c.kill = time.AfterFunc(time.Until(c.stopDeadline), func() { c.escalate(pgid) })
	return true
}

func (c *childCmd) interrupt() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.armEscalation() {
		return nil
	}
	err := interruptGroup(c.Process.Pid)
	c.signalled = err == nil
	return err
}

func (c *childCmd) escalate(pgid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.done && killGroup(pgid) {
		c.killSent = true
	}
}

func (c *childCmd) settle(locks *retainedMutation) error {
	reapExitedLeader(c)
	if c.Process == nil || groupGone(c.Process.Pid, 0) {
		c.disarm()
		if c.releaseMutation != nil {
			c.releaseMutation()
		}
		return nil
	}
	pgid := c.Process.Pid
	zombies := confirmedZombieGroup(pgid)
	c.interrupt()
	gone := groupGone(pgid, max(0, time.Until(c.stopDeadline)))
	if !gone {
		c.escalate(pgid)
		gone = groupSettled(pgid, 2*time.Second)
		reapExitedLeader(c)
		gone = gone || groupGone(pgid, 0)
	}
	killSent, signalled := c.disarm()
	if c.releaseMutation != nil {
		if gone {
			c.releaseMutation()
		} else {
			locks.hold(pgid, c.releaseMutation)
		}
	}
	var why string
	switch {
	case killSent:
		why = "its process group was sent SIGKILL"
		if !gone {
			why += " but its exit could not be confirmed"
		}
	case !gone:
		why = "could not be killed"
	case zombies:
		return nil
	case signalled:
		why = "its process group was sent an interrupt"
	default:
		why = "its process group exited before a signal could be sent"
	}
	return fmt.Errorf("a hook process kept running after the command exited and %s", why)
}

func (c *childCmd) closeIn() {
	c.mu.Lock()
	in := c.in
	c.in = nil
	c.mu.Unlock()
	if in != nil {
		in.Close()
	}
}

func (c *childCmd) disarm() (killSent, signalled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done = true
	if c.kill != nil {
		c.kill.Stop()
	}
	return c.killSent, c.signalled
}

type jobRunner interface {
	start(jobs []tuiJob, send func(tea.Msg))
	cancel()
}

type execRunner struct {
	mu      sync.Mutex
	stop    context.CancelFunc
	child   *childCmd
	stopped bool
	batch   sync.WaitGroup
	locks   retainedMutation
}

func (r *execRunner) wait() {
	r.batch.Wait()
	r.locks.close()
}

func (r *execRunner) cancel() {
	r.mu.Lock()
	r.stopped = true
	if r.stop != nil {
		r.stop()
	}
	child := r.child
	r.mu.Unlock()
	if child != nil {
		child.interrupt()
	}
}

func (r *execRunner) started(c *childCmd) {
	r.mu.Lock()
	r.child = c
	stopped := r.stopped
	r.mu.Unlock()
	if stopped {
		c.interrupt()
	}
}

func (r *execRunner) start(jobs []tuiJob, send func(tea.Msg)) {
	r.mu.Lock()
	r.stopped = false
	r.mu.Unlock()
	r.batch.Add(1)
	go func() {
		defer r.batch.Done()
		for i, job := range jobs {
			r.mu.Lock()
			if r.stopped {
				r.mu.Unlock()
				break
			}
			ctx, stop := context.WithCancel(context.Background())
			r.stop = stop
			r.mu.Unlock()
			send(jobStartedMsg{i: i})
			child, code, err, drained := runJob(ctx, i, job, send, r.started)
			r.mu.Lock()
			var exit *exec.ExitError
			signalled := errors.As(err, &exit) && exit.ExitCode() == -1
			cancelled := r.stopped || ctx.Err() != nil || signalled
			r.stop, r.child = nil, nil
			r.mu.Unlock()
			if child != nil {
				if cleanup := child.settle(&r.locks); cleanup != nil && !cancelled {
					if code == 0 {
						code, err = 1, cleanup
					} else {
						err = fmt.Errorf("%w; %v", err, cleanup)
					}
				}
			}
			stop()
			if drained != nil {
				select {
				case <-drained:
				case <-time.After(2 * time.Second):
					child.closeIn()
					<-drained
				}
			}

			send(jobDoneMsg{i: i, code: code, err: err, cancelled: cancelled && code != 0})
		}
		send(jobsFinishedMsg{})
	}()
}

func runJob(ctx context.Context, i int, job tuiJob, send func(tea.Msg), started func(*childCmd)) (*childCmd, int, error, <-chan struct{}) {
	if job.fn != nil {
		if err := job.fn(); err != nil {
			send(jobOutputMsg{i: i, line: err.Error()})
			return nil, 1, err, nil
		}
		return nil, 0, nil, nil
	}
	cmd, err := gapCommand(ctx, job.args...)
	if err != nil {
		return nil, 1, err, nil
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, 1, err, nil
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.out, cmd.in = pw, pr
	cmd.releaseMutation, err = lockTUICommand(ctx, cmd.Cmd)
	if err != nil {
		pw.Close()
		pr.Close()
		send(jobOutputMsg{i: i, line: err.Error()})
		return nil, 1, err, nil
	}
	if err := cmd.Start(); err != nil {
		if cmd.releaseMutation != nil {
			cmd.releaseMutation()
		}
		pw.Close()
		pr.Close()
		send(jobOutputMsg{i: i, line: err.Error()})
		return nil, 1, err, nil
	}
	pw.Close()
	started(cmd)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pr.Close()
		lines := bufio.NewScanner(pr)
		lines.Buffer(make([]byte, 64*1024), 1024*1024)
		for lines.Scan() {
			send(jobOutputMsg{i: i, line: lines.Text()})
		}
		io.Copy(io.Discard, pr)
	}()
	err = cmd.Wait()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return cmd, 0, nil, done
	case errors.As(err, &exit):
		return cmd, max(exit.ExitCode(), 1), err, done
	}
	return cmd, 1, err, done
}

type childGroup struct {
	mu     sync.Mutex
	ctx    context.Context
	stop   context.CancelFunc
	active sync.WaitGroup
}

func newChildGroup() *childGroup {
	ctx, stop := context.WithCancel(context.Background())
	return &childGroup{ctx: ctx, stop: stop}
}

func (g *childGroup) join() (context.Context, func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctx.Err() != nil {
		return nil, nil, false
	}
	g.active.Add(1)
	return g.ctx, g.active.Done, true
}

func (g *childGroup) close() {
	g.mu.Lock()
	g.stop()
	g.mu.Unlock()
	g.active.Wait()
}

func statusText(g *childGroup, req context.Context, cols int) tea.Cmd {
	return func() tea.Msg {
		group, done, ok := g.join()
		if !ok {
			return nil
		}
		defer done()
		ctx, cancel := context.WithCancel(group)
		defer cancel()
		defer context.AfterFunc(req, cancel)()
		tmp, err := os.MkdirTemp("", "gap-status-")
		if err != nil {
			return statusTextMsg{err: err}
		}
		defer os.RemoveAll(tmp)
		cmd, err := gapCommand(ctx, "status")
		if err != nil {
			return statusTextMsg{err: err}
		}
		cmd.Env = append(cmd.Env, "TMPDIR="+tmp)
		out, err := runStatus(cmd, cols)
		cmd.settle(nil)
		if req.Err() != nil {
			return nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = nil
		}
		return statusTextMsg{cols: cols, text: strings.TrimRight(string(out), "\n"), err: err}
	}
}

// runStatus runs gap status. A terminal shows the framed table, so the child gets one when the
// platform can hand it a pty; the pipe fallback is what a non-terminal status prints.
// cols is the pane the table has to fit, since the child sizes itself to the pty.
func runStatus(cmd *childCmd, cols int) ([]byte, error) {
	if out, err, ok := runOnPty(cmd, cols); ok {
		return out, err
	}
	return cmd.CombinedOutput()
}
