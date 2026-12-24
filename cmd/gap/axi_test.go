package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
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
	axiRun.format, axiRun.full, axiRun.flags = formatJSON, false, ""
	t.Cleanup(func() {
		axiRun.format, axiRun.full, axiRun.flags, axiRun.args, axiRun.issues, axiRun.data, axiRun.next = "", false, "", nil, nil, nil, nil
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
		{[]string{"status"}, "toon", formatTOON, false, "--format toon"},
		{[]string{"status", "--axi"}, "", formatTOON, false, "--axi"},
		{[]string{"--axi", "status", "--format", "json"}, "", formatJSON, false, "--format json"},
		{[]string{"status", "--format=json", "--full"}, "toon", formatJSON, true, "--format json --full"},
		{[]string{"status", "--format", "human"}, "json", formatHuman, false, "--format human"},
		{[]string{"sync", "--profile", "--", "--format=human"}, "json", formatHuman, false, "--format human"},
		{[]string{"add", "x", "--", "--axi"}, "", formatHuman, false, ""},
		{[]string{"axi"}, "", formatTOON, false, "--axi"},
		{[]string{"--full", "describe", "sync"}, "", formatTOON, true, "--axi --full"},
		{[]string{"describe", "--format", "human"}, "", formatHuman, false, "--format human"},
		{[]string{"axi"}, "json", formatJSON, false, "--format json"},
		{[]string{"help", "axi"}, "", formatHuman, false, ""},
		{[]string{"--axi=true", "--version"}, "", formatTOON, false, "--axi"},
		{[]string{"status", "--axi=false"}, "json", formatJSON, false, "--format json"},
		{[]string{"status", "--axi", "--axi=0"}, "", formatHuman, false, ""},
		{[]string{"status", "--format=json", "--full=true"}, "", formatJSON, true, "--format json --full"},
		{[]string{"status", "--format", "json", "--full=maybe"}, "", formatJSON, false, "--format json"},
		{[]string{"status", "--axi", "--full", "--full=false"}, "", formatTOON, false, "--axi"},
		{[]string{"__complete", "--format", "json", "st"}, "json", formatHuman, false, ""},
		{[]string{"__completeNoDesc", "st"}, "toon", formatHuman, false, ""},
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
	if _, _, _, err := resolveFormat([]string{"status", "--axi=maybe"}, ""); err == nil || !strings.Contains(err.Error(), "--axi") {
		t.Fatalf("human bad bool: %v", err)
	}
	got := stripOutputFlags([]string{"owner/repo", "--axi=true", "-y", "--format", "json", "--format=toon", "--full=false", "--full=maybe", "--", "--axi"})
	if strings.Join(got, " ") != "owner/repo -y -- --axi" {
		t.Fatalf("strip = %v", got)
	}
}

func TestAXIEnvironmentRetryKeepsFormat(t *testing.T) {
	t.Cleanup(func() { axiRun.full, axiRun.flags = false, "" })
	for _, value := range []string{"json", "toon"} {
		t.Run(value, func(t *testing.T) {
			format, full, flags, err := resolveFormat(nil, value)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			runAgent(rootCmd(), nil, format, full, flags, &out)
			want := "gap status --format " + value
			if format == formatJSON {
				var env axiEnvelope
				if err := json.Unmarshal(out.Bytes(), &env); err != nil {
					t.Fatalf("initial output is not JSON: %v\n%s", err, out.String())
				}
				if env.Error == nil || env.Error.RetryCmd != want {
					t.Fatalf("retry = %+v, want %q", env.Error, want)
				}
			} else if !strings.Contains(out.String(), "retry_cmd: "+want+"\n") {
				t.Fatalf("initial output lacks retry %q:\n%s", want, out.String())
			}

			args := strings.Fields(strings.TrimPrefix(want, "gap "))
			retryFormat, retryFull, retryFlags, err := resolveFormat(args, "")
			if err != nil {
				t.Fatal(err)
			}
			out.Reset()
			runAgent(rootCmd(), args, retryFormat, retryFull, retryFlags, &out)
			if retryFormat == formatJSON {
				var env axiEnvelope
				if err := json.Unmarshal(out.Bytes(), &env); err != nil || env.Command != "gap status" {
					t.Fatalf("retry is not structured JSON for gap status: %v\n%s", err, out.String())
				}
			} else if !strings.HasPrefix(out.String(), "command: gap status\n") {
				t.Fatalf("retry is not structured TOON for gap status:\n%s", out.String())
			}

			selectionFixture(t)
			out.Reset()
			runAgent(rootCmd(), []string{"sync"}, format, full, flags, &out)
			want = "gap --format " + value + " sync --only policy --yes"
			if format == formatJSON {
				var env axiEnvelope
				if err := json.Unmarshal(out.Bytes(), &env); err != nil {
					t.Fatalf("sync output is not JSON: %v\n%s", err, out.String())
				}
				if env.Error == nil || env.Error.RetryCmd != want {
					t.Fatalf("sync retry = %+v, want %q", env.Error, want)
				}
			} else if !strings.Contains(out.String(), "retry_cmd: "+want+"\n") {
				t.Fatalf("sync output lacks retry %q:\n%s", want, out.String())
			}

			args = strings.Fields(strings.TrimPrefix(want, "gap "))
			retryFormat, retryFull, retryFlags, err = resolveFormat(args, "")
			if err != nil {
				t.Fatal(err)
			}
			out.Reset()
			runAgent(rootCmd(), args, retryFormat, retryFull, retryFlags, &out)
			if retryFormat == formatJSON {
				var env axiEnvelope
				if err := json.Unmarshal(out.Bytes(), &env); err != nil || env.Command != "gap sync" {
					t.Fatalf("sync retry is not structured JSON: %v\n%s", err, out.String())
				}
			} else if !strings.HasPrefix(out.String(), "command: gap sync\n") {
				t.Fatalf("sync retry is not structured TOON:\n%s", out.String())
			}
		})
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
	if code != 0 || !strings.Contains(text, "packages[1]:\n    - id: util\n      source: user\n      scope: global\n") || !strings.Contains(text, "      hooks: trusted\n      held: false\n      disabled: false\n      config: "+userConfigFile(e.home)+"\n      overrides[0]:") {
		t.Fatalf("list toon (%d):\n%s", code, text)
	}
	write(t, filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md"), "edited\n")
	write(t, filepath.Join(e.home, ".empryo", "config.json"), `{"instructionFiles":["empryo"]}`)
	env, _, code = agentRun(t, rootCmd(), "status", "--format", "json")
	data, _ = json.Marshal(env.Data)
	if code != 1 || env.OK || env.Error == nil || env.Error.Code != codeDrift || env.Error.Mutated || env.Error.RetryCmd != "" || len(env.NextSteps) != 0 || !strings.Contains(string(data), `"drifted_skills":[{"drift":1,"package":"util","skill":"util-skill"}]`) || !strings.Contains(string(data), `"empryo":{"cmd":"settings(action:\"set\", key:\"instructionFiles\", value:'[\"empryo\",\"codex\"]', scope:\"global\")"`) {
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
	if len(axiRun.issues) != 1 || axiRun.issues[0].Code != codeDrift || axiRun.issues[0].RetryCmd != "" || strings.Contains(axiRun.issues[0].Hint, "gap ") {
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
		wrote, err := publishPolicy(adapt(source, false), dest, false, map[string]string{}, filepath.Join(dir, "published.json"), true, dir)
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
	env, _, code := agentRun(t, rootCmd(), "search", "--packages", "memory", "--format", "json")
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
	if err := json.Unmarshal(data, &check); err != nil || code != 0 || len(check.Packages) != 1 || check.Packages[0].ID != "util" || check.Packages[0].New != 1 || len(check.Commits) != 1 || len(env.NextSteps) != 1 || env.NextSteps[0].Cmd != "gap update util --format json" {
		t.Fatalf("check: code %d env %+v data %s", code, env, data)
	}
	env, _, code = agentRun(t, rootCmd(), "update", "nosuch", "--format", "json")
	if code != 1 || env.Error == nil || env.Error.Code != codeNotFound || env.Error.Mutated || env.Error.RetryCmd != "gap list --format json" || env.Error.Hint == "" {
		t.Fatalf("update nosuch: code %d env %+v", code, env)
	}
}

func dataAs(t *testing.T, env axiEnvelope, v any) {
	t.Helper()
	b, err := json.Marshal(env.Data)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
}

func hasStep(env axiEnvelope, cmd string) bool {
	return slices.ContainsFunc(env.NextSteps, func(s nextStep) bool { return s.Cmd == cmd })
}

func TestAXIDashboard(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	_, text, code := agentRun(t, rootCmd(), "axi")
	if code != 0 || !strings.HasPrefix(text, "command: gap axi\nok: true\n") || !strings.Contains(text, "inspect: axi describe doctor find list mcp reindex search source") || !strings.Contains(text, "gap describe <command> --axi,") {
		t.Fatalf("default toon dashboard (%d):\n%s", code, text)
	}
	type dash struct {
		Version, Source, Project string
		Commands                 string
		Harnesses                []dashboardHarness
		Packages                 dashboardPackages
		Unknown                  []string
	}
	env, _, code := agentRun(t, rootCmd(), "axi", "--format", "json")
	var d dash
	dataAs(t, env, &d)
	if code != 0 || !env.OK || d.Version == "" || d.Source == unknownSection || d.Project == unknownSection || d.Unknown != nil || d.Packages.User != 1 || d.Packages.Total != d.Packages.User+d.Packages.Default || d.Packages.Drifted != 0 || !hasStep(env, "gap describe <command> --format json") {
		t.Fatalf("dashboard: code %d env %+v data %+v", code, env, d)
	}
	write(t, filepath.Join(e.home, ".agents", "skills", "util-skill", "SKILL.md"), "edited\n")
	env, _, code = agentRun(t, rootCmd(), "axi", "--format", "json")
	d = dash{}
	dataAs(t, env, &d)
	if code != 1 || env.OK || d.Packages.Drifted != 1 || len(env.NextSteps) != 0 || env.Error == nil || env.Error.Code != codeDrift || env.Error.RetryCmd != "" {
		t.Fatalf("drifted dashboard: code %d env %+v data %+v", code, env, d)
	}
	write(t, userConfigFile(e.home), "[[[ not toml\n")
	env, _, code = agentRun(t, rootCmd(), "axi", "--format", "json")
	var raw map[string]any
	dataAs(t, env, &raw)
	unknown, _ := raw["unknown"].([]any)
	if code != 0 || !env.OK || raw["packages"] != unknownSection || raw["source"] == unknownSection || raw["harnesses"] == unknownSection || len(unknown) != 1 || !strings.HasPrefix(unknown[0].(string), "packages: ") || !hasStep(env, "gap doctor --format json") {
		t.Fatalf("unreadable packages must degrade alone: code %d env %+v", code, env)
	}
}

func TestDescribeCoversEveryCommand(t *testing.T) {
	root := rootCmd()
	env, _, code := agentRun(t, rootCmd(), "describe", "--format", "json")
	var idx describeIndex
	dataAs(t, env, &idx)
	if code != 0 || !env.OK || len(idx.ErrorCodes) != len(errorCodes) || !slices.ContainsFunc(idx.GlobalFlags, func(f flagSpec) bool { return f.Name == "format" }) {
		t.Fatalf("describe index: code %d env %+v", code, env)
	}
	listed := map[string]bool{}
	for _, b := range idx.Commands {
		listed[b.Command] = true
	}
	for _, c := range walkCommands(root) {
		path := c.CommandPath()
		if !listed[path] {
			t.Errorf("gap describe does not list %s", path)
		}
		env, _, code := agentRun(t, rootCmd(), append(append([]string{"describe"}, strings.Fields(commandKey(c))...), "--format", "json")...)
		var spec commandSpec
		dataAs(t, env, &spec)
		if code != 0 || spec.Command != path || spec.Safety == nil {
			t.Errorf("%s: code %d, no safety metadata; add %q to safetyTable", path, code, commandKey(c))
			continue
		}
		s := spec.Safety
		if s.ReadOnly && s.MutatesLock {
			t.Errorf("%s is read only but changes the lock", path)
		}
		if !s.MayPrompt && len(s.NonInteractiveFlags) > 0 {
			t.Errorf("%s never asks but names flags that skip questions", path)
		}
		for _, f := range s.NonInteractiveFlags {
			if c.Flags().Lookup(f) == nil {
				t.Errorf("%s has no flag %q", path, f)
			}
		}
		if c.Runnable() && !c.Hidden && c.Name() != "help" && len(spec.Examples) == 0 {
			t.Errorf("%s has no example", path)
		}
	}
	for key := range safetyTable {
		c, rest, err := root.Find(strings.Fields(key))
		if err != nil || len(rest) > 0 || commandKey(c) != key {
			t.Errorf("safetyTable names %q, which is not a command", key)
		}
	}
}

func TestDescribeSpecs(t *testing.T) {
	spec := func(args ...string) (commandSpec, axiEnvelope, int) {
		env, _, code := agentRun(t, rootCmd(), append(append([]string{"describe"}, args...), "--format", "json")...)
		var s commandSpec
		dataAs(t, env, &s)
		return s, env, code
	}
	sync, _, _ := spec("sync")
	only := slices.IndexFunc(sync.Flags, func(f flagSpec) bool { return f.Name == "only" })
	yes := slices.IndexFunc(sync.Flags, func(f flagSpec) bool { return f.Name == "yes" })
	if only < 0 || sync.Flags[only].ExclusiveWith != "skip" || sync.Flags[only].Type != "stringSlice" || yes < 0 || sync.Flags[yes].Short != "y" || !sync.Safety.MayPrompt || sync.Safety.MutatesLock || sync.Safety.ReadOnly || !slices.Contains(sync.Examples, "gap sync --only policy --format json") {
		t.Fatalf("sync spec: %+v", sync)
	}
	if pin, _, _ := spec("pin"); len(pin.Args) != 1 || pin.Args[0] != (argSpec{Name: "id@ref", Required: true}) || !pin.Safety.MutatesLock || pin.Usage != "gap pin <id>@<ref>" {
		t.Fatalf("pin spec: %+v", pin)
	}
	if add, _, _ := spec("i"); add.Command != "gap add" || !slices.Contains(add.Aliases, "install") || !slices.ContainsFunc(add.Flags, func(f flagSpec) bool { return f.Name == "global" && f.Short == "g" }) {
		t.Fatalf("add by alias: %+v", add)
	}
	if status, _, _ := spec("status"); !status.Safety.ReadOnly || status.Safety.MayPrompt || len(status.Args) != 0 {
		t.Fatalf("status spec: %+v", status)
	}
	if axi, _, _ := spec("axi"); !slices.Equal(axi.Subcommands, []string{"gap axi schema"}) {
		t.Fatalf("axi spec: %+v", axi)
	}
	direct, _, _ := spec("restore")
	env, _, code := agentRun(t, rootCmd(), "axi", "schema", "restore", "--format", "json")
	var alias commandSpec
	dataAs(t, env, &alias)
	if code != 0 || !reflect.DeepEqual(alias, direct) || direct.Args[0] != (argSpec{Name: "id"}) {
		t.Fatalf("axi schema restore = %+v, describe restore = %+v", alias, direct)
	}
	_, env, code = spec("nope")
	if code != 1 || env.Error == nil || env.Error.Code != codeNotFound || env.Error.RetryCmd != "gap describe --format json" || env.Error.Mutated {
		t.Fatalf("unknown command: code %d env %+v", code, env)
	}
	_, text, code := agentRun(t, rootCmd(), "describe", "status")
	if code != 0 || !strings.Contains(text, "  command: gap status\n") || !strings.Contains(text, "    read_only: true\n") {
		t.Fatalf("default toon describe (%d):\n%s", code, text)
	}
}

func TestDescribeHumanFormat(t *testing.T) {
	out, _ := captureStd(t, func() {
		root := rootCmd()
		root.SetArgs([]string{"describe", "status", "--format", "human"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.HasPrefix(out, "data:\n  command: gap status\n") {
		t.Fatalf("human describe:\n%s", out)
	}
}

func TestBareGapPointsAgentsAtAXI(t *testing.T) {
	exitCode = 0
	t.Cleanup(func() { exitCode = 0 })
	out, err := runGap(t)
	if err != nil || exitCode != 2 || !strings.Contains(out, "gap axi") || !strings.Contains(out, "gap describe <command>") {
		t.Fatalf("bare gap without a terminal: exit %d err %v\n%s", exitCode, err, out)
	}
}

func TestAXISkillStub(t *testing.T) {
	text := readString(t, filepath.Join("..", "..", "skills", "gap-axi", "SKILL.md"))
	front, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !strings.HasPrefix(text, "---\n") || !ok {
		t.Fatalf("SKILL.md has no frontmatter:\n%s", text)
	}
	fields := map[string]string{}
	for _, line := range strings.Split(front, "\n") {
		k, v, _ := strings.Cut(line, ": ")
		fields[k] = v
	}
	if fields["name"] != "gap-axi" || fields["user-invocable"] != "false" || fields["description"] == "" || len(fields["description"]) > 1024 {
		t.Fatalf("frontmatter: %v", fields)
	}
	if lines := strings.Count(body, "\n"); lines > 30 {
		t.Fatalf("the stub must stay minimal and point at gap axi and gap describe; it has %d lines", lines)
	}
	root := rootCmd()
	named := regexp.MustCompile("`gap ([a-z][a-z-]*)").FindAllStringSubmatch(body, -1)
	seen := map[string]bool{}
	for _, m := range named {
		seen[m[1]] = true
		if c, rest, err := root.Find([]string{m[1]}); err != nil || c == root || len(rest) > 0 {
			t.Errorf("SKILL.md names gap %s, which is not a command", m[1])
		}
	}
	if !seen["axi"] || !seen["describe"] {
		t.Fatalf("SKILL.md must send agents to gap axi and gap describe:\n%s", body)
	}
}

func TestAXIDoctorRunsHooksAndReportsWrites(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n[hooks]\ndoctor = \"touch \\\"$HOME/doctored\\\"; exit 1\"\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	env, _, code := agentRun(t, rootCmd(), "doctor", "--format", "json")
	if code != 1 || env.Error == nil || !env.Error.Mutated || !e.exists("doctored") {
		t.Fatalf("doctor hook wrote and failed: code %d env %+v", code, env)
	}
	env, _, _ = agentRun(t, rootCmd(), "describe", "doctor", "--format", "json")
	var spec commandSpec
	dataAs(t, env, &spec)
	if spec.Safety == nil || spec.Safety.ReadOnly || !spec.Safety.MayRunHooks {
		t.Fatalf("doctor safety = %+v", spec.Safety)
	}
}

func TestAXIMutatedOnlyAfterCommit(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() { mutatedMark.Store(false) })
	blocked := filepath.Join(dir, "blocked")
	write(t, filepath.Join(blocked, "keep"), "x\n")
	mutatedMark.Store(false)
	if err := writeAtomic(blocked, "text\n"); err == nil || mutatedMark.Load() {
		t.Fatalf("failed rename: err %v mutated %v", err, mutatedMark.Load())
	}
	if err := writeStaged(filepath.Join(dir, "same"), "text\n", func(string) error { return nil }); err != nil || mutatedMark.Load() {
		t.Fatalf("unchanged destination: err %v mutated %v", err, mutatedMark.Load())
	}
	src := filepath.Join(dir, "src", "skill")
	write(t, filepath.Join(src, "SKILL.md"), "---\nname: skill\n---\n")
	rendered, cleanup, err := renderFrom(manifestEntry{ID: "x"}, src, "skill", false)
	if err != nil || mutatedMark.Load() {
		t.Fatalf("scratch render: err %v mutated %v", err, mutatedMark.Load())
	}
	cleanup()
	if exists(rendered) {
		t.Fatal("scratch render left its copy")
	}
	if err := writeAtomic(filepath.Join(dir, "new"), "text\n"); err != nil || !mutatedMark.Load() {
		t.Fatalf("committed write: err %v mutated %v", err, mutatedMark.Load())
	}
}

func TestAXIInvalidFlagsAreValidationErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, args := range [][]string{
		{"sync", "--only", "policy", "--skip", "policy", "--format", "json"},
		{"add", "owner/repo", "-g", "-p", "--format", "json"},
		{"add", "owner/repo", "-g", "--local", "--format", "json"},
		{"status", "--format", "json", "--full=maybe"},
		{"add", "owner/repo", "--full=maybe", "--format", "json"},
	} {
		env, _, code := agentRun(t, rootCmd(), args...)
		if code != 1 || env.Error == nil || env.Error.Code != codeValidation || env.Error.Mutated {
			t.Fatalf("%v: code %d env %+v", args, code, env)
		}
	}
}

func TestAXIRetryPutsFlagsBeforeTerminator(t *testing.T) {
	inAgentMode(t)
	axiRun.flags = "--format json"
	if got := retryCmd("restore", "--", "-h"); got != "gap restore --format json -- -h" {
		t.Fatalf("retry = %q", got)
	}
	noteNext([]string{"gap update -- -h    move it", "gap pin -- '-x@main'    lock it", "commit gap.lock in /repo    then merge"})
	want := []string{"gap update --format json -- -h", "gap pin --format json -- '-x@main'", "commit gap.lock in /repo"}
	for i, step := range axiRun.next {
		if step.Cmd != want[i] {
			t.Fatalf("next step %d = %q, want %q", i, step.Cmd, want[i])
		}
	}
	if got := syncStep(nil, "publish"); got != "gap sync --only policy --yes    publish only the policy; name packages in --only, or pass --yes for every group, to install their locked versions" {
		t.Fatalf("sync step = %q", got)
	}
	if got := syncStep([]string{"a", "b"}, "fetch"); got != "gap sync --only a,b --yes    fetch" {
		t.Fatalf("sync step = %q", got)
	}
	axiRun.args = []string{"sync", "--profile", "crew", "--yes", "--yes=false", "-y=false", "--format", "json", "--", "x"}
	if got := retryWith("--yes"); got != "gap sync --profile crew --yes --yes=false -y=false --format json --yes -- x" {
		t.Fatalf("retry with --yes = %q", got)
	}
	axiRun.args = []string{"sync", "--skip", "--full", "--yes"}
	axiRun.flags = "--format json --full"
	if got := retryWith(); got != "gap --format json sync --skip=--full --yes" {
		t.Fatalf("retry with option-shaped value = %q", got)
	}
	axiRun.args = []string{"sync", "--yes", "--skip", "--format"}
	axiRun.flags = "--format json"
	if got := retryWith(); got != "gap --format json sync --yes --skip=--format" {
		t.Fatalf("retry with format-shaped value = %q", got)
	}
	axiRun.args = []string{"sync", "--format", "json", "--profile", "--only"}
	if got := retryWith("--only", "policy", "--yes"); got != "gap sync --format json --profile=--only --only policy --yes" {
		t.Fatalf("retry with selection-shaped value = %q", got)
	}
	for _, value := range []string{"--format", "--"} {
		axiRun.args = []string{"sync", "--profile", value}
		if got := retryWith("--only", "policy", "--yes"); got != "gap --format json sync --profile="+value+" --only policy --yes" {
			t.Fatalf("retry with profile value %q = %q", value, got)
		}
	}
	axiRun.format, axiRun.flags = formatTOON, "--axi"
	if got := listRetry(); got != "gap list --axi --full" {
		t.Fatalf("toon list retry = %q", got)
	}
	axiRun.format = ""
	if got := syncStep([]string{"a"}, "fetch"); got != "gap sync    fetch" {
		t.Fatalf("human sync step = %q", got)
	}
}

func TestAXIStatusMissingStoreNamesTheGroup(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	lk, err := readLock(userConfigDir(e.home))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(storePath(e.home, "util", lk.Components["util"].Commit)); err != nil {
		t.Fatal(err)
	}
	env, _, _ := agentRun(t, rootCmd(), "status", "--format", "json")
	if !hasStep(env, "gap sync --only util --yes --format json") || hasStep(env, "gap sync --format json") || hasStep(env, "gap sync") {
		t.Fatalf("missing store steps = %+v", env.NextSteps)
	}
}

func TestAXIDisabledPackageIsNotUnknown(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	config, err := withEnabled(readString(t, userConfigFile(e.home)), "util", false)
	if err != nil {
		t.Fatal(err)
	}
	write(t, userConfigFile(e.home), config)
	for _, cmd := range []string{"check", "restore"} {
		env, _, code := agentRun(t, rootCmd(), cmd, "util", "--format", "json")
		if code != 1 || env.Error == nil || env.Error.Code != codeDisabled || !strings.Contains(env.Error.Message, "disabled") || env.Error.RetryCmd != "" || len(env.NextSteps) != 0 || strings.Contains(env.Error.Hint, "gap ") {
			t.Fatalf("%s disabled: code %d env %+v", cmd, code, env)
		}
	}
	env, _, _ := agentRun(t, rootCmd(), "check", "nosuch", "--format", "json")
	if env.Error == nil || env.Error.Code != codeNotFound {
		t.Fatalf("unknown id: %+v", env)
	}
}

func TestAXITOONKeepsCommandsAndDoctorTail(t *testing.T) {
	long := "gap add /" + strings.Repeat("p", 300) + " -y --axi"
	data := &doctorData{Packages: []doctorPackage{}, Harnesses: []doctorHarness{}}
	for i := range 60 {
		data.Output = append(data.Output, packageLine{Package: "util", Line: "line-" + strconv.Itoa(i)})
	}
	env := axiEnvelope{Command: "gap doctor", Data: data, Error: &axiError{Code: codeInteraction, RetryCmd: long}, NextSteps: []nextStep{{Cmd: long, Why: "retry"}}}
	text, err := encodeTOON(env, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(text, long) != 2 || !strings.Contains(text, "line-59") || strings.Contains(text, "line-19\n") || !strings.Contains(text, "output keeps the last 40 of 60 lines") {
		t.Fatalf("toon:\n%s", text)
	}
}

func TestDescribeAddAndCompletion(t *testing.T) {
	spec := func(name string) commandSpec {
		env, _, _ := agentRun(t, rootCmd(), "describe", name, "--format", "json")
		var s commandSpec
		dataAs(t, env, &s)
		return s
	}
	add := spec("add")
	exclusive := map[string]string{}
	for _, f := range add.Flags {
		exclusive[f.Name] = f.ExclusiveWith
	}
	if !slices.Equal(add.Safety.NonInteractiveFlags, []string{"yes", "all"}) || exclusive["global"] != "project local" || exclusive["project"] != "global" || exclusive["local"] != "global" {
		t.Fatalf("add spec: %+v flags %v", add.Safety, exclusive)
	}
	if completion := spec("completion"); !slices.Contains(completion.Examples, "gap completion zsh --format human > _gap") {
		t.Fatalf("completion examples: %v", completion.Examples)
	}
}

func TestHumanCommandOverridesFormat(t *testing.T) {
	t.Setenv("GAP_FORMAT", "json")
	cmd := humanCommand("gap", "man")
	if cmd.Env[len(cmd.Env)-1] != "GAP_FORMAT=human" {
		t.Fatalf("env = %v", cmd.Env)
	}
}

func TestLinkSkillReportsCreatedParent(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() { mutatedMark.Store(false) })
	target := filepath.Join(dir, "store", "skill")
	write(t, filepath.Join(target, "SKILL.md"), "x\n")
	mutatedMark.Store(false)
	if err := linkSkill(target, filepath.Join(dir, "store", "skill")); err != nil || mutatedMark.Load() {
		t.Fatalf("same target: err %v mutated %v", err, mutatedMark.Load())
	}
	link := filepath.Join(dir, "home", ".claude", "skills", "skill")
	if err := linkSkill(target, link); err != nil || !mutatedMark.Load() {
		t.Fatalf("new parent: err %v mutated %v", err, mutatedMark.Load())
	}
}

func assertManualReview(t *testing.T, env axiEnvelope, want string) {
	t.Helper()
	issues := append([]*axiError{env.Error}, env.MoreErrors...)
	if !slices.ContainsFunc(issues, func(e *axiError) bool { return e != nil && e.Code == want }) || len(env.NextSteps) != 0 {
		t.Fatalf("expected %s without next steps: %+v", want, env)
	}
	for _, e := range issues {
		if e == nil || e.RetryCmd != "" || strings.Contains(e.Hint, "gap ") || !strings.Contains(e.Hint, "person") {
			t.Fatalf("expected manual review only: %+v", e)
		}
	}
}

func TestAXIChangedStoreNeedsPerson(t *testing.T) {
	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	write(t, userConfigFile(e.home), "[trust]\nrepos = [\""+e.remote+"\"]\n")
	captureStd(t, func() {
		if err := runAdd(addGlobalArgs(e.remote, "--id", "util")); err != nil {
			t.Fatal(err)
		}
	})
	lk, err := readLock(userConfigDir(e.home))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(storePath(e.home, "util", lk.Components["util"].Commit), "local-edit"), "x\n")
	for _, cmd := range []string{"status", "doctor", "axi"} {
		env, _, _ := agentRun(t, rootCmd(), cmd, "--format", "json")
		assertManualReview(t, env, codeChanged)
		if cmd == "doctor" {
			data, _ := json.Marshal(env.Data)
			if strings.Contains(string(data), "gap sync") {
				t.Fatalf("doctor exposed repair: %s", data)
			}
		}
	}
}

func TestAXICrewNeedsPerson(t *testing.T) {
	selectionFixture(t)
	project, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	write(t, projectConfigFile(project), "profile = \"crew\"\n")
	noPrompt(t)
	for _, args := range [][]string{{"status"}, {"doctor"}, {"axi"}, {"sync"}, {"check", "unknown"}, {"restore", "owned"}} {
		env, _, _ := agentRun(t, rootCmd(), append(args, "--format", "json")...)
		assertManualReview(t, env, codeCrew)
	}
	if exists(filepath.Join(project, "AGENTS.md")) {
		t.Fatal("unconfirmed crew sync wrote AGENTS.md")
	}
}

func TestAXIPinExposesScopedInstallStep(t *testing.T) {
	selectionFixture(t)
	repo, err := sourceRoot()
	if err != nil {
		t.Fatal(err)
	}
	d, err := readDistro(repo)
	if err != nil {
		t.Fatal(err)
	}
	remote := d.Components["owned"].Repo
	write(t, filepath.Join(remote, "new-file"), "new\n")
	commitAll(t, remote)
	env, _, code := agentRun(t, rootCmd(), "pin", "owned@master", "--format", "json")
	if code != 0 || !hasStep(env, "gap sync --only owned --yes --format json") || !slices.ContainsFunc(env.NextSteps, func(s nextStep) bool { return strings.HasPrefix(s.Cmd, "commit gap.lock") }) {
		t.Fatalf("pin: code %d env %+v", code, env)
	}
	env, _, code = agentRun(t, rootCmd(), "pin", "owned@master", "--format", "json")
	if code != 0 || len(env.NextSteps) != 0 {
		t.Fatalf("unchanged pin: code %d env %+v", code, env)
	}
}
