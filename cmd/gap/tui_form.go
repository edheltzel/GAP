package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

const (
	scopeGlobal  = "global"
	scopeProject = "project"
)

func huhTheme(p palette) huh.ThemeFunc {
	return func(isDark bool) *huh.Styles {
		t := huh.ThemeBase(isDark)
		t.Focused.Base = t.Focused.Base.BorderForeground(p.Accent)
		t.Focused.Card = t.Focused.Base
		t.Focused.Title = t.Focused.Title.Foreground(p.Accent).Bold(true)
		t.Focused.Description = t.Focused.Description.Foreground(p.Dim)
		t.Focused.ErrorIndicator = t.Focused.ErrorIndicator.Foreground(p.Bad)
		t.Focused.ErrorMessage = t.Focused.ErrorMessage.Foreground(p.Bad)
		t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(p.OK)
		t.Focused.Option = t.Focused.Option.Foreground(p.Text)
		t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(p.OK)
		t.Focused.UnselectedOption = t.Focused.UnselectedOption.Foreground(p.Text)
		t.Focused.FocusedButton = t.Focused.FocusedButton.Foreground(p.OnAcc).Background(p.Accent)
		t.Focused.Next = t.Focused.FocusedButton
		t.Focused.BlurredButton = t.Focused.BlurredButton.Foreground(p.Text).Background(p.Border)
		t.Focused.TextInput.Cursor = t.Focused.TextInput.Cursor.Foreground(p.OK)
		t.Focused.TextInput.Placeholder = t.Focused.TextInput.Placeholder.Foreground(p.Dim)
		t.Focused.TextInput.Prompt = t.Focused.TextInput.Prompt.Foreground(p.Accent)
		t.Blurred = t.Focused
		t.Blurred.Base = t.Focused.Base.BorderStyle(lipgloss.HiddenBorder())
		t.Blurred.Card = t.Blurred.Base
		t.Group.Title = t.Focused.Title
		t.Group.Description = t.Focused.Description
		return t
	}
}

type formState struct {
	title  string
	form   *huh.Form
	submit func() tea.Cmd
}

// project is the folder the TUI was opened in, or "" when it is home or unknown.
func (m *tuiModel) here() string {
	if m.projectRoot == "" || filepath.Clean(m.projectRoot) == filepath.Clean(m.home) {
		return ""
	}
	return m.projectRoot
}

func (m *tuiModel) scopeOptions(project string) []huh.Option[string] {
	opts := []huh.Option[string]{huh.NewOption("Everywhere    "+m.short(userConfigFile(m.home)), scopeGlobal)}
	if project != "" {
		opts = append(opts, huh.NewOption("This project  "+filepath.Join(filepath.Base(project), ".gap", "gap.toml"), scopeProject))
	}
	return opts
}

func (m *tuiModel) short(p string) string {
	if root := m.here(); root != "" {
		if rel, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join(filepath.Base(root), rel)
		}
	}
	if rel, err := filepath.Rel(m.home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.Join("~", rel)
	}
	return p
}

func (m *tuiModel) openForm(title string, submit func() tea.Cmd, fields ...huh.Field) tea.Cmd {
	f := huh.NewForm(huh.NewGroup(fields...)).
		WithShowHelp(true).
		WithTheme(huhTheme(m.st.pal))
	m.formState = &formState{title: title, form: f, submit: submit}
	m.mode = modeForm
	m.sizeForm()
	return f.Init()
}

// sizeForm fits the form inside the pane under its title, so the focused field stays on screen.
func (m *tuiModel) sizeForm() {
	if m.formState == nil {
		return
	}
	m.formState.form = m.formState.form.WithWidth(max(min(m.width-6, 90), 20)).WithHeight(max(m.bodyHeight()-4, 3))
}

func (m *tuiModel) formUpdate(msg tea.Msg) tea.Cmd {
	fs := m.formState
	if k, ok := msg.(tea.KeyPressMsg); ok && key.Matches(k, m.keys.Back) {
		m.formState, m.mode, m.note = nil, modeBrowse, "Nothing changed."
		return nil
	}
	model, cmd := fs.form.Update(msg)
	if f, ok := model.(*huh.Form); ok {
		fs.form = f
	}
	switch fs.form.State {
	case huh.StateCompleted:
		m.formState, m.mode = nil, modeBrowse
		return tea.Batch(cmd, fs.submit())
	case huh.StateAborted:
		m.formState, m.mode, m.note = nil, modeBrowse, "Nothing changed."
		return nil
	}
	return cmd
}

func (m *tuiModel) formView() string {
	fs := m.formState
	head := m.st.title.Render(" "+fs.title+" ") + "  " + m.st.faint.Render("esc cancels")
	return m.st.pane.Width(m.width).Height(m.bodyHeight()).Render(head + "\n\n" + fs.form.View())
}

// addForm asks for a repo and where it goes, then hands the terminal to gap add so its trust prompt works.
func (m *tuiModel) addForm(project string) tea.Cmd {
	var spec, id string
	scope := scopeGlobal
	if project != "" && m.tab == tabProjects {
		scope = scopeProject
	}
	fields := []huh.Field{
		huh.NewInput().Title("Repo").Description("owner/repo, owner/repo@skill, owner/repo#ref, or a git URL").
			Placeholder("pbakaus/agent-reviews").Value(&spec).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return errors.New("enter a repo")
				}
				_, err := parseSkillSource(strings.TrimSpace(s), cmp.Or(project, m.home))
				return err
			}),
		huh.NewInput().Title("ID").Description("Leave empty to use the repo name.").Value(&id).
			Validate(func(s string) error {
				if s != "" && !validID(s) {
					return errors.New("lowercase letters, digits, dot, dash, or underscore")
				}
				return nil
			}),
	}
	if project != "" {
		fields = append(fields, huh.NewSelect[string]().Title("Install for").Options(m.scopeOptions(project)...).Value(&scope))
	}
	return m.openForm("Add a package", func() tea.Cmd {
		args := []string{"add", strings.TrimSpace(spec), "--global"}
		if id != "" {
			args = append(args, "--id", id)
		}
		dir := ""
		if scope == scopeProject {
			args[2], dir = "--project", project
		}
		return m.handOverIn(dir, args...)
	}, fields...)
}

// editForm edits one item's settings in the global or this project's gap.toml.
func (m *tuiModel) editForm(r itemRow) tea.Cmd {
	project := m.here()
	scope := scopeGlobal
	if project != "" && (r.Scope == "project" || r.Off != r.OffGlobal) {
		scope = scopeProject
	}
	onIn := func(scope string) string {
		off := r.OffGlobal
		if scope == scopeProject {
			off = r.Off
		}
		if off {
			return "off"
		}
		return "on"
	}
	enabled, hold, ref, hue := "", r.Held, r.Ref, r.Color
	fields := []huh.Field{}
	if project != "" {
		fields = append(fields, huh.NewSelect[string]().Title("Save to").
			Description("Enabled, hold, and color can differ per project.").
			Options(m.scopeOptions(project)...).Value(&scope))
	}
	fields = append(fields,
		huh.NewSelect[string]().Title("Enabled").Description(enabledNow(onIn, project != "")).
			Options(huh.NewOption("Keep as it is", ""), huh.NewOption("On", "on"), huh.NewOption("Off", "off")).Value(&enabled),
		huh.NewConfirm().Title("Hold updates").Description("gap update skips it unless you name it.").Affirmative("Hold").Negative("Follow").Value(&hold))
	if r.user() {
		fields = append(fields, huh.NewInput().Title("Version").Description("A branch, tag, or commit, the same everywhere. A new one runs gap update now and is kept only if the locked version moves.").Value(&ref).
			Validate(func(s string) error {
				if strings.ContainsAny(strings.TrimSpace(s), " @") {
					return errors.New("enter a branch, tag, or commit")
				}
				return nil
			}))
	}
	fields = append(fields,
		huh.NewInput().Title("Color").Description("#RRGGBB, or empty for the palette color.").Placeholder("#B392D7").Value(&hue).
			Validate(func(s string) error {
				if s != "" && !validColor(s) {
					return errors.New("use #RRGGBB")
				}
				return nil
			}),
	)
	return m.openForm("Edit "+r.ID, func() tea.Cmd {
		path := userConfigFile(m.home)
		if scope == scopeProject {
			path = projectConfigFile(project)
		}
		var set []configField
		if enabled != "" && enabled != onIn(scope) {
			set = append(set, configField{"enabled", enabled == "on"})
		}
		if hold != r.Held {
			set = append(set, configField{"pin", hold})
		}
		if hue = strings.ToUpper(hue); hue != strings.ToUpper(r.Color) {
			var v any
			if hue != "" {
				v = hue
			}
			set = append(set, configField{"color", v})
		}
		if ref = strings.TrimSpace(ref); ref == "" {
			ref = r.Ref
		}
		if err := saveItem(m.home, path, scope == scopeProject, project, r.ID, set); err != nil {
			m.note = err.Error()
			return nil
		}
		if r.user() && ref != r.Ref {
			return m.moveVersion(r.ID, r.Ref, ref)
		}
		m.note = "Nothing changed."
		if len(set) > 0 {
			m.note = "Saved to " + m.short(path) + ". s syncs it."
		}
		return m.reload()
	}, fields...)
}

func (m *tuiModel) moveVersion(id, old, ref string) tea.Cmd {
	return m.handOverThen("", []string{"update", "--tui-from-ref=" + old, "--tui-to-ref=" + ref, "--", id}, func(error) string { return m.restoreVersion(id, old, ref) })
}

func (m *tuiModel) restoreVersion(id, old, ref string) string {
	lk, err := readLock(userConfigDir(m.home))
	b, e := os.ReadFile(userConfigFile(m.home))
	cc, ok, ce := readComponentConfig(string(b), id)
	if err != nil || e != nil || ce != nil || !ok {
		return id + ": cannot verify the configured and locked refs. Refresh before retrying."
	}
	locked := lk.Components[id].Ref
	if cc.Ref == ref && locked == ref {
		return id + " now follows " + ref + "."
	}
	if cc.Ref != old || locked != "" && locked != old {
		return fmt.Sprintf("%s: configured ref %s, locked ref %s. Refresh before retrying.", id, cc.Ref, cmp.Or(locked, "unpinned"))
	}
	return id + " stays on " + old + ": the locked version did not move to " + ref + "."
}

func updateSelectedRef(id, old, ref string) error {
	if !validID(id) || old == "" || ref == "" {
		return errors.New("a version edit needs one package and both refs")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := userConfigFile(home)
	text, err := readOptional(path)
	if err != nil {
		return err
	}
	cc, ok, err := readComponentConfig(text, id)
	if err != nil {
		return err
	}
	if !ok || cc.Repo == "" || cc.Ref != old {
		return errors.New("the selected package ref has changed; refresh the TUI")
	}
	return updateUtilitiesAtRef(id, old, ref)
}

func refConflict(path string) error {
	return fmt.Errorf("%s changed during the ref save; left the newer contents untouched", path)
}

type refSnapshot struct {
	path         string
	info         os.FileInfo
	data         []byte
	modeRepaired bool
}

func openRefSnapshot(path string) (refSnapshot, *os.File, error) {
	info, err := os.Lstat(path)
	s := refSnapshot{path: path, info: info}
	if os.IsNotExist(err) {
		return s, nil, nil
	}
	if err != nil {
		return s, nil, err
	}
	if !info.Mode().IsRegular() {
		return s, nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return s, nil, err
	}
	if err = s.readFrom(f); err != nil {
		f.Close()
		return s, nil, err
	}
	return s, f, nil
}

func (s *refSnapshot) readFrom(f *os.File) error {
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	if s.info == nil || !sameEntryMetadata(s.info, opened) {
		return refConflict(s.path)
	}
	s.data, err = io.ReadAll(io.NewSectionReader(f, 0, math.MaxInt64))
	return err
}

func readRefSnapshot(path string) (refSnapshot, error) {
	s, f, err := openRefSnapshot(path)
	if f != nil {
		f.Close()
	}
	return s, err
}

func (s refSnapshot) unchanged() error {
	live, err := os.Lstat(s.path)
	if os.IsNotExist(err) && s.info == nil {
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if s.info == nil || live == nil || !s.sameLive(live) {
		return refConflict(s.path)
	}
	if _, ok := statPrint(live); !ok && live.Mode().IsRegular() {
		b, err := readRegular(s.path)
		if err != nil {
			return err
		}
		if !bytes.Equal(s.data, b) {
			return refConflict(s.path)
		}
	}
	return nil
}

func (s refSnapshot) sameLive(live os.FileInfo) bool {
	if s.modeRepaired {
		return os.SameFile(s.info, live) && s.info.Mode() == live.Mode() && s.info.Size() == live.Size() && s.info.ModTime().Equal(live.ModTime())
	}
	return sameEntryMetadata(s.info, live)
}

func readRefFile(path string) ([]byte, error) {
	s, err := readRefSnapshot(path)
	if err != nil {
		return nil, err
	}
	return s.data, s.unchanged()
}

func compareRefFile(path string, expected []byte) (*refSnapshot, error) {
	s, err := readRefSnapshot(path)
	if err == nil && ((s.data == nil) != (expected == nil) || !bytes.Equal(s.data, expected)) {
		err = refConflict(path)
	}
	return &s, err
}

func writeRefFile(path string, expected []byte, replacement string, sigs <-chan os.Signal, validate func() error) error {
	return writeStaged(path, replacement, func(tmp string) error {
		f, err := os.OpenFile(tmp, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		return commitRefFile(f, path, expected, sigs, validate)
	})
}

func (s *refSnapshot) matchStageMode(f *os.File) error {
	if s.info == nil {
		return nil
	}
	stage, err := os.Lstat(f.Name())
	if err != nil {
		return err
	}
	if !stage.Mode().IsRegular() {
		return refConflict(f.Name())
	}
	mode := s.info.Mode().Perm()
	if stage.Mode().Perm() == mode {
		return nil
	}
	if err := f.Chmod(mode); err != nil {
		return err
	}
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(stage, opened) || opened.Mode().Perm() != mode {
		return refConflict(f.Name())
	}
	repaired, err := os.Lstat(s.path)
	if err != nil {
		return err
	}
	if !os.SameFile(s.info, repaired) || repaired.Mode().Perm() != mode {
		return refConflict(s.path)
	}
	s.info = repaired
	s.modeRepaired = true
	return nil
}

func commitRefFile(stage *os.File, path string, expected []byte, sigs <-chan os.Signal, validate func() error) error {
	s, err := compareRefFile(path, expected)
	if err != nil {
		return err
	}
	if validate != nil {
		if err := validate(); err != nil {
			return err
		}
	}
	if err := s.matchStageMode(stage); err != nil {
		return err
	}
	if err := s.unchanged(); err != nil {
		return err
	}
	select {
	case <-sigs:
		activeProgress.stop()
		return errors.New("interrupted before saving the locked ref")
	default:
		return os.Rename(stage.Name(), path)
	}
}

func saveSelectedPin(home, id, repo, old, ref string, prev, pin lockEntryM1, beforeLock func() error) error {
	var sigs chan os.Signal
	if ref != "" {
		sigs = make(chan os.Signal, 1)
		signal.Notify(sigs, terminationSignals...)
		defer signal.Stop(sigs)
	}
	lockPath := filepath.Join(userConfigDir(home), "gap.lock")
	lock, held, e := openRefSnapshot(lockPath)
	if e != nil {
		return e
	}
	if held != nil {
		defer held.Close()
	}
	if e := lock.unchanged(); e != nil {
		return e
	}
	originalLock := lock.data
	lk := lockFile{Components: map[string]lockEntryM1{}}
	if originalLock != nil {
		if lk, e = parseLockBytes(originalLock); e != nil {
			return e
		}
	}
	if lk.Components[id] != prev {
		return fmt.Errorf("%s: the locked version changed during the update", id)
	}
	lk.Components[id] = pin
	lockText := writeLockTOML(lk.Components)
	if ref == "" {
		return writeRefFile(lockPath, originalLock, lockText, nil, nil)
	}
	path := userConfigFile(home)
	originalConfig, e := readRefFile(path)
	if e != nil {
		return e
	}
	text := string(originalConfig)
	cc, ok, e := readComponentConfig(text, id)
	if e != nil || !ok || cc.Ref != old {
		return errors.New("the configured ref changed before the pin was ready")
	}
	if cc.Repo != repo {
		return errors.New("the package source changed before the pin was ready")
	}
	next, e := withKey(text, id, "ref", tomlString(ref))
	if e != nil {
		return e
	}
	j := refSave{ID: id, Ref: ref, Config: originalConfig, Previous: prev}
	if err := j.prepare(home, next, lockText); err != nil {
		return err
	}
	dir := refSavePath(home)
	configStage, e := os.OpenFile(filepath.Join(dir, "gap.toml"), os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if e != nil {
		return errors.Join(e, finishRefSave(dir))
	}
	defer configStage.Close()
	if e = commitRefFile(configStage, path, originalConfig, sigs, nil); e != nil {
		return errors.Join(e, finishRefSave(dir))
	}
	markMutated()
	if beforeLock != nil {
		e = beforeLock()
	}
	if e == nil {
		lockStage, err := os.OpenFile(filepath.Join(dir, "gap.lock"), os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			e = err
		} else {
			defer lockStage.Close()
			e = commitRefFile(lockStage, lockPath, originalLock, sigs, func() error {
				cfg, err := compareRefFile(path, []byte(next))
				if err != nil {
					return err
				}
				return cfg.unchanged()
			})
		}
	}
	if e != nil {
		return errors.Join(e, j.abort(home, held))
	}
	if err := finishRefSave(dir); err != nil {
		return err
	}
	select {
	case <-sigs:
		activeProgress.stop()
		return errors.New("interrupted after saving the configured and locked refs")
	default:
		return nil
	}
}

// enabledNow says where the item is on or off today, for every scope the form can save to.
func enabledNow(onIn func(string) string, project bool) string {
	if !project {
		return "Now " + onIn(scopeGlobal) + "."
	}
	return "Now " + onIn(scopeGlobal) + " everywhere, " + onIn(scopeProject) + " in this project."
}

func saveItem(home, path string, project bool, root, id string, set []configField) error {
	if len(set) == 0 {
		return nil
	}
	release, err := lockLocalMutation(home)
	if err != nil {
		return err
	}
	defer release()
	if project {
		if err := ensureProjectConfig(root); err != nil {
			return err
		}
	}
	return setComponentFields(path, id, set)
}

func ensureProjectConfig(root string) error {
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		return fmt.Errorf("project folder %s no longer exists; f forgets it", root)
	}
	path := projectConfigFile(root)
	if _, err := os.Stat(path); err == nil || !os.IsNotExist(err) {
		return err
	}
	text, err := initialProjectConfig(root, "project")
	if err != nil {
		return err
	}
	if err := writeAtomic(path, text); err != nil {
		return err
	}
	noteProject(root)
	return nil
}

// editorForm picks which gap.toml to open, then opens it in $VISUAL or $EDITOR.
func (m *tuiModel) editorForm(project string) tea.Cmd {
	if project == "" {
		return m.openEditor(userConfigFile(m.home), "")
	}
	scope := scopeGlobal
	if m.tab == tabProjects {
		scope = scopeProject
	}
	return m.openForm("Open in editor", func() tea.Cmd {
		if scope == scopeProject {
			return m.openEditor(projectConfigFile(project), project)
		}
		return m.openEditor(userConfigFile(m.home), "")
	}, huh.NewSelect[string]().Title("File").Options(m.scopeOptions(project)...).Value(&scope))
}

func (m *tuiModel) openEditor(path, project string) tea.Cmd {
	release, err := lockLocalMutation(m.home)
	if err != nil {
		m.note = err.Error()
		return nil
	}
	if project != "" {
		if err := ensureProjectConfig(project); err != nil {
			release()
			m.note = err.Error()
			return nil
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		release()
		m.note = err.Error()
		return nil
	}
	editor := strings.Fields(cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi"))
	cmd := exec.Command(editor[0], append(editor[1:], path)...)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { release(); return handedBackMsg{err: err, edited: path} })
}
