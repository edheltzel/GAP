package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func agentRun(t *testing.T, root *cobra.Command, args ...string) (axiEnvelope, string, int) {
	t.Helper()
	format, full, flags, err := resolveFormat(args, "")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := runAgent(root, args, format, full, flags, &out)
	var env axiEnvelope
	if format == formatJSON {
		if err := json.Unmarshal(out.Bytes(), &env); err != nil {
			t.Fatalf("not one JSON envelope: %v\n%s", err, out.String())
		}
		if env.ExitCode != code {
			t.Fatalf("envelope exit %d, process exit %d", env.ExitCode, code)
		}
	}
	return env, out.String(), code
}

func inAgentMode(t *testing.T) {
	t.Helper()
	axiRun.format = formatJSON
	t.Cleanup(func() {
		axiRun.format, axiRun.flags, axiRun.args, axiRun.issues, axiRun.data, axiRun.next = "", "", nil, nil, nil, nil
	})
}

func noPrompt(t *testing.T) {
	t.Helper()
	oldReady, oldLine := termReady, confirmLine
	termReady = func() bool { return true }
	confirmLine = func() string {
		t.Fatal("agent mode read an answer from stdin")
		return ""
	}
	t.Cleanup(func() { termReady, confirmLine = oldReady, oldLine })
}

func TestFormatResolve(t *testing.T) {
	cases := []struct {
		args   []string
		env    string
		format outputFormat
		full   bool
		flags  string
	}{
		{nil, "", formatHuman, false, ""},
		{[]string{"status"}, "toon", formatTOON, false, ""},
		{[]string{"status", "--axi"}, "", formatTOON, false, "--axi"},
		{[]string{"--axi", "status", "--format", "json"}, "", formatJSON, false, "--format json"},
		{[]string{"status", "--format=json", "--full"}, "toon", formatJSON, true, "--format json"},
		{[]string{"status", "--format", "human"}, "json", formatHuman, false, "--format human"},
		{[]string{"add", "x", "--", "--axi"}, "", formatHuman, false, ""},
	}
	for _, c := range cases {
		format, full, flags, err := resolveFormat(c.args, c.env)
		if err != nil || format != c.format || full != c.full || flags != c.flags {
			t.Errorf("%v env=%q: got %q %v %q %v", c.args, c.env, format, full, flags, err)
		}
	}
	if _, _, _, err := resolveFormat([]string{"--format", "yaml"}, ""); err == nil || !strings.Contains(err.Error(), "--format") {
		t.Fatalf("bad flag: %v", err)
	}
	if _, _, _, err := resolveFormat(nil, "xml"); err == nil || !strings.Contains(err.Error(), "GAP_FORMAT") {
		t.Fatalf("bad env: %v", err)
	}
	got := stripOutputFlags([]string{"owner/repo", "--axi", "-y", "--format", "json", "--format=toon", "--full", "--", "--axi"})
	if strings.Join(got, " ") != "owner/repo -y -- --axi" {
		t.Fatalf("strip = %v", got)
	}
}

func TestFormatTOONEncoding(t *testing.T) {
	type row struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
		On    bool   `json:"on"`
	}
	type nested struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}
	v := struct {
		Name   string   `json:"name"`
		Quoted []string `json:"quoted"`
		Rows   []row    `json:"rows"`
		Mixed  []any    `json:"mixed"`
		Inner  nested   `json:"inner"`
		Empty  []string `json:"empty"`
	}{
		Name:   "gap status",
		Quoted: []string{"", "a,b", "true", "0042", "-x", "line\nbreak", "plain"},
		Rows:   []row{{"echo", 2, true}, {"has: colon", 0, false}},
		Mixed:  []any{"one", map[string]any{"k": "v", "n": 1}},
		Inner:  nested{Name: "x", Tags: []string{"a", "b"}},
		Empty:  []string{},
	}
	got, err := encodeTOON(v, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `name: gap status
quoted[7]: "","a,b","true","0042","-x","line\nbreak",plain
rows[2]{id,count,on}:
  echo,2,true
  "has: colon",0,false
mixed[2]:
  - one
  - k: v
    n: 1
inner:
  name: x
  tags[2]: a,b
empty[0]:
`
	if got != want {
		t.Fatalf("toon:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatTOONTruncation(t *testing.T) {
	rows := make([]int, 60)
	lines := make([]string, 45)
	for i := range lines {
		lines[i] = "line " + strings.Repeat("x", i)
	}
	v := map[string]any{"long": strings.Repeat("y", 300), "rows": rows, "output": lines}
	cut, err := encodeTOON(v, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rows[50]:", "output[40]:", "truncated: ", "--full", strings.Repeat("y", 200) + "…"} {
		if !strings.Contains(cut, want) {
			t.Fatalf("cut output lacks %q:\n%s", want, cut)
		}
	}
	if strings.Contains(cut, "line \n") || !strings.Contains(cut, lines[44]) {
		t.Fatalf("output must keep the last lines:\n%s", cut)
	}
	full, err := encodeTOON(v, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(full, "truncated") || !strings.Contains(full, "rows[60]:") || !strings.Contains(full, "output[45]:") || !strings.Contains(full, strings.Repeat("y", 300)) {
		t.Fatalf("--full must keep everything:\n%s", full)
	}
}

func TestAXIStatusListAndDrift(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	env, _, code := agentRun(t, rootCmd(), "status", "--format", "json")
	data, _ := json.Marshal(env.Data)
	if code != 0 || !env.OK || env.Error != nil || env.Output != nil || !strings.Contains(string(data), `"id":"util"`) || !strings.Contains(string(data), `"store":"ok"`) {
		t.Fatalf("status: code %d env %+v data %s", code, env, data)
	}
	_, text, code := agentRun(t, rootCmd(), "list", "--axi")
	if code != 0 || !strings.Contains(text, "packages[1]{id,source,scope,repo,ref,commit,hooks,held,disabled}:\n    util,user,global,") || !strings.Contains(text, ",trusted,false,false\n") {
		t.Fatalf("list toon (%d):\n%s", code, text)
	}
	write(t, filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md"), "edited\n")
	env, _, code = agentRun(t, rootCmd(), "status", "--format", "json")
	data, _ = json.Marshal(env.Data)
	if code != 1 || env.OK || env.Error == nil || env.Error.Code != codeDrift || env.Error.Mutated || env.Error.RetryCmd != "gap restore util --format json" || !strings.Contains(string(data), `"drifted_skills":[{"drift":1,"package":"util","skill":"util-skill"}]`) {
		t.Fatalf("drift: code %d env %+v data %s", code, env, data)
	}
	if readString(t, filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md")) != "edited\n" {
		t.Fatal("status changed the drifted skill")
	}
}

func TestAXIAddNeverPrompts(t *testing.T) {
	e := newUtilityEnv(t, hookManifest)
	noPrompt(t)
	args := []string{"add", e.remote, "--id", "util", "-g", "-a", "claude-code", "--copy", "--format", "json"}
	env, _, code := agentRun(t, rootCmd(), args...)
	if code != 1 || env.Error == nil || env.Error.Code != codeInteraction || env.Error.Mutated || !strings.HasSuffix(env.Error.RetryCmd, " --format json -y") {
		t.Fatalf("add without -y: code %d env %+v", code, env)
	}
	if b, err := os.ReadFile(userConfigFile(e.home)); err == nil && strings.Contains(string(b), "util") {
		t.Fatalf("interaction error must leave the config alone:\n%s", b)
	}
	env, _, code = agentRun(t, rootCmd(), append(args, "-y")...)
	if code != 1 || env.Error == nil || env.Error.Code != codeUntrusted || !env.Error.Mutated || env.Error.RetryCmd != commandLine(append(args, "-y")) || !strings.Contains(env.Error.Hint, "[trust] repos") {
		t.Fatalf("untrusted hook: code %d env %+v", code, env)
	}
	if e.exists("installed") {
		t.Fatal("agent mode ran an untrusted install hook")
	}
}

func TestAXIRemoveUntrustedHookNeverPrompts(t *testing.T) {
	e := newUtilityEnv(t, hookManifest)
	e.tty, e.answers = true, []string{"y"}
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	noPrompt(t)
	env, _, code := agentRun(t, rootCmd(), "remove", "util", "--format", "json")
	if code != 1 || env.Error == nil || env.Error.Code != codeUntrusted || env.Error.Mutated || len(env.MoreErrors) != 0 || env.Error.RetryCmd != "gap remove util --format json" || !strings.Contains(env.Error.Message, "nothing removed") || !strings.Contains(env.Error.Hint, "[trust] repos") {
		t.Fatalf("remove: code %d env %+v", code, env)
	}
	if e.exists("uninstalled") || !e.exists(".agents/skills/util-skill/SKILL.md") {
		t.Fatal("agent mode ran an untrusted uninstall hook or removed the package")
	}
}

func TestAXISyncDriftNeedsPerson(t *testing.T) {
	home, store := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	write(t, filepath.Join(store, "skills", "global", "core", "do-todo", "SKILL.md"), "pinned\n")
	entry := manifestEntry{ID: "tools", Source: "owner/tools", Skills: []string{"do-todo"}, Path: store}
	if !installSkills(home, []manifestEntry{entry}) {
		t.Fatal("install failed")
	}
	edited := filepath.Join(home, ".agents", "skills", "do-todo", "SKILL.md")
	write(t, edited, "my edit\n")
	noPrompt(t)
	inAgentMode(t)
	axiRun.args, axiRun.flags = []string{"sync", "--format", "json"}, "--format json"
	var ok bool
	var err error
	captureStd(t, func() { ok, err = checkDrift(home, []manifestEntry{entry}) })
	if err != nil || ok || readString(t, edited) != "my edit\n" {
		t.Fatalf("drift in agent mode: ok %v err %v, file %q", ok, err, readString(t, edited))
	}
	if len(axiRun.issues) != 1 || axiRun.issues[0].Code != codeInteraction || axiRun.issues[0].RetryCmd != "gap restore tools --format json" || !strings.Contains(axiRun.issues[0].Hint, "gap sync --format json") {
		t.Fatalf("issues = %+v", axiRun.issues)
	}
}

func TestAXIForeignPolicyNeverPrompts(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "foreign.md")
	write(t, dest, "mine\n")
	noPrompt(t)
	inAgentMode(t)
	axiRun.args = []string{"sync", "--format", "json"}
	_, stderr := captureStd(t, func() {
		wrote, err := publishPolicy(source, dest, false, map[string]string{}, filepath.Join(dir, "published.json"), true, dir)
		if err != nil || wrote {
			t.Fatalf("agent mode must refuse: wrote %v err %v", wrote, err)
		}
	})
	if readString(t, dest) != "mine\n" || !strings.Contains(stderr, "Refusing to replace foreign file") {
		t.Fatalf("refusal changed the file or said nothing: %q", stderr)
	}
	if len(axiRun.issues) != 1 || axiRun.issues[0].Code != codeInteraction || axiRun.issues[0].RetryCmd != "gap sync --format json" || !strings.Contains(axiRun.issues[0].Message, dest) {
		t.Fatalf("issues = %+v", axiRun.issues)
	}
}

func TestAXIStdinAndStdoutAreIsolated(t *testing.T) {
	root := rootCmd()
	var stdin string
	root.AddCommand(&cobra.Command{Use: "probe", RunE: func(*cobra.Command, []string) error {
		stdin = os.Stdin.Name()
		os.Stdout.WriteString("\x1b[1mfirst\x1b[0m\n\nsecond  \n")
		return nil
	}})
	oldIn, oldOut := os.Stdin, os.Stdout
	env, _, code := agentRun(t, root, "probe", "--format", "json")
	if os.Stdin != oldIn || os.Stdout != oldOut {
		t.Fatal("runAgent must restore stdin and stdout")
	}
	if stdin != os.DevNull {
		t.Fatalf("stdin during an agent run = %q", stdin)
	}
	if code != 0 || !env.OK || strings.Join(env.Output, "|") != "first|second" {
		t.Fatalf("env = %+v", env)
	}
}

func TestAXIValidationErrors(t *testing.T) {
	for _, args := range [][]string{
		{"status", "extra", "--format", "json"},
		{"status", "--nope", "--format", "json"},
		{"remove", "--format", "json"},
		{"add", "--format", "json"},
	} {
		env, _, code := agentRun(t, rootCmd(), args...)
		if code != 1 || env.Error == nil || env.Error.Code != codeValidation || env.Error.Mutated || len(env.Output) != 0 {
			t.Fatalf("%v: code %d env %+v", args, code, env)
		}
	}
	env, _, code := agentRun(t, rootCmd(), "--format", "json")
	if code != 2 || env.Error == nil || env.Error.Code != codeValidation || env.Error.RetryCmd != "gap status --format json" {
		t.Fatalf("bare gap: code %d env %+v", code, env)
	}
	env, _, code = agentRun(t, rootCmd(), "tui", "--format", "json")
	if code != 2 || env.Error == nil || env.Error.Code != codeInteraction {
		t.Fatalf("tui: code %d env %+v", code, env)
	}
}

func TestAXISearchAndSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	env, _, code := agentRun(t, rootCmd(), "search", "memory", "--format", "json")
	data, _ := json.Marshal(env.Data)
	if code != 0 || !strings.Contains(string(data), `"id":"recall"`) {
		t.Fatalf("search: code %d data %s", code, data)
	}
	env, _, code = agentRun(t, rootCmd(), "search", "no-such-utility", "--format", "json")
	if code != 1 || env.Error == nil || env.Error.Code != codeNotFound || env.Error.RetryCmd != "gap search --format json" {
		t.Fatalf("no match: code %d env %+v", code, env)
	}
	root, err := sourceRoot()
	if err != nil {
		t.Fatal(err)
	}
	_, text, code := agentRun(t, rootCmd(), "source", "--axi")
	if code != 0 || text != "command: gap source\nok: true\nexit_code: 0\ndata:\n  path: "+root+"\n" {
		t.Fatalf("source (%d):\n%s", code, text)
	}
}

func TestAXINotFoundKeepsHumanText(t *testing.T) {
	err := notFoundf("package %s is not in gap.toml", "nope")
	if err.Error() != "package nope is not in gap.toml" {
		t.Fatalf("human text changed: %q", err)
	}
	inAgentMode(t)
	axiRun.running = true
	if got := classifyError(err); got.Code != codeNotFound {
		t.Fatalf("code = %s", got.Code)
	}
}

func TestAXIDoctorAndCheck(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ndoctor = \"echo doctor-ok\"\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	env, _, code := agentRun(t, rootCmd(), "doctor", "--format", "json")
	var doctor doctorData
	data, _ := json.Marshal(env.Data)
	if err := json.Unmarshal(data, &doctor); err != nil || code != 0 || len(doctor.Packages) != 1 || doctor.Packages[0] != (doctorPackage{ID: "util", Status: "ok", Detail: "echo doctor-ok"}) || len(doctor.Output) != 1 || doctor.Output[0].Line != "doctor-ok" || len(doctor.Harnesses) == 0 {
		t.Fatalf("doctor: code %d env %+v data %s", code, env, data)
	}
	write(t, filepath.Join(e.remote, "later.txt"), "later\n")
	commitAll(t, e.remote)
	env, _, code = agentRun(t, rootCmd(), "check", "util", "--format", "json")
	var check checkData
	data, _ = json.Marshal(env.Data)
	if err := json.Unmarshal(data, &check); err != nil || code != 0 || len(check.Packages) != 1 || check.Packages[0].ID != "util" || check.Packages[0].New != 1 || len(check.Commits) != 1 || len(env.NextSteps) != 1 || env.NextSteps[0].Cmd != "gap update util" {
		t.Fatalf("check: code %d env %+v data %s", code, env, data)
	}
}
