package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestSpinnerFramesFitTerminalWidth(t *testing.T) {
	prevOut, prevWidth := spinnerOut, spinnerWidth
	t.Cleanup(func() { spinnerOut, spinnerWidth = prevOut, prevWidth })
	title := "Resolving main on https://github.com/kunchenguid/chrome-devtools-axi"
	for _, columns := range []int{40, 60} {
		var buf bytes.Buffer
		spinnerOut = func() (io.Writer, bool) { return &buf, true }
		spinnerWidth = func() int { return columns }
		if _, err := spin(title, func() (int, error) { time.Sleep(250 * time.Millisecond); return 0, nil }); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		if !strings.HasSuffix(out, "\r"+ansi.EraseEntireLine) {
			t.Fatalf("%d columns: cleanup does not clear the line: %q", columns, out)
		}
		frames := strings.Split(strings.TrimSuffix(out, "\r"+ansi.EraseEntireLine), "\r")[1:]
		if len(frames) < 2 {
			t.Fatalf("%d columns: want several frames, got %q", columns, out)
		}
		for _, frame := range frames {
			if !strings.HasPrefix(frame, ansi.EraseEntireLine) || strings.Contains(frame, "\n") {
				t.Fatalf("%d columns: frame does not redraw one line: %q", columns, frame)
			}
			text := ansi.Strip(frame)
			if width := ansi.StringWidth(text); width >= columns {
				t.Fatalf("%d columns: frame is %d columns and wraps: %q", columns, width, text)
			}
			if !strings.HasSuffix(text, "…") || !strings.Contains(text, "Resolving main on https://") {
				t.Fatalf("%d columns: title not truncated with an ellipsis: %q", columns, text)
			}
		}
	}
}

func probeSpinner(t *testing.T, fn func()) (started bool, before, stdout string) {
	started, before, _, stdout = probeSpinnerDraws(t, fn)
	return started, before, stdout
}

func probeSpinnerDraws(t *testing.T, fn func()) (started bool, before, during, stdout string) {
	t.Helper()
	dir := t.TempDir()
	out, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	errOut, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	prevOut, prevTerm, prevStdout, prevStderr := spinnerOut, stdoutTerminal, os.Stdout, os.Stderr
	var mu sync.Mutex
	var size, last int64
	stdoutSize := func() int64 {
		info, err := out.Stat()
		if err != nil {
			t.Error(err)
			return 0
		}
		return info.Size()
	}
	spinnerOut = func() (io.Writer, bool) {
		mu.Lock()
		defer mu.Unlock()
		if !started {
			started, size = true, stdoutSize()
		}
		return writerFunc(func(p []byte) (int, error) {
			mu.Lock()
			defer mu.Unlock()
			last = stdoutSize()
			return len(p), nil
		}), true
	}
	stdoutTerminal = func() bool { return true }
	os.Stdout, os.Stderr = out, errOut
	func() {
		defer func() {
			spinnerOut, stdoutTerminal, os.Stdout, os.Stderr = prevOut, prevTerm, prevStdout, prevStderr
		}()
		fn()
	}()
	out.Close()
	errOut.Close()
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return started, string(b[:size]), string(b[size:max(last, size)]), string(b)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestWrappedCommandsSpinBeforeOutput(t *testing.T) {
	echo := func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		repo, _ := echoFixture(t, home, "#!/bin/sh\nexit 0\n")
		t.Chdir(repo)
		sourceRootFor = repo
		t.Cleanup(func() { sourceRootFor = "" })
	}
	utility := func(t *testing.T) {
		e := newUtilityEnv(t, hookManifest)
		if _, _, out := probeSpinner(t, func() { runAdd(addGlobalArgs(e.remote)) }); out == "" {
			t.Fatal("gap add printed nothing")
		}
	}
	for _, tc := range []struct {
		args  []string
		setup func(*testing.T)
	}{
		{[]string{"status"}, echo},
		{[]string{"check"}, echo},
		{[]string{"doctor"}, echo},
		{[]string{"restore"}, echo},
		{[]string{"update", "remote"}, utility},
		{[]string{"remove", "remote"}, utility},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			tc.setup(t)
			started, before, out := probeSpinner(t, func() { run(tc.args) })
			if !started || before != "" || out == "" {
				t.Fatalf("spinner started=%t after output %q, stdout %q", started, before, out)
			}
		})
	}
	t.Run("add", func(t *testing.T) {
		e := newUtilityEnv(t, hookManifest)
		started, before, out := probeSpinner(t, func() { runAdd(addGlobalArgs(e.remote)) })
		if !started || strings.Contains(before, "Found") || !strings.Contains(out, "Found 1 skill") {
			t.Fatalf("spinner must turn while the source is fetched: started=%t, stdout before %q", started, before)
		}
	})
	t.Run("add dirty local", func(t *testing.T) {
		e := newUtilityEnv(t, hookManifest)
		write(t, filepath.Join(e.remote, "scratch.txt"), "dirty\n")
		started, before, during, out := probeSpinnerDraws(t, func() { runAdd(addGlobalArgs(e.remote)) })
		if !started || during != "" || strings.Contains(before, "Note:") || !strings.Contains(out, "Note: "+e.remote+" has uncommitted changes; gap installs commit ") {
			t.Fatalf("dirty note must follow the spinner: started=%t, stdout before %q, while spinning %q, stdout %q", started, before, during, out)
		}
	})
}

func TestSpinNestsInWorkingSpinner(t *testing.T) {
	prevOut, prevTerm, prevWidth := spinnerOut, stdoutTerminal, spinnerWidth
	t.Cleanup(func() { spinnerOut, stdoutTerminal, spinnerWidth = prevOut, prevTerm, prevWidth })
	var mu sync.Mutex
	var buf bytes.Buffer
	draws := 0
	spinnerOut = func() (io.Writer, bool) {
		mu.Lock()
		defer mu.Unlock()
		draws++
		return lockedWriter{&mu, &buf}, true
	}
	stdoutTerminal = func() bool { return true }
	spinnerWidth = func() int { return 0 }
	work := beginWorking("Checking components")
	inner := beginWorking("Fetching x")
	if _, err := spin("Resolving master", func() (int, error) {
		if got := *work.label.Load(); got != "Resolving master" {
			t.Errorf("label during spin = %q", got)
		}
		time.Sleep(250 * time.Millisecond)
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := *work.label.Load(); got != "Fetching x" {
		t.Errorf("label after spin = %q", got)
	}
	inner.end()
	if got := *work.label.Load(); got != "Checking components" {
		t.Errorf("label after nested working = %q", got)
	}
	work.end()
	if liveWorking.Load() != nil {
		t.Fatal("ended spinner still live")
	}
	mu.Lock()
	defer mu.Unlock()
	if draws != 1 {
		t.Fatalf("want one spinner renderer, got %d", draws)
	}
	out := ansi.Strip(buf.String())
	if !strings.Contains(out, "Resolving master") || !strings.HasSuffix(buf.String(), "\r"+ansi.EraseEntireLine) {
		t.Fatalf("spinner output %q", out)
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
