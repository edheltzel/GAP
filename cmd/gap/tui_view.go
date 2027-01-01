package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *tuiModel) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "gap"
	if m.mode == modeConfirm && len(m.confirmIDs) > 0 && m.pendingExec == nil && m.confirmOut != nil {
		v.WindowTitle = m.confirmOut.title(m.confirmFrame)
	}
	return v
}

func (m *tuiModel) chromeRows() int {
	if m.running() || m.mode == modeSummary {
		return 2
	}
	return 4
}

func (m *tuiModel) bodyHeight() int {
	room := m.height - m.headHeight() - m.chromeRows()
	if m.lockText() != "" || m.mode == modeConfirm {
		return max(room, 1)
	}
	return max(room, min(6, m.bodyRoom(m.headHeight())))
}

func (m *tuiModel) bodyRoom(head int) int {
	foot := 2
	if !m.running() && m.mode != modeSummary {
		foot++
	}
	return max(m.height-head-foot, 1)
}

func (m *tuiModel) clipBody(head, body string) string {
	return lipgloss.NewStyle().MaxHeight(m.bodyRoom(lipgloss.Height(head))).Render(body)
}

func (m *tuiModel) tooSmall() bool { return m.width < 5 || m.height < 6 }

// cramped reports that the row or field the keys act on does not fit on screen.
func (m *tuiModel) cramped() bool {
	if m.showHelp {
		return false
	}
	switch m.mode {
	case modeForm:
		return !m.formShown()
	case modeSearch:
		return m.bodyHeight() < 5
	case modeAsk:
		return len(m.wrapLines(m.askLines())) > m.bodyHeight()-2
	case modeBrowse, modeFilter, modeCmd:
		return m.tab == tabItems && m.bodyHeight() < 4 || m.tab == tabProjects && m.bodyHeight() < 3
	}
	return false
}

func (m *tuiModel) bannerOn() bool { return m.height >= 18 && m.width >= 60 }

func (m *tuiModel) retainedLock() *retainedMutation {
	if r, ok := m.runner.(*execRunner); ok {
		return &r.locks
	}
	return nil
}

func (m *tuiModel) lockText() string {
	if m.lockWarn != nil {
		return m.lockWarn()
	}
	return m.retainedLock().warning()
}

func (m *tuiModel) lockWarnRows() int {
	room := m.height - m.chromeRows() - 1
	cap := 2
	if m.width < 40 {
		cap = 4
	}
	return max(min(room, cap), 1)
}

func (m *tuiModel) lockWarning() string {
	text := m.lockText()
	if text == "" {
		return ""
	}
	width := max(m.width, 1)
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	cap := m.lockWarnRows()
	if m.mode == modeConfirm && m.width >= 24 {
		cap = min(cap, 2)
	}
	keep := "Quit and reopen gap"
	if len(lines) > cap {
		head := max(cap-1, 0)
		tail := lines[len(lines)-1]
		if !strings.Contains(tail, keep) {
			tail = keep
		}
		lines = append(lines[:head], tail)
		last := len(lines) - 1
		if ansi.StringWidth(lines[last]) > width {
			lines[last] = ansi.Truncate(lines[last], max(width-1, 1), "\u2026")
		}
	}
	for i, line := range lines {
		lines[i] = m.st.bad.Render(line)
	}
	return strings.Join(lines, "\n")
}

func (m *tuiModel) headHeight() int {
	if rendered := m.lockWarning(); rendered != "" {
		return lipgloss.Height(rendered)
	}
	if m.bannerOn() {
		return bannerRows
	}
	return 1
}

func (m *tuiModel) runListWidth() int {
	if m.stacked() {
		return m.width
	}
	w := 24
	for _, j := range m.jobs {
		w = max(w, lipgloss.Width(j.title())+24)
	}
	return min(w, max(m.width/2, 24))
}

func (j jobView) title() string {
	if j.name != "" {
		return j.name
	}
	return j.label
}

func (m *tuiModel) stacked() bool { return m.width < 70 }

func (m *tuiModel) listWidth() int {
	if m.stacked() {
		return m.width
	}
	return min(m.width*3/5, 84)
}

func (m *tuiModel) running() bool { return m.mode == modeRun || m.mode == modeAsk }

func (m *tuiModel) refreshPane() {
	m.sizePaneHeight()
	switch {
	case m.running() || m.mode == modeSummary:
		if m.stacked() {
			m.vp.SetWidth(max(m.width-4, 1))
		} else {
			w := m.runListWidth()
			if m.mode == modeSummary {
				w = m.listWidth()
			}
			m.vp.SetWidth(max(m.width-w-4, 1))
		}
		if m.jobSel < len(m.jobs) {
			j := m.jobs[m.jobSel]
			lines := j.lines
			if len(lines) == 0 {
				lines = []string{m.st.faint.Render(m.emptyOutput(j))}
			}
			m.vp.SetContentLines(lines)
			if m.running() {
				m.vp.GotoBottom()
			}
		}
	case m.mode == modeDetail:
		m.vp.SetWidth(max(m.width-4, 1))
		m.vp.SetContentLines(m.wrapLines(m.detailLines()))
	case m.tab == tabStatus:
		m.vp.SetWidth(max(m.width-4, 1))
		m.vp.SetContentLines(strings.Split(m.status, "\n"))
	}
}

func (m *tuiModel) emptyOutput(j jobView) string {
	switch {
	case j.state == jobPending && m.mode == modeSummary:
		return "Not run."
	case j.state == jobPending:
		return "Waiting to run."
	case j.state == jobRunning:
		return "No output yet."
	}
	return "No output."
}

func (m *tuiModel) stepTitle(inner int, lead string, j jobView, suffix string) string {
	return fitLabel(inner, lead, m.st.selected.Render(j.label), suffix)
}

func fitLabel(inner int, lead, label, suffix string) string {
	inner = max(inner, 1)
	room := inner - ansi.StringWidth(lead) - ansi.StringWidth(suffix)
	if room < 1 {
		return ansi.Truncate(lead+suffix, inner, "\u2026")
	}
	return lead + ansi.Truncate(label, room, "\u2026") + suffix
}

func (m *tuiModel) header() string {
	if warning := m.lockWarning(); warning != "" {
		return warning
	}
	name := m.st.title.Render(" gap ")
	title := name + " " + m.st.faint.Render("packages and projects")
	stat := fmt.Sprintf("%d items  %d marked  %d projects", len(m.items), len(m.marked), len(m.projects))
	if m.bannerOn() {
		art := banner(m.st.banner, m.st.faint.Render("global agent policy"), m.frame)
		if pad := m.width - lipgloss.Width(art) - lipgloss.Width(stat); pad >= 1 {
			return lipgloss.JoinHorizontal(lipgloss.Top, art, strings.Repeat(" ", pad), m.st.faint.Render(stat))
		}
		return art
	}
	for _, t := range []string{title, name} {
		if pad := m.width - lipgloss.Width(t) - lipgloss.Width(stat); pad >= 1 {
			return t + strings.Repeat(" ", pad) + m.st.faint.Render(stat)
		}
	}
	return ansi.Truncate(title, m.width, "\u2026")
}

func (m *tuiModel) panes(list, detail func() string) string {
	if m.stacked() {
		return list()
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, list(), detail())
}

func (m *tuiModel) runHeader() string {
	if warning := m.lockWarning(); warning != "" {
		return warning
	}
	tagline := m.st.faint.Render("global agent policy")
	title := m.st.title.Render(" gap ") + " " + tagline
	if m.bannerOn() {
		title = banner(m.st.banner, tagline, m.frame)
	}
	stat := m.st.faint.Render(fmt.Sprintf("%d/%d  %s", m.finished(), len(m.jobs), clock(m.now.Sub(m.start))))
	pad := max(m.width-lipgloss.Width(title)-lipgloss.Width(stat), 1)
	return lipgloss.JoinHorizontal(lipgloss.Top, title, strings.Repeat(" ", pad), stat)
}

func clock(d time.Duration) string {
	d = max(d.Round(time.Second), 0)
	return fmt.Sprintf("%02d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func (m *tuiModel) sizePaneHeight() {
	height := m.bodyHeight() - 3
	switch {
	case m.running() || m.mode == modeSummary:
		if m.stacked() {
			height = max(height-1, 1)
		}
	case m.mode == modeDetail || m.tab == tabStatus:
		height++
	default:
		return
	}
	height = max(height, 1)
	if m.vp.Height() != height {
		m.vp.SetHeight(height)
	}
}

func (m *tuiModel) render() string {
	m.sizePaneHeight()
	m.sizeHelp()
	m.help.SetWidth(max(m.width-1, 1))
	fit := func(s string) string { return ansi.Truncate(s, m.width, "\u2026") }
	if m.tooSmall() {
		m.confirmFrame = confirmFrame{epoch: m.confirmEpoch}
		return fit("Resize terminal")
	}
	if m.running() || m.mode == modeSummary {
		body := m.summaryView()
		switch m.mode {
		case modeRun:
			body = m.runView()
		case modeAsk:
			body = m.askView()
		}
		if m.cramped() {
			body = fit("Resize terminal")
		}
		foot := m.help.ShortHelpView(m.helpKeys())
		if m.chord != "" {
			foot = m.chordNote() + "  " + foot
		} else if m.note != "" {
			foot = m.note + "  " + foot
		}
		header := m.runHeader()
		return lipgloss.JoinVertical(lipgloss.Left, header, m.clipBody(header, body), m.meter(m.width), fit(m.modePill()+" "+foot))
	}
	var tabs []string
	for i, name := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		if i == m.tab {
			tabs = append(tabs, m.st.tabOn.Render(label))
		} else {
			tabs = append(tabs, m.st.tabOff.Render(label))
		}
	}
	header := m.header()
	var body string
	switch m.mode {
	case modeForm:
		body = m.formView()
	case modeSearch:
		body = m.searchView()
	case modeConfirm:
		body = m.confirmView(max(m.height-lipgloss.Height(header)-m.chromeRows(), 1))
	case modeRun:
		body = m.runView()
	case modeAsk:
		body = m.askView()
	case modeSummary:
		body = m.summaryView()
	case modeDetail:
		body = m.st.pane.Width(m.width).Height(m.bodyHeight()).Render(m.vp.View())
	default:
		switch m.tab {
		case tabItems:
			body = m.panes(m.itemList, m.itemDetail)
		case tabStatus:
			body = m.statusView()
		case tabProjects:
			body = m.panes(m.projectList, m.projectDetail)
		}
	}
	if m.showHelp {
		body = m.helpView()
	}
	if m.cramped() {
		body = fit("Resize terminal")
	}
	note := " " + m.note
	if err := errors.Join(m.loadErr, m.projErr); err != nil && m.note == "" {
		note = " " + m.st.bad.Render(firstLine(err.Error()))
	}
	if m.chord != "" {
		note = " " + m.chordNote()
	}
	if m.mode == modeForm {
		if errs := m.formState.form.Errors(); len(errs) > 0 {
			note = " " + m.st.bad.Render(firstLine(errs[0].Error()))
		}
	}
	if m.mode == modeFilter || m.mode == modeCmd {
		note = " " + m.line.View() + "  " + m.st.faint.Render(m.lineHint())
	} else if m.note == "" && m.chord == "" && m.mode == modeBrowse && m.tab != tabStatus && m.filter[m.tab] != "" {
		note = " " + m.st.accent.Render("/"+m.filter[m.tab]) + m.st.faint.Render(fmt.Sprintf("  %d of %d shown  / edit  esc clear", m.count(m.tab), m.total(m.tab)))
	}
	foot := " " + m.help.ShortHelpView(m.helpKeys())
	if m.mode == modeConfirm {
		switch {
		case m.confirmFrame.shown > 0 && m.confirmFrame.shown < m.confirmFrame.total:
			foot = "j/k Enter Esc"
			if m.width < len(foot) {
				foot = "j/k ↵ Esc"
			}
		case m.width < 24:
			foot = "Enter Esc"
			if m.width < len(foot) {
				foot = "↵ Esc"
			}
		}
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, fit(" "+strings.Join(tabs, "   ")), m.clipBody(header, body), fit(m.modePill()+note), fit(foot))
}

func (m *tuiModel) chordNote() string {
	return m.st.accent.Render(m.chord) + m.st.faint.Render("  "+m.chordHint())
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func (m *tuiModel) helpKeys() []key.Binding {
	k := m.keys
	if m.showHelp {
		return []key.Binding{key.NewBinding(key.WithKeys("?"), key.WithHelp("?/esc", "close")), key.NewBinding(key.WithKeys("j"), key.WithHelp("j/k ctrl+d/u", "scroll"))}
	}
	switch m.mode {
	case modeFilter:
		return []key.Binding{key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "keep")), key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))}
	case modeCmd:
		return []key.Binding{key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "complete")), key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "run")), key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))}
	case modeSearch:
		return []key.Binding{key.NewBinding(key.WithKeys("up"), key.WithHelp("\u2191/\u2193", "pick")), key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "install")), key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close"))}
	case modeForm:
		return []key.Binding{key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab/enter", "next")), k.Back}
	case modeConfirm:
		return []key.Binding{k.Confirm, k.Back}
	case modeRun:
		return []key.Binding{k.Up, k.Down, k.Follow, key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "stop"))}
	case modeAsk:
		return []key.Binding{k.Up, k.Confirm, k.Back}
	case modeSummary:
		return []key.Binding{k.Up, k.Down, key.NewBinding(key.WithKeys("pgup", "pgdown"), key.WithHelp("pgup/pgdn", "output")), key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "close"))}
	case modeDetail:
		return []key.Binding{k.Help, k.Up, k.Down, k.Top, k.Bottom, k.Back}
	}
	if m.sideOn() {
		return []key.Binding{k.Help, k.Quit, key.NewBinding(key.WithKeys("j"), key.WithHelp("j/k", "scroll")), k.Top, k.Bottom, key.NewBinding(key.WithKeys("h"), key.WithHelp("h/esc", "back to list"))}
	}
	switch m.tab {
	case tabItems:
		return []key.Binding{k.Help, k.Quit, k.Up, k.Down, k.Open, k.Filter, k.Cmd, k.Update, k.Sync, k.Mark}
	case tabProjects:
		return []key.Binding{k.Help, k.Quit, k.Up, k.Down, k.Open, k.Filter, k.Cmd, k.Add, k.Sync, k.Tab}
	}
	return []key.Binding{k.Help, k.Quit, k.Up, k.Down, k.Cmd, k.Sync, k.Refresh, k.Tab}
}

func (m *tuiModel) helpGroups() [][]key.Binding {
	k := m.keys
	b := func(help, desc string) key.Binding {
		return key.NewBinding(key.WithKeys(help), key.WithHelp(help, desc))
	}
	nav := []key.Binding{k.Up, k.Down, k.Top, k.Bottom, b("ctrl+d/u", "half page"), b("ctrl+f/b", "full page")}
	if m.mode == modeDetail {
		general := []key.Binding{b("esc/enter/q", "back"), k.Help}
		if m.tab == tabProjects {
			general = append(general, k.Copy)
		}
		return [][]key.Binding{append(nav, b("pgup/pgdn", "page")), general}
	}
	if m.tab != tabStatus {
		nav = append(nav, b("H/M/L", "screen top/mid/bottom"))
	}
	views := []key.Binding{k.Tab, b("gt/gT", "next/previous view")}
	if m.tab != tabStatus {
		views = append(views, k.Open, b("l/h", "focus details/list"))
	}
	general := []key.Binding{k.Cmd, k.Find, k.Editor, k.Sync, k.Refresh, k.Help, k.Quit}
	if m.tab != tabStatus {
		views = append(views, k.Filter, b("esc", "clear filter"))
	}
	switch m.tab {
	case tabItems:
		return [][]key.Binding{nav, views, {k.Add, k.Edit, k.Mark, k.Delete, k.Disable}, {k.Update, k.UpdateAll, k.Check, k.CheckAll}, general}
	case tabProjects:
		return [][]key.Binding{nav, views, {k.Add, b("e", "open its gap.toml"), k.Forget, k.Copy}, general}
	}
	return [][]key.Binding{nav, views, general}
}

func (m *tuiModel) helpBody(width int) string {
	var blocks []string
	for _, g := range m.helpGroups() {
		kw := 0
		for _, k := range g {
			kw = max(kw, lipgloss.Width(k.Help().Key))
		}
		kw = min(kw, max(width/3, 1))
		dw := max(width-kw-2, 1)
		var rows []string
		for _, k := range g {
			h := k.Help()
			keyCol := lipgloss.NewStyle().Width(kw).Render(lipgloss.Wrap(h.Key, kw, ""))
			desc := lipgloss.NewStyle().MaxWidth(dw).Render(lipgloss.Wrap(h.Desc, dw, ""))
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, m.st.accent.Render(keyCol), "  ", m.st.faint.Render(desc)))
		}
		blocks = append(blocks, strings.Join(rows, "\n"))
	}
	var lines []string
	var row []string
	used := 0
	for _, blk := range blocks {
		w := lipgloss.Width(blk) + 4
		if len(row) > 0 && used+w > width {
			lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Top, row...))
			row, used = nil, 0
		}
		if used+w > width {
			row = append(row, blk)
		} else {
			row = append(row, lipgloss.NewStyle().PaddingRight(4).Render(blk))
		}
		used += w
	}
	if len(row) > 0 {
		lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Top, row...))
	}
	return strings.Join(lines, "\n\n")
}

func (m *tuiModel) openHelp() {
	m.showHelp, m.chord = true, ""
	m.helpVP.SetWidth(max(m.width-4, 1))
	m.helpVP.SetContent(m.helpBody(max(m.width-4, 1)))
	m.helpVP.GotoTop()
	m.sizeHelp()
}

func (m *tuiModel) sizeHelp() {
	if !m.showHelp {
		return
	}
	height := max(m.bodyHeight()-4, 1)
	if m.helpVP.Height() == height {
		return
	}
	offset := m.helpVP.YOffset()
	m.helpVP.SetHeight(height)
	m.helpVP.SetYOffset(offset)
}

func (m *tuiModel) helpView() string {
	title := tabNames[m.tab] + " keys"
	if m.mode == modeDetail {
		title = "Detail keys"
	}
	title = m.st.accent.Render(title)
	if m.helpVP.TotalLineCount() > m.helpVP.Height() {
		title += m.st.faint.Render(fmt.Sprintf("  j/k scroll  %d%%", int(m.helpVP.ScrollPercent()*100)))
	}
	return m.st.pane.Width(m.width).Height(m.bodyHeight()).Render(title + "\n\n" + m.helpVP.View())
}

func (m *tuiModel) window(n, sel, h int) (int, int) {
	start := min(max(sel-h/2, 0), max(n-h, 0))
	return start, min(start+h, n)
}

func (m *tuiModel) pointer(on bool) string {
	if on {
		return m.st.selected.Render("\u258c ")
	}
	return "  "
}

func (m *tuiModel) paneOf(w int, lines []string) string {
	return m.paneStyled(m.st.pane, w, lines)
}

func (m *tuiModel) paneStyled(st lipgloss.Style, w int, lines []string) string {
	height := m.bodyHeight()
	if height < 3 || w < 5 {
		return ansi.Truncate("Resize terminal", w, "\u2026")
	}
	h := height - 2
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, max(w-4, 1), "\u2026")
	}
	return st.Width(w).Height(height).Render(strings.Join(lines[:min(len(lines), h)], "\n"))
}

func (m *tuiModel) listPane(w int, lines []string) string {
	st := m.st.pane
	if m.mode == modeBrowse && !m.side && !m.stacked() {
		st = m.st.paneOn
	}
	return m.paneStyled(st, w, lines)
}

func (m *tuiModel) sidePane() string {
	w := m.width - m.listWidth()
	if !m.sideOn() {
		return m.paneOf(w, m.sideLines())
	}
	lines := m.sideLines()
	top := min(m.sideTop, len(lines))
	return m.paneStyled(m.st.paneOn, w, lines[top:])
}

func (m *tuiModel) loadingLine(what string) []string {
	return []string{m.spin.View() + " " + m.st.faint.Render(what)}
}

func (m *tuiModel) itemList() string {
	w := m.listWidth()
	if m.loading && len(m.items) == 0 {
		return m.paneOf(w, m.loadingLine("Reading gap.toml, locks, and stores"))
	}
	if len(m.items) == 0 {
		return m.paneOf(w, []string{m.st.faint.Render("Nothing installed. gap add owner/repo adds a package.")})
	}
	rows := m.rows(tabItems)
	if len(rows) == 0 {
		return m.paneOf(w, []string{m.st.faint.Render("Nothing matches /" + m.filter[tabItems] + ". esc clears the filter.")})
	}
	idW := 4
	for _, r := range m.items {
		idW = max(idW, len(r.ID))
	}
	wide := w >= 64
	idW = min(idW, 24)
	if !wide {
		idW = min(idW, max(w-34, 6))
	}
	head := fmt.Sprintf("    %-*s  ", idW, "id")
	if wide {
		head += fmt.Sprintf("%-6s  %-7s  %-8s  ", "source", "scope", "commit")
	} else {
		head += fmt.Sprintf("%-7s  ", "scope")
	}
	lines := []string{m.st.faint.Render(head + "state")}
	start, end := m.listWindow(tabItems)
	for i := start; i < end; i++ {
		r := m.items[rows[i]]
		mark := "  "
		if m.marked[r.ID] {
			mark = m.st.warn.Render("\u25cf ")
		}
		id := fmt.Sprintf("%-*s", idW, ansi.Truncate(r.ID, idW, "\u2026"))
		if r.Disabled {
			id = m.st.faint.Render(id)
		} else {
			id = lipgloss.NewStyle().Foreground(m.groupColor(r.ID)).Render(id)
		}
		cols := fmt.Sprintf("%-7s  ", r.Scope)
		if wide {
			cols = fmt.Sprintf("%-6s  %-7s  %-8s  ", r.Source, r.Scope, r.Commit)
		}
		line := m.pointer(i == m.sel[tabItems]) + mark + id + "  " + cols + m.badges(r)
		lines = append(lines, line)
	}
	return m.listPane(w, lines)
}

func (m *tuiModel) badges(r itemRow) string {
	var parts []string
	switch {
	case r.Disabled:
		parts = append(parts, m.st.faint.Render("disabled"))
	case m.checking:
		parts = append(parts, m.st.faint.Render("checking"))
	case r.Store == storeOK:
		parts = append(parts, m.st.ok.Render("ok"))
	default:
		parts = append(parts, m.st.bad.Render(r.Store))
	}
	if r.Inactive {
		parts = append(parts, m.st.faint.Render("off here"))
	}
	if r.Drift > 0 {
		parts = append(parts, m.st.warn.Render(fmt.Sprintf("drift=%d", r.Drift)))
	}
	if r.New > 0 {
		parts = append(parts, m.st.warn.Render(fmt.Sprintf("new=%d", r.New)))
	}
	if r.Held {
		parts = append(parts, m.st.faint.Render("held"))
	}
	if !r.user() {
		parts = append(parts, m.st.faint.Render("locked"))
	}
	return strings.Join(parts, " ")
}

func (m *tuiModel) detailLines() []string {
	if m.tab == tabProjects {
		return m.projectDetailLines()
	}
	return m.itemDetailLines()
}

func (m *tuiModel) itemDetail() string {
	return m.sidePane()
}

func (m *tuiModel) itemDetailLines() []string {
	r, ok := m.item()
	if !ok {
		return nil
	}
	field := func(k, v string) string { return m.st.faint.Render(fmt.Sprintf("%-7s", k)) + " " + v }
	lines := []string{
		lipgloss.NewStyle().Bold(true).Foreground(m.groupColor(r.ID)).Render(r.ID) + " " + m.badges(r),
		field("repo", r.Repo),
		field("ref", r.Ref),
		field("commit", r.Commit),
		field("source", r.Source+", "+r.Scope),
		field("hooks", r.Hooks),
	}
	if len(r.Skills) > 0 {
		lines = append(lines, "", m.st.faint.Render("skills"))
		for _, s := range r.Skills {
			tone := m.st.ok
			if s[1] != "drift=0" {
				tone = m.st.warn
			}
			lines = append(lines, "  "+s[0]+" "+tone.Render(s[1]))
		}
	}
	lines = append(lines, "")
	if r.user() {
		lines = append(lines, m.st.faint.Render("u updates and installs it. d removes it, or every marked package."))
	} else {
		lines = append(lines, m.st.faint.Render("Default package: it cannot be removed."), m.st.faint.Render("u moves its locked version. x disables or enables it."))
	}
	return lines
}

func (m *tuiModel) statusView() string {
	if m.statusLoading && m.status == "" {
		return m.paneOf(m.width, m.loadingLine("Running gap status"))
	}
	if m.statusErr != nil {
		return m.paneOf(m.width, []string{m.st.bad.Render(m.statusErr.Error())})
	}
	head := m.st.faint.Render("gap status")
	if m.statusLoading {
		head += " " + m.spin.View()
	}
	return m.st.pane.Width(m.width).Height(m.bodyHeight()).Render(head + "\n" + m.vp.View())
}

func (m *tuiModel) shortRoot(root string) string {
	for _, home := range []string{m.home, m.homeReal} {
		if rel, err := filepath.Rel(home, root); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return root
}

func (m *tuiModel) projectBadges(p projectView) string {
	switch {
	case p.Missing:
		return m.st.bad.Render("missing")
	case p.Err != nil:
		return m.st.bad.Render("error")
	case m.projChecking:
		return m.st.faint.Render("checking")
	}
	drift := 0
	for _, it := range p.Items {
		drift += it.Drift
	}
	parts := []string{m.st.faint.Render(p.Profile)}
	if drift > 0 {
		parts = append(parts, m.st.warn.Render(fmt.Sprintf("drift=%d", drift)))
	}
	switch {
	case p.unchecked():
		parts = append(parts, m.st.warn.Render("unchecked"))
	case drift == 0:
		parts = append(parts, m.st.ok.Render("ok"))
	}
	return strings.Join(parts, " ")
}

func (m *tuiModel) projectList() string {
	w := m.listWidth()
	if m.loading && len(m.projects) == 0 {
		return m.paneOf(w, m.loadingLine("Reading "+m.shortRoot(projectsPath(m.home))))
	}
	if len(m.projects) == 0 {
		return m.paneOf(w, []string{m.st.faint.Render("No projects yet. gap init, gap add --project, or gap sync in a repo records it.")})
	}
	rows := m.rows(tabProjects)
	if len(rows) == 0 {
		return m.paneOf(w, []string{m.st.faint.Render("Nothing matches /" + m.filter[tabProjects] + ". esc clears the filter.")})
	}
	var lines []string
	start, end := m.listWindow(tabProjects)
	for i := start; i < end; i++ {
		p := m.projects[rows[i]]
		lines = append(lines, m.pointer(i == m.sel[tabProjects])+m.shortRoot(p.Root)+"  "+m.projectBadges(p))
	}
	return m.listPane(w, lines)
}

func (m *tuiModel) projectDetail() string {
	return m.sidePane()
}

func (m *tuiModel) projectDetailLines() []string {
	p, ok := m.project()
	if !ok {
		return nil
	}
	lines := []string{m.st.selected.Render(m.shortRoot(p.Root)) + " " + m.projectBadges(p)}
	if p.Added != "" {
		lines = append(lines, m.st.faint.Render("added  ")+p.Added)
	}
	switch {
	case m.projChecking && !p.Missing:
		return append(lines, "", m.loadingLine("Checking project-scope skills")[0])
	case p.Missing:
		return append(lines, "", m.st.bad.Render("This folder no longer exists."), m.st.faint.Render("f forgets it."))
	case p.Err != nil:
		hint := firstLine(p.Err.Error())
		var fix *lockRepairError
		if errors.As(p.Err, &fix) {
			if cmd := fix.command(); cmd != "" {
				if strings.ContainsAny(cmd, "\r\n") {
					hint = firstLine(fix.reason)
				}
				return append(lines, "", m.st.bad.Render(hint), m.st.faint.Render("y copies the command."))
			}
		}
		return append(lines, "", m.st.bad.Render(hint))
	}
	lines = append(lines, m.st.faint.Render("profile ")+p.Profile, "")
	if len(p.Items) == 0 {
		lines = append(lines, m.st.faint.Render("No project-scope skills installed here."))
	}
	for _, it := range p.Items {
		lines = append(lines, it.ID)
		if it.Store != storeOK {
			lines = append(lines, "  "+m.st.warn.Render("store "+it.Store+": drift not checked"))
		}
		for _, s := range it.Skills {
			tone := m.st.ok
			if s[1] != "drift=0" {
				tone = m.st.warn
			}
			lines = append(lines, "  "+s[0]+" "+tone.Render(s[1]))
		}
	}
	return append(lines, "", m.st.faint.Render("gap sync inside the repo installs and repairs its copies. f forgets it."))
}

func (m *tuiModel) wrapLines(lines []string) []string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.Split(lipgloss.Wrap(l, max(m.width-4, 1), ""), "\n")...)
	}
	return out
}

func (m *tuiModel) boxed(out []string, height int) string {
	if height < 3 {
		return ansi.Truncate("Resize terminal", m.width, "…")
	}
	if h := height - 2; len(out) > h {
		keep := max(h-2, 0)
		out = append([]string{out[0], m.st.faint.Render("…")}, out[len(out)-keep:]...)[:h]
	}
	box := m.st.pane.Render(strings.Join(out, "\n"))
	return lipgloss.Place(m.width, height, lipgloss.Center, lipgloss.Center, box)
}

func (m *tuiModel) centered(lines []string) string {
	return m.boxed(m.wrapLines(lines), m.bodyHeight())
}

func (m *tuiModel) confirmView(height int) string {
	m.confirmFrame = confirmFrame{epoch: m.confirmEpoch}
	if height < 3 {
		return m.boxed(nil, height)
	}
	var rows []string
	for _, id := range m.confirmIDs {
		for _, row := range m.wrapLines([]string{"  " + id}) {
			if strings.TrimSpace(row) != "" {
				rows = append(rows, row)
			}
		}
	}
	w := max(m.width-4, 1)
	title := m.st.selected.Render(m.confirmTitle)
	hint := m.st.faint.Render("enter confirms, esc goes back")
	head := m.wrapLines([]string{title, ""})
	foot := m.wrapLines(slices.Concat([]string{""}, m.confirmNote, []string{"", hint}))
	room := height - 2 - len(head) - len(foot)
	if room < min(len(rows), 2) {
		head = []string{ansi.Truncate(title, w, "…")}
		foot = nil
		if height >= 4 {
			switch {
			case w < len("enter / esc"):
				hint = m.st.faint.Render("esc")
			case w < 20:
				hint = m.st.faint.Render("enter / esc")
			}
			foot = []string{ansi.Truncate(hint, w, "…")}
		}
		room = height - 2 - len(head) - len(foot)
	}
	if room == 0 && len(rows) > 0 && len(foot) > 0 {
		foot = []string{m.st.faint.Render(ansi.Truncate("Too small to list IDs", w, "\u2026"))}
	}
	shown := len(rows)
	if shown > room {
		shown = max(room-1, 0)
		if room == 1 {
			shown = 1
		}
	}
	top := max(min(m.confirmTop, len(rows)-shown), 0)
	lines := append(head, rows[top:top+shown]...)
	if room > shown && shown < len(rows) {
		note := "Too small to list them; enlarge the terminal."
		if shown > 0 {
			left := len(rows) - shown
			note = fmt.Sprintf("  … and %d more (j/k scrolls)", left)
			if ansi.StringWidth(note) > w {
				note = fmt.Sprintf("j/k: %d more", left)
			}
		}
		lines = append(lines, m.st.faint.Render(ansi.Truncate(note, w, "…")))
	}
	m.confirmTop = top
	m.confirmFrame = confirmFrame{m.confirmEpoch, top, shown, len(rows)}
	return m.boxed(append(lines, foot...), height)
}

func (m *tuiModel) askLines() []string {
	label := "the run"
	for _, j := range m.jobs {
		if j.state == jobRunning {
			label = j.label
		}
	}
	options := []string{"Keep running", "Stop: cancel " + label + " and skip the rest"}
	lines := []string{label + " is still running.", ""}
	for i, o := range options {
		lines = append(lines, m.pointer(i == m.askChoice)+o)
	}
	return append(lines, "", m.st.faint.Render("enter chooses, esc goes back"))
}

func (m *tuiModel) askView() string { return m.centered(m.askLines()) }

func (m *tuiModel) jobMark(j jobView) (string, string) {
	switch j.state {
	case jobRunning:
		return m.spin.View(), m.st.faint.Render(clock(m.now.Sub(j.began)))
	case jobOK:
		return m.st.ok.Render("\u2713"), m.st.faint.Render(clock(j.ended.Sub(j.began)))
	case jobFailed:
		if j.cancelled {
			return m.st.bad.Render("\u2717"), m.st.bad.Render("cancelled")
		}
		return m.st.bad.Render("\u2717"), m.st.bad.Render(fmt.Sprintf("exit %d", j.code))
	}
	return m.st.faint.Render("\u00b7"), ""
}

func (m *tuiModel) jobStyle(j jobView) lipgloss.Style {
	if j.color == nil {
		return lipgloss.NewStyle().Foreground(m.st.pal.Accent)
	}
	return lipgloss.NewStyle().Foreground(j.color)
}

func (m *tuiModel) finished() int {
	n := 0
	for _, j := range m.jobs {
		if j.state == jobOK || j.state == jobFailed {
			n++
		}
	}
	return n
}

func (m *tuiModel) runView() string {
	if m.jobSel >= len(m.jobs) {
		return m.paneOf(m.width, nil)
	}
	cur := m.jobs[m.jobSel]
	title := m.jobStyle(cur).Bold(true).Render(" " + cur.label + " ")
	if m.stacked() {
		mark, note := m.jobMark(cur)
		inner := max(m.width-4, 1)
		head := m.stepTitle(inner, mark+" ", cur, m.st.faint.Render(fmt.Sprintf("  %d/%d ", m.jobSel+1, len(m.jobs)))+note)
		return m.st.pane.Width(m.width).Height(m.bodyHeight()).Render(head + "\n" + m.vp.View())
	}
	w := m.runListWidth()
	var lines []string
	start, end := m.window(len(m.jobs), m.jobSel, m.bodyHeight()-2)
	for i := start; i < end; i++ {
		j := m.jobs[i]
		mark, note := m.jobMark(j)
		line := m.pointer(i == m.jobSel) + mark + " " + m.jobStyle(j).Render(j.title())
		if note != "" {
			line += strings.Repeat(" ", max(w-4-lipgloss.Width(line)-lipgloss.Width(note), 1)) + note
		}
		lines = append(lines, line)
	}
	left := m.paneOf(w, lines)
	right := m.st.pane.Width(m.width - w).Height(m.bodyHeight()).Render(ansi.Truncate(title, max(m.width-w-4, 1), "\u2026") + "\n" + m.vp.View())
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func (m *tuiModel) meter(width int) string {
	pct := 1.0
	if len(m.jobs) > 0 {
		pct = float64(m.finished()) / float64(len(m.jobs))
	}
	cells := max(width-8, 4)
	filled := int(math.Round(float64(cells) * pct))
	hues := lipgloss.Blend1D(max(filled, 1), m.st.pal.Deep, m.st.pal.Accent, m.st.pal.OK)
	var b strings.Builder
	b.WriteString(" ")
	for i := range cells {
		if i < filled {
			b.WriteString(lipgloss.NewStyle().Foreground(hues[i]).Render("\u2501"))
			continue
		}
		b.WriteString(m.st.border.Render("\u2591"))
	}
	b.WriteString(m.st.faint.Render(fmt.Sprintf(" %3.0f%%", pct*100)))
	return b.String()
}

func lastLine(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(ansi.Strip(lines[i])); s != "" {
			return s
		}
	}
	return ""
}

func (m *tuiModel) result(j jobView) string {
	switch {
	case j.state == jobOK:
		return m.st.ok.Render("ok")
	case j.state == jobFailed && j.cancelled:
		return m.st.bad.Render("cancelled")
	case j.state == jobFailed:
		return m.st.bad.Render(fmt.Sprintf("failed (exit %d)", j.code))
	}
	return m.st.faint.Render("not run")
}

func (m *tuiModel) shortResult(j jobView) string {
	if j.state == jobFailed && !j.cancelled {
		return m.st.bad.Render(fmt.Sprintf("exit %d", j.code))
	}
	return m.result(j)
}

func (m *tuiModel) tally() string {
	ok, bad := 0, 0
	for _, j := range m.jobs {
		switch j.state {
		case jobOK:
			ok++
		case jobFailed:
			bad++
		}
	}
	line := fmt.Sprintf("%d ok, %d failed, %d not run.", ok, bad, len(m.jobs)-ok-bad)
	if bad > 0 {
		return m.st.bad.Render(line)
	}
	return line
}

func (m *tuiModel) summaryView() string {
	if m.stacked() {
		inner := max(m.width-4, 1)
		title := ""
		if m.jobSel < len(m.jobs) {
			j := m.jobs[m.jobSel]
			step := m.st.faint.Render(fmt.Sprintf("  %d/%d", m.jobSel+1, len(m.jobs)))
			suffix := " " + m.result(j) + step
			if inner-ansi.StringWidth(suffix) < 4 {
				suffix = " " + m.shortResult(j) + step
			}
			title = m.stepTitle(inner, "", j, suffix)
		}
		return m.st.pane.Width(m.width).Height(m.bodyHeight()).Render(title + "\n" + m.vp.View() + "\n" + ansi.Truncate(m.tally(), inner, "\u2026"))
	}
	w := m.listWidth()
	var lines []string
	start, end := m.window(len(m.jobs), m.jobSel, m.bodyHeight()-4)
	for i := start; i < end; i++ {
		j := m.jobs[i]
		mark, _ := m.jobMark(j)
		lines = append(lines, fitLabel(w-4, m.pointer(i == m.jobSel)+mark+" ", m.jobStyle(j).Render(j.label), "  "+m.result(j)))
	}
	lines = append(lines, "", m.tally())
	title := ""
	if m.jobSel < len(m.jobs) {
		j := m.jobs[m.jobSel]
		title = m.stepTitle(m.width-w-4, "", j, " "+m.result(j))
	}
	right := m.st.pane.Width(m.width - w).Height(m.bodyHeight()).Render(title + "\n" + m.vp.View())
	return lipgloss.JoinHorizontal(lipgloss.Top, m.paneOf(w, lines), right)
}
