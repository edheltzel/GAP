package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTUIRenderFitsWidth(t *testing.T) {
	long := strings.Repeat("0123456789", 30)
	for _, w := range []int{40, 60, 80, 100, 140} {
		m, _ := tuiFixture(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		widest := 0
		check := func(view string) {
			t.Helper()
			lines := strings.Split(m.render(), "\n")
			if len(lines) > 24 {
				t.Errorf("width %d %s: %d lines, want <= 24", w, view, len(lines))
			}
			for i, l := range lines {
				lw := ansi.StringWidth(l)
				widest = max(widest, lw)
				if lw > w {
					t.Errorf("width %d %s: line %d is %d cols: %q", w, view, i, lw, ansi.Strip(l))
				}
			}
		}
		check("items")
		press(m, "2")
		m.Update(statusTextMsg{req: m.statusReq, text: long + "\nshort"})
		check("status")
		press(m, "3")
		check("projects")
		press(m, "1", "x")
		check("disable confirm")
		press(m, "esc", "j", "space", "space", "d")
		check("confirm")
		press(m, "enter")
		m.Update(jobStartedMsg{i: 0})
		m.Update(jobOutputMsg{i: 0, line: long})
		check("run")
		press(m, "esc")
		check("ask")
		press(m, "esc")
		m.Update(jobDoneMsg{i: 0})
		m.Update(jobStartedMsg{i: 1})
		m.Update(jobOutputMsg{i: 1, line: long})
		m.Update(jobDoneMsg{i: 1, code: 1})
		m.Update(jobsFinishedMsg{})
		check("summary")
		t.Logf("width %d: widest line %d", w, widest)
	}
}

func TestTUIBatchRunsLikeAUP(t *testing.T) {
	m := newTUIModel(t.TempDir(), t.TempDir(), t.TempDir(), darkPalette)
	f := &fakeRunner{}
	m.runner = f
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	m.clock = func() time.Time { return now }
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(loadedMsg{items: []itemRow{
		{ID: "echo", Source: "default", Color: "#FF79C6"},
		{ID: "off", Source: "default", Disabled: true},
		{ID: "recall", Source: "default"},
	}})
	if cmd := m.key(tea.KeyPressMsg{Code: 's', Text: "s"}); cmd == nil || len(f.started) != 0 || m.mode != modeBrowse {
		t.Fatalf("s should hand the terminal to gap sync, got cmd=%v started=%d mode=%v", cmd != nil, len(f.started), m.mode)
	}
	press(m, "U")
	if !strings.Contains(ansi.Strip(m.render()), "Update 3 items?") {
		t.Fatalf("update-all confirm missing:\n%s", ansi.Strip(m.render()))
	}
	if cmd := m.key(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd == nil || len(f.started) != 0 || m.pendingExec != nil {
		t.Fatalf("confirmed U should hand the terminal to gap update, got cmd=%v started=%d", cmd != nil, len(f.started))
	}
	m.run([]tuiJob{
		{label: "update echo", name: "echo", color: m.groupColor("echo"), args: []string{"update", "echo"}},
		{label: "update recall", name: "recall", color: m.groupColor("recall"), args: []string{"update", "recall"}},
		{label: "check all", args: []string{"check"}},
	})
	if c := m.jobs[0].color; c != lipgloss.Color("#FF79C6") {
		t.Fatalf("echo color %v, want its configured #FF79C6", c)
	}
	if a, b := m.groupColor("recall"), m.st.pal.group("", "recall"); a != b {
		t.Fatalf("recall color %v differs from the CLI bar's %v", a, b)
	}
	m.Update(jobStartedMsg{i: 0})
	now = now.Add(3 * time.Second)
	m.Update(jobDoneMsg{i: 0})
	m.Update(jobStartedMsg{i: 1})
	now = now.Add(2 * time.Second)
	m.now = now
	view := ansi.Strip(m.render())
	for _, want := range []string{"\u2584\u2584\u2584\u2584\u2584\u2584\u2584", "global agent policy", "1/3  00:05", "\u2713 echo", "recall", "00:02", " 33%", "\u2501", "f follow"} {
		if !strings.Contains(view, want) {
			t.Fatalf("run view lacks %q:\n%s", want, view)
		}
	}
	if lines := strings.Split(m.render(), "\n"); len(lines) > 30 {
		t.Fatalf("run view is %d lines, want <= 30", len(lines))
	}
	m.Update(jobDoneMsg{i: 1, code: 2})
	m.Update(jobStartedMsg{i: 2})
	m.Update(jobDoneMsg{i: 2})
	m.Update(jobsFinishedMsg{})
	view = ansi.Strip(m.render())
	for _, want := range []string{"failed (exit 2)", "2 ok, 1 failed", "100%"} {
		if !strings.Contains(view, want) {
			t.Fatalf("summary lacks %q:\n%s", want, view)
		}
	}
}

func TestTUIConfirmListsEveryID(t *testing.T) {
	m := newTUIModel(t.TempDir(), t.TempDir(), t.TempDir(), darkPalette)
	f := &fakeRunner{}
	m.runner = f
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	var rows []itemRow
	var ids []string
	for i := range 32 {
		id := fmt.Sprintf("util-%02d", i)
		ids = append(ids, id)
		rows = append(rows, itemRow{ID: id, Source: "user", Scope: "global", Commit: "1111111", Store: storeOK, Pinned: true})
	}
	m.Update(loadedMsg{items: rows})
	for range ids {
		press(m, "space")
	}
	if len(m.marked) != 32 {
		t.Fatalf("marked %d, want 32", len(m.marked))
	}
	press(m, "d")
	seen := map[string]bool{}
	check := func(step int) {
		t.Helper()
		raw := strings.Split(m.render(), "\n")
		if len(raw) > 24 {
			t.Errorf("step %d: %d lines, want <= 24", step, len(raw))
		}
		var text []string
		for i, l := range raw {
			if lw := ansi.StringWidth(l); lw > 40 {
				t.Errorf("step %d: line %d is %d cols: %q", step, i, lw, ansi.Strip(l))
			}
			inner := strings.Trim(ansi.Strip(l), " \u2502")
			text = append(text, inner)
			if slices.Contains(ids, inner) {
				seen[inner] = true
			}
		}
		joined := strings.Join(text, " ")
		for _, want := range []string{"Remove 32 packages?", "~/.gap/backups/", "enter confirms, esc goes back", "more (j/k scrolls)"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("step %d: %q missing:\n%s", step, want, strings.Join(text, "\n"))
			}
		}
	}
	check(0)
	press(m, "enter")
	if len(f.started) != 0 || m.mode != modeConfirm {
		t.Fatal("enter removed packages that had not been displayed")
	}
	for step := 1; step <= 40; step++ {
		press(m, "j")
		check(step)
	}
	for step := 41; step <= 45; step++ {
		press(m, "k")
		check(step)
	}
	if len(seen) != 32 {
		var missing []string
		for _, id := range ids {
			if !seen[id] {
				missing = append(missing, id)
			}
		}
		t.Fatalf("ids never shown: %v", missing)
	}
	press(m, "enter")
	if len(f.started) != 1 || len(f.started[0]) != 32 {
		t.Fatalf("started %d batches, want one of 32", len(f.started))
	}
	for i, job := range f.started[0] {
		if got := strings.Join(job.args, " "); got != "remove -- "+ids[i] {
			t.Fatalf("job %d = %q", i, got)
		}
	}
}

func TestTUIConfirmShortTerminalKeepsHint(t *testing.T) {
	for _, h := range []int{11, 12, 16} {
		m, _ := tuiFixture(t)
		press(m, "j", "space", "space", "d")
		m.Update(tea.WindowSizeMsg{Width: 40, Height: h})
		raw := strings.Split(m.render(), "\n")
		if len(raw) > h {
			t.Errorf("height %d: %d lines", h, len(raw))
		}
		text := ansi.Strip(strings.Join(raw, "\n"))
		for _, want := range []string{"Remove 2 packages?", "enter confirms, esc goes back"} {
			if !strings.Contains(text, want) {
				t.Errorf("height %d: %q missing:\n%s", h, want, text)
			}
		}
	}
}

func confirmFixture(t *testing.T, w, h int, ids ...string) (*tuiModel, *fakeRunner) {
	t.Helper()
	m, f := tuiFixture(t)
	var rows []itemRow
	for _, id := range ids {
		rows = append(rows, itemRow{ID: id, Source: "user", Scope: "global", Commit: "1111111", Store: storeOK, Pinned: true})
	}
	m.Update(loadedMsg{items: rows})
	for range ids {
		press(m, "space")
	}
	press(m, "d")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

func TestTUIConfirmShowsLongIDsInFull(t *testing.T) {
	long := "u" + strings.Repeat("x", 88) + "z"
	m, f := confirmFixture(t, 40, 11, "ua", long)
	seen := map[string]bool{}
	for step := range 12 {
		raw := strings.Split(m.render(), "\n")
		if len(raw) > 11 {
			t.Fatalf("step %d: %d lines", step, len(raw))
		}
		text := ansi.Strip(strings.Join(raw, "\n"))
		if !strings.Contains(text, "Remove 2 packages?") || !strings.Contains(text, "enter confirms, esc goes back") {
			t.Fatalf("step %d:\n%s", step, text)
		}
		for _, l := range raw {
			if ansi.StringWidth(l) > 40 {
				t.Fatalf("step %d: line too wide: %q", step, ansi.Strip(l))
			}
			seen[strings.Trim(ansi.Strip(l), " \u2502")] = true
		}
		press(m, "j")
	}
	var chunks []string
	for _, row := range m.wrapLines([]string{"  " + long}) {
		chunk := strings.TrimSpace(ansi.Strip(row))
		if chunk == "" {
			continue
		}
		chunks = append(chunks, chunk)
		if !seen[chunk] {
			t.Fatalf("row %q of the long id was never shown; saw %v", chunk, seen)
		}
	}
	if strings.Join(chunks, "") != long {
		t.Fatalf("rows %q do not spell %s", chunks, long)
	}
	press(m, "enter")
	if len(f.started) != 1 {
		t.Fatal("a confirmation with visible targets did not start")
	}
}

func TestTUIConfirmBlockedWhenNoTargetFits(t *testing.T) {
	m, f := confirmFixture(t, 40, 9, "ua", "ub")
	m.render()
	press(m, "enter")
	if len(f.started) != 0 || m.mode != modeConfirm || !strings.Contains(m.note, "Enlarge the terminal") {
		t.Fatalf("started %v mode %v note %q\n%s", f.started, m.mode, m.note, screen(m))
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 11})
	press(m, "enter")
	if len(f.started) != 0 {
		t.Fatal("resize armed confirmation before drawing the targets")
	}
	m.render()
	press(m, "enter")
	if len(f.started) != 1 {
		t.Fatal("enter after enlarging did not start")
	}
}

func holdTUILock(t *testing.T, m *tuiModel) *retainedMutation {
	t.Helper()
	r := &execRunner{}
	r.locks.pgid, r.locks.release, r.locks.timer = 4242, func() {}, time.AfterFunc(time.Hour, func() {})
	t.Cleanup(r.locks.close)
	m.runner = r
	return &r.locks
}

func TestTUILockWarningKeepsControlsOnScreen(t *testing.T) {
	for _, tc := range []struct {
		w, h int
		run  bool
		want []string
	}{
		{20, 11, false, []string{"Quit and reopen", "1 Items", "NORMAL", "? all keys"}},
		{20, 13, false, []string{"Lock held", "Quit and reopen", "1 Items", "NORMAL", "? all keys"}},
		{32, 12, false, []string{"Lock held", "Quit and reopen gap", "1 Items", "NORMAL", "? all keys"}},
		{60, 11, false, []string{"Quit and reopen gap", "1 Items", "NORMAL", "? all keys"}},
		{32, 10, true, []string{"Lock held", "Quit and reopen gap", "RUN"}},
	} {
		m, _ := tuiFixture(t)
		if tc.run {
			press(m, "j", "space", "space", "d")
			m.render()
			press(m, "enter")
		}
		holdTUILock(t, m)
		m.Update(tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
		raw := strings.Split(m.render(), "\n")
		text := ansi.Strip(strings.Join(raw, "\n"))
		if len(raw) > tc.h {
			t.Errorf("%dx%d: %d lines:\n%s", tc.w, tc.h, len(raw), text)
			continue
		}
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("%dx%d: %q missing:\n%s", tc.w, tc.h, want, text)
			}
		}
		for i, l := range raw {
			if lw := ansi.StringWidth(l); lw > tc.w {
				t.Errorf("%dx%d: line %d is %d cols", tc.w, tc.h, i, lw)
			}
		}
	}
}

func TestTUIHelpResizesWithLockWarning(t *testing.T) {
	m, _ := tuiFixture(t)
	held := holdTUILock(t, m)
	m.Update(tea.WindowSizeMsg{Width: 32, Height: 16})
	press(m, "?")
	m.render()
	held.close()
	m.helpVP.SetYOffset(1)
	raw := strings.Split(m.render(), "\n")
	if want := m.bodyHeight() - 4; m.helpVP.Height() != want {
		t.Fatalf("help height %d after the warning cleared, want %d", m.helpVP.Height(), want)
	}
	if m.helpVP.YOffset() != 1 {
		t.Fatalf("scroll offset %d, want 1", m.helpVP.YOffset())
	}
	if len(raw) > 16 {
		t.Fatalf("help is %d lines", len(raw))
	}
	holdTUILock(t, m)
	raw = strings.Split(m.render(), "\n")
	if want := m.bodyHeight() - 4; m.helpVP.Height() != want || len(raw) > 16 {
		t.Fatalf("help height %d, want %d; %d lines:\n%s", m.helpVP.Height(), want, len(raw), ansi.Strip(strings.Join(raw, "\n")))
	}
}

func holdLockWarning(m *tuiModel) {
	m.lockWarn = func() string {
		return "Lock held: group 4242 exit unconfirmed. Quit and reopen gap to release it."
	}
}

func TestTUILockWarningFitsShortTerminal(t *testing.T) {
	m, _ := tuiFixture(t)
	holdLockWarning(m)
	m.Update(tea.WindowSizeMsg{Width: 32, Height: 11})
	raw := strings.Split(m.render(), "\n")
	if len(raw) > 11 {
		t.Fatalf("browse is %d lines:\n%s", len(raw), ansi.Strip(strings.Join(raw, "\n")))
	}
	text := ansi.Strip(strings.Join(raw, "\n"))
	for _, want := range []string{"Lock held", "group 4242", "Quit and reopen gap", "1 Items", "q quit"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q:\n%s", want, text)
		}
	}
	for i, l := range raw {
		if lw := ansi.StringWidth(l); lw > 32 {
			t.Errorf("line %d is %d cols: %q", i, lw, ansi.Strip(l))
		}
	}
	press(m, "j", "space", "space", "d")
	m.Update(tea.WindowSizeMsg{Width: 32, Height: 12})
	raw = strings.Split(m.render(), "\n")
	if len(raw) > 12 {
		t.Fatalf("confirm is %d lines", len(raw))
	}
	text = ansi.Strip(strings.Join(raw, "\n"))
	flat := strings.Join(strings.Fields(strings.ReplaceAll(text, "│", " ")), " ")
	for _, want := range []string{"Remove 2 packages?", "ua", "ub", "enter confirms, esc goes"} {
		if !strings.Contains(flat, want) {
			t.Errorf("confirm missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Too small to list") {
		t.Fatalf("packages fit but were hidden:\n%s", text)
	}
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 12})
	m.render()
	narrow := screen(m)
	if !strings.Contains(narrow, "Quit and reopen gap") {
		t.Fatalf("the recovery instruction was cut off:\n%s", narrow)
	}
	if !strings.Contains(narrow, "Too small") || strings.Contains(narrow, "ua") || strings.Contains(narrow, "ub") || m.confirmShown != 0 {
		t.Fatalf("narrow confirm listed the packages:\n%s", narrow)
	}
	m.lockWarn = nil
	press(m, "enter")
	if m.mode != modeConfirm || !strings.Contains(m.note, "Enlarge the terminal") {
		t.Fatalf("enter used the cleared warning, mode %v note %q", m.mode, m.note)
	}
	cleared := screen(m)
	if !strings.Contains(cleared, "ua") || !strings.Contains(cleared, "ub") {
		t.Fatalf("cleared warning did not show the packages:\n%s", cleared)
	}
	press(m, "enter")
	if m.mode != modeRun {
		t.Fatal("second enter did not start")
	}
}

func TestTUIConfirmDoesNotCountUnflushedIDs(t *testing.T) {
	m, f := confirmFixture(t, 40, 11, "ua", "ub", "uc", "ud")
	output, err := os.CreateTemp(t.TempDir(), "frames")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	m.confirmOut = newConfirmOutput(output)
	paint := func() {
		t.Helper()
		view := m.View()
		if _, err := m.confirmOut.Write([]byte(ansi.SetWindowTitle(view.WindowTitle) + view.Content)); err != nil {
			t.Fatal(err)
		}
	}
	paint()
	for range 3 {
		press(m, "j")
		m.View()
	}
	paint()
	press(m, "enter")
	if len(f.started) != 0 || m.mode != modeConfirm {
		t.Fatal("unflushed views armed removal")
	}
	for range 3 {
		press(m, "k")
		paint()
	}
	press(m, "enter")
	if len(f.started) != 1 {
		t.Fatal("flushed views did not arm removal")
	}
}

func TestTUIConfirmRetainsMultipleFlushedFrames(t *testing.T) {
	m, f := confirmFixture(t, 40, 11, "ua", "ub", "uc")
	output, err := os.CreateTemp(t.TempDir(), "frames")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	m.confirmOut = newConfirmOutput(output)
	for top := range 3 {
		m.confirmTop = top
		view := m.View()
		if _, err := m.confirmOut.Write([]byte(ansi.SetWindowTitle(view.WindowTitle) + view.Content)); err != nil {
			t.Fatal(err)
		}
	}
	press(m, "enter")
	if len(f.started) != 1 {
		t.Fatal("confirmation lost earlier frames flushed before the next key")
	}
}

func TestTUIConfirmCanPageOneIDAtATime(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {20, 11}, {15, 10}, {7, 10}} {
		m, f := confirmFixture(t, size[0], size[1], "ua", "ub", "uc")
		for _, id := range []string{"ua", "ub", "uc"} {
			text := screen(m)
			lines := strings.Split(text, "\n")
			visible := slices.ContainsFunc(lines, func(line string) bool { return strings.Trim(line, " │") == id })
			if !visible || !strings.Contains(text, "j/k") {
				t.Fatalf("%dx%d: missing %q or scroll cue:\n%s", size[0], size[1], id, text)
			}
			if size[0] >= len("j/k Enter Esc") && !strings.Contains(text, "j/k Enter Esc") {
				t.Fatalf("%dx%d: paging controls truncated:\n%s", size[0], size[1], text)
			}
			if id != "uc" {
				press(m, "enter")
				if len(f.started) != 0 {
					t.Fatal("enter started before all IDs were displayed")
				}
				press(m, "j")
			}
		}
		press(m, "enter")
		if len(f.started) != 1 {
			t.Fatal("confirmation did not see all three IDs")
		}
	}
}

func TestTUIConfirmNarrowSinglePageKeepsEnterAndEsc(t *testing.T) {
	m, f := confirmFixture(t, 12, 10, "ua")
	if text := screen(m); !strings.Contains(text, "Enter Esc") || !strings.Contains(text, "ua") {
		t.Fatalf("one-page confirmation lacks its ID or controls:\n%s", text)
	}
	press(m, "enter")
	if len(f.started) != 1 {
		t.Fatal("displayed ID did not arm confirmation")
	}
}

func TestTUIConfirmAcknowledgesBubbleTeaOutput(t *testing.T) {
	m, f := confirmFixture(t, 40, 11, "ua", "ub")
	output, err := os.CreateTemp(t.TempDir(), "frames")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	m.confirmOut = newConfirmOutput(output)
	p := tea.NewProgram(m, tea.WithContext(t.Context()), tea.WithInput(nil), tea.WithOutput(m.confirmOut), tea.WithWindowSize(40, 11), tea.WithoutSignalHandler())
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	defer p.Kill()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		m.confirmOut.mu.Lock()
		flushed := m.confirmOut.last.epoch != 0
		m.confirmOut.mu.Unlock()
		if flushed {
			break
		}
		select {
		case <-ticker.C:
		case err := <-done:
			t.Fatalf("TUI stopped before flushing confirmation: %v", err)
		case <-deadline.C:
			t.Fatal("renderer never acknowledged confirmation")
		}
	}
	p.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	p.Quit()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(f.started) != 1 {
		t.Fatal("terminal write did not arm confirmation")
	}
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	if text := ansi.Strip(string(data)); !strings.Contains(text, "ua") || !strings.Contains(text, "ub") || strings.Contains(string(data), m.confirmOut.marker) {
		t.Fatalf("unexpected terminal output: %q", text)
	}
}

func TestTUIConfirmTinyTerminalCanBackOut(t *testing.T) {
	m, f := confirmFixture(t, 40, 8, "ua", "ub")
	if lines := strings.Split(screen(m), "\n"); len(lines) > 8 {
		t.Fatalf("confirmation exceeded terminal: %q", lines)
	}
	press(m, "enter", "esc")
	if m.mode != modeBrowse || len(f.started) != 0 {
		t.Fatal("tiny confirmation accepted removal or trapped navigation")
	}
	holdLockWarning(m)
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 6})
	if lines := strings.Split(screen(m), "\n"); len(lines) > 6 {
		t.Fatalf("locked browse exceeded terminal: %q", lines)
	}
}

func TestTUIConfirmNarrowLockWithVerticalSpace(t *testing.T) {
	m, f := confirmFixture(t, 20, 24, "ua", "ub")
	holdLockWarning(m)
	text := screen(m)
	for _, want := range []string{"Quit and reopen gap", "  ua", "  ub"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	press(m, "enter")
	if len(f.started) != 1 {
		t.Fatal("visible IDs did not arm confirmation")
	}
}

func TestTUIHelpResizesWhenLockWarningClears(t *testing.T) {
	m, _ := tuiFixture(t)
	holdLockWarning(m)
	m.Update(tea.WindowSizeMsg{Width: 32, Height: 14})
	press(m, "?")
	if !m.showHelp {
		t.Fatal("help did not open")
	}
	before := m.helpVP.Height()
	m.helpVP.SetYOffset(2)
	m.lockWarn = nil
	if held := m.retainedLock(); held != nil {
		held.clear()
	}
	view := m.render()
	if strings.Contains(ansi.Strip(view), "Lock held") {
		t.Fatal("warning still shown")
	}
	if got := m.helpVP.Height(); got <= before {
		t.Fatalf("help height %d, was %d", got, before)
	}
	if m.helpVP.YOffset() != 2 {
		t.Fatalf("scroll offset %d, want 2", m.helpVP.YOffset())
	}
	if lines := strings.Split(view, "\n"); len(lines) > 15 {
		t.Fatalf("help is %d lines", len(lines))
	}
}

func TestTUIRunSignalledChildIsCancelled(t *testing.T) {
	old := tuiExecutable
	t.Cleanup(func() { tuiExecutable = old })
	killer := filepath.Join(t.TempDir(), "gap")
	write(t, killer, "#!/bin/sh\nkill -TERM $$\n")
	if err := os.Chmod(killer, 0o755); err != nil {
		t.Fatal(err)
	}
	tuiExecutable = func() (string, error) { return killer, nil }
	done := doneOf(collect(t, &execRunner{}, []tuiJob{{label: "remove ua", args: []string{"remove", "ua"}}}, nil))
	if len(done) != 1 || !done[0].cancelled || done[0].code < 1 {
		t.Fatalf("done = %+v", done)
	}
	m, _ := tuiFixture(t)
	press(m, "j", "d")
	m.render()
	press(m, "enter")
	m.Update(jobStartedMsg{i: 0})
	m.Update(done[0])
	m.Update(jobsFinishedMsg{})
	s := screen(m)
	if !strings.Contains(s, "cancelled") || strings.Contains(s, "exit -1") || strings.Contains(s, "failed (exit") {
		t.Fatalf("summary:\n%s", s)
	}
}

func TestTUIShortTerminalKeepsModeAndFooter(t *testing.T) {
	for name, open := range map[string]func(*tuiModel){
		"items":    func(*tuiModel) {},
		"status":   func(m *tuiModel) { press(m, "2") },
		"projects": func(m *tuiModel) { press(m, "3") },
		"detail":   func(m *tuiModel) { press(m, "enter") },
		"help":     func(m *tuiModel) { press(m, "?") },
		"filter":   func(m *tuiModel) { press(m, "/") },
		"command":  func(m *tuiModel) { press(m, ":") },
		"search":   func(m *tuiModel) { press(m, "S") },
		"form":     func(m *tuiModel) { press(m, "a") },
		"confirm":  func(m *tuiModel) { press(m, "j", "d") },
		"run":      func(m *tuiModel) { press(m, "c") },
		"ask":      func(m *tuiModel) { press(m, "c", "esc") },
		"summary":  func(m *tuiModel) { press(m, "c"); m.Update(jobsFinishedMsg{}) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := tuiFixture(t)
			open(m)
			for height := 6; height <= 14; height++ {
				for _, width := range []int{20, 42, 72, 140} {
					m.Update(tea.WindowSizeMsg{Width: width, Height: height})
					out := screen(m)
					if got := lipgloss.Height(out); got > height {
						t.Errorf("%dx%d renders %d rows:\n%s", width, height, got, out)
					}
					if name == "items" || name == "projects" || name == "filter" || name == "command" {
						if m.cramped() != strings.Contains(out, "Resize terminal") || m.cramped() == strings.Contains(out, "▌ ") {
							t.Errorf("%dx%d hides the selected row without saying so:\n%s", width, height, out)
						}
					}
					if !strings.Contains(out, " "+m.modeName()+" ") {
						t.Errorf("%dx%d lost the %s mode:\n%s", width, height, m.modeName(), out)
					}
				}
			}
		})
	}
}

func TestTUIShortTerminalBlocksUnseenInput(t *testing.T) {
	for name, tc := range map[string]struct {
		open []string
		seen []string
		keys []string
	}{
		"form":   {[]string{"a", "z", "q", "z"}, []string{"zqz"}, []string{"x"}},
		"ask":    {[]string{"c", "esc"}, []string{"Keep running", "Stop: cancel"}, []string{"down", "enter"}},
		"items":  {[]string{"j"}, []string{"▌"}, []string{"space", "u"}},
		"search": {[]string{"S"}, []string{"hit-skill"}, []string{"enter"}},
	} {
		t.Run(name, func(t *testing.T) {
			blocked, open := false, false
			for height := 6; height <= 24; height++ {
				for _, width := range []int{20, 42, 72, 140} {
					m, f := tuiFixture(t)
					press(m, tc.open...)
					if name == "search" {
						m.search.hits = []skillHit{{ID: "h", Skill: "hit-skill", Source: "o/r"}}
					}
					m.Update(tea.WindowSizeMsg{Width: width, Height: height})
					out := screen(m)
					shown := true
					for _, want := range tc.seen {
						shown = shown && strings.Contains(strings.Join(strings.Fields(strings.ReplaceAll(out, "│", "")), " "), want)
					}
					if width >= 42 && shown == m.cramped() {
						t.Fatalf("%dx%d shown=%v cramped=%v:\n%s", width, height, shown, m.cramped(), out)
					}
					if !m.cramped() {
						open = true
						continue
					}
					blocked = true
					jobs, mode := len(f.started), m.mode
					press(m, tc.keys...)
					m.Update(tea.PasteMsg{Content: "pasted"})
					m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
					if len(f.started) != jobs || m.mode != mode || len(m.marked) != 0 || strings.Contains(screen(m), "zqzx") || strings.Contains(screen(m), "pasted") {
						t.Fatalf("%dx%d acted on input nobody could see:\n%s", width, height, screen(m))
					}
					m.Update(tea.WindowSizeMsg{Width: width, Height: height})
					press(m, "esc")
					if name != "items" && m.mode == mode {
						t.Fatalf("%dx%d esc did not leave %s", width, height, name)
					}
				}
			}
			if !blocked || !open {
				t.Fatalf("blocked=%v open=%v, want both", blocked, open)
			}
		})
	}
}

func TestTUIShortTerminalKeepsNavigation(t *testing.T) {
	m, _ := tuiFixture(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 7})
	if !m.cramped() {
		t.Fatalf("items should not fit in seven rows:\n%s", screen(m))
	}
	press(m, "?")
	if !m.showHelp {
		t.Fatal("? did not open help")
	}
	press(m, "esc", "2")
	if m.tab != tabStatus {
		t.Fatal("2 did not open Status")
	}
	press(m, "1", ":", "q")
	if m.mode != modeCmd || m.line.Value() != "q" {
		t.Fatalf("the command line is visible but ignored typing: mode %v value %q", m.mode, m.line.Value())
	}
}

func TestTUIShortTerminalFormErrorHidesField(t *testing.T) {
	m, _ := tuiFixture(t)
	press(m, "a", "o", "/", "r")
	m.Update(huh.NextField())
	press(m, "!", "z", "q", "z")
	m.formState.form.GetFocusedField().Blur()
	m.formState.form.GetFocusedField().Focus()
	if len(m.formState.form.Errors()) == 0 {
		t.Fatalf("expected a validation error:\n%s", screen(m))
	}
	for width := 30; width <= 90; width++ {
		for height := 6; height <= 20; height++ {
			m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			out := screen(m)
			if !m.cramped() && !strings.Contains(out, "zqz") {
				t.Fatalf("%dx%d hides the field but accepts typing:\n%s", width, height, out)
			}
			if !strings.Contains(out, "lowercase") {
				t.Fatalf("%dx%d hides the error:\n%s", width, height, out)
			}
		}
	}
}

func TestTUILongFormErrorKeepsFormEditable(t *testing.T) {
	m, _ := tuiFixture(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	press(m, "a")
	m.Update(tea.PasteMsg{Content: "https://example.com/" + strings.Repeat("x", 1000)})
	m.formState.form.GetFocusedField().Blur()
	m.formState.form.GetFocusedField().Focus()
	if len(m.formState.form.Errors()) == 0 || m.cramped() {
		t.Fatalf("errors %v cramped %v:\n%s", m.formState.form.Errors(), m.cramped(), screen(m))
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 15})
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	press(m, "o", "k")
	if out := screen(m); !strings.Contains(out, "> ok") {
		t.Fatalf("the field is hidden or ignored the edit:\n%s", out)
	}
}

func TestTUITinyTerminalIgnoresHiddenCommand(t *testing.T) {
	m, _ := tuiFixture(t)
	press(m, ":")
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	press(m, "s")
	m.Update(tea.PasteMsg{Content: "sync"})
	if m.line.Value() != "" {
		t.Fatalf("typed %q into a hidden command line", m.line.Value())
	}
	press(m, "esc")
	if m.mode != modeBrowse {
		t.Fatal("esc did not leave the command line")
	}
}
