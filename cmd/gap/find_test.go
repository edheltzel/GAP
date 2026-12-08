package main

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/fnv"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edheltzel/gap/internal/find"
)

const (
	findTodoSkill   = "---\nname: do-todo\ndescription: Manage the todo list in todo.txt\n---\n# Todo\n\nAdd, finish, and list tasks in the project todo list with tuxedo.\n"
	findReviewSkill = "---\nname: do-review\ndescription: Review a pull request\n---\n# Review\n\nRead the pull request diff and leave a review comment on each problem.\n"
	findExtraSkill  = "---\nname: do-extra\ndescription: Draw an architecture diagram\n---\n# Diagram\n\nDraw boxes and arrows for the architecture.\n"
	findOtherSkill  = "---\nname: do-other\ndescription: Tune page performance\n---\n# Performance\n\nMeasure the slow page and make it faster.\n"
	findNotes       = "# Notes\n\nThe zebra crossing appendix lives only in this extra file.\n"
)

type countingEmbedder struct {
	rev   string
	mu    sync.Mutex
	texts int
}

func (e *countingEmbedder) Revision() string { return e.rev }

func (e *countingEmbedder) Embed(texts []string) ([][]float32, error) {
	e.mu.Lock()
	e.texts += len(texts)
	e.mu.Unlock()
	out := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, 256)
		for _, w := range strings.Fields(strings.ToLower(text)) {
			h := fnv.New32a()
			h.Write([]byte(strings.Trim(w, ".,:#-")))
			v[h.Sum32()%256]++
		}
		out[i] = v
	}
	return out, nil
}

func (e *countingEmbedder) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.texts
}

func useEmbedder(t *testing.T, open func(string) (find.Embedder, string)) {
	t.Helper()
	old := newEmbedder
	newEmbedder = open
	t.Cleanup(func() { newEmbedder = old })
}

func fakeEmbedder(emb find.Embedder) func(string) (find.Embedder, string) {
	return func(string) (find.Embedder, string) { return emb, "" }
}

type fatalTransport struct{ t *testing.T }

func (f fatalTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Fatalf("used the network: %s %s", r.Method, r.URL)
	return nil, nil
}

func noNetwork(t *testing.T) {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = fatalTransport{t}
	t.Cleanup(func() { http.DefaultTransport = old })
}

type findEnv struct {
	home, repo, project string
	emb                 *countingEmbedder
}

func gitProject(t *testing.T, dir string) string {
	t.Helper()
	if _, err := git(dir, "init", "-q", "-b", "master"); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	root, err := invokingProjectRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// newFindEnv is a distro with two packages, tools (do-todo, plus do-extra and do-other for
// toolsExtra to select) and docs (do-review), a git project as the working folder, and a fake embedder.
func newFindEnv(t *testing.T, toolsExtra string) *findEnv {
	t.Helper()
	return newFindEnvWithSkill(t, toolsExtra, findTodoSkill)
}

func newFindEnvWithSkill(t *testing.T, toolsExtra, skill string) *findEnv {
	t.Helper()
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	isolateHarnesses(t)
	tools := filepath.Join(t.TempDir(), "tools")
	write(t, filepath.Join(tools, "skills", "global", "core", "do-todo", "notes.md"), findNotes)
	write(t, filepath.Join(tools, "skills", "do-extra", "SKILL.md"), findExtraSkill)
	write(t, filepath.Join(tools, "skills", "do-other", "SKILL.md"), findOtherSkill)
	toolsCommit, toolsTree := gitFixture(t, tools, skill)
	docs := filepath.Join(t.TempDir(), "docs")
	write(t, filepath.Join(docs, "skills", "do-review", "SKILL.md"), findReviewSkill)
	docsCommit, docsTree := gitFixture(t, docs, "unused\n")
	write(t, filepath.Join(repo, "gap.toml"), "schema = \"2\"\n[components.docs]\nrepo = \""+docs+"\"\nref = \"master\"\nnames = [\"do-review\"]\n[components.tools]\nrepo = \""+tools+"\"\nref = \"master\"\n"+toolsExtra)
	if err := writeLock(repo, lockFile{Components: map[string]lockEntryM1{
		"tools": {Ref: "master", Commit: toolsCommit, Tree: toolsTree},
		"docs":  {Ref: "master", Commit: docsCommit, Tree: docsTree},
	}}); err != nil {
		t.Fatal(err)
	}
	readyEnvReviewDistro(t, repo)
	e := &findEnv{home: home, repo: repo, project: gitProject(t, t.TempDir()), emb: &countingEmbedder{rev: "fake-1"}}
	useEmbedder(t, fakeEmbedder(e.emb))
	return e
}

func (e *findEnv) sync(t *testing.T) {
	t.Helper()
	var code int
	stdout, stderr := captureStd(t, func() { code = run([]string{"sync", "--yes"}) })
	if code != 0 {
		t.Errorf("sync exit %d\n%s%s", code, stdout, stderr)
	}
	if t.Failed() {
		t.FailNow()
	}
}

func (e *findEnv) manifest(t *testing.T) *find.Manifest {
	t.Helper()
	m, err := find.ReadManifest(indexDir(e.home))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// keys maps each package to its segment key in scope.
func (e *findEnv) keys(t *testing.T, scope string) map[string]string {
	t.Helper()
	m := e.manifest(t)
	out := map[string]string{}
	for _, key := range m.Scopes[scope] {
		out[m.Segments[key].Pkg] = key
	}
	return out
}

func (e *findEnv) segmentFiles(t *testing.T) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(indexDir(e.home), "v1", "segments", "*.gob"))
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

func (e *findEnv) build(t *testing.T, d distro, pins map[string]lockEntryM1, emb find.Embedder) indexStats {
	t.Helper()
	stats, err := buildIndex(e.home, e.project, &indexView{d: d, pins: pins}, indexView{d: d, pins: pins}, emb, nil)
	if err != nil {
		t.Fatal(err)
	}
	return stats
}

func (e *findEnv) pins(t *testing.T) (distro, map[string]lockEntryM1) {
	t.Helper()
	d, lk, err := effectivePinsWith(e.repo, e.home, e.project, "", newStoreCache())
	if err != nil {
		t.Fatal(err)
	}
	return d, lk.Components
}

func decodeData[T any](t *testing.T, env axiEnvelope) (T, string) {
	t.Helper()
	var out T
	raw, err := json.Marshal(env.Data)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("data %s: %v", raw, err)
	}
	return out, string(raw)
}

func TestSyncBuildsSearchIndexAndReusesIt(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	m := e.manifest(t)
	home := e.keys(t, find.HomeScope)
	if len(home) != 2 || home["tools"] == "" || home["docs"] == "" {
		t.Fatalf("home scope after sync = %v", m.Scopes)
	}
	for pkg, key := range home {
		info := m.Segments[key]
		if info.Vectors != "fake-1" || info.Chunks == 0 || info.Stale || !find.HasSegment(indexDir(e.home), key) {
			t.Fatalf("segment for %s: %+v", pkg, info)
		}
	}
	if got := e.segmentFiles(t); got != 2 {
		t.Fatalf("segment files = %d, want 2", got)
	}
	embedded := e.emb.count()
	if embedded == 0 {
		t.Fatal("sync did not embed the new segments")
	}

	e.sync(t)
	if got := e.emb.count(); got != embedded {
		t.Fatalf("an unchanged second sync embedded %d more texts", got-embedded)
	}
	if again := e.keys(t, find.HomeScope); !maps.Equal(again, home) {
		t.Fatalf("second sync changed the keys: %v -> %v", home, again)
	}

	env, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json")
	res, raw := decodeData[reindexResult](t, env)
	if code != 0 || !env.OK || res.Rebuilt != 0 || res.Reused != 2 || res.Packages != 2 || res.Vector != find.VectorOn {
		t.Fatalf("reindex after sync: code %d env %+v data %s", code, env, raw)
	}
	if got := e.emb.count(); got != embedded {
		t.Fatalf("reindex embedded %d texts for unchanged packages", got-embedded)
	}
	if _, err := os.Stat(modelsDir(e.home)); !os.IsNotExist(err) {
		t.Fatalf("reindex --no-model created %s: %v", modelsDir(e.home), err)
	}
}

func TestSyncIndexNeverDownloads(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	useEmbedder(t, find.OpenEmbedder)
	noNetwork(t)
	e.sync(t)
	m := e.manifest(t)
	if len(m.Scopes[find.HomeScope]) != 2 {
		t.Fatalf("sync without a model must still build keyword segments: %v", m.Scopes)
	}
	for _, key := range m.Scopes[find.HomeScope] {
		if info := m.Segments[key]; info.Vectors != find.NoVectors {
			t.Fatalf("sync without a model wrote vectors: %+v", info)
		}
	}
	if _, err := os.Stat(modelsDir(e.home)); !os.IsNotExist(err) {
		t.Fatalf("sync touched %s: %v", modelsDir(e.home), err)
	}
}

func TestIndexKeyChangesRebuildOnlyWhatChanged(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	d, pins := e.pins(t)
	if s := e.build(t, d, pins, e.emb); s.Rebuilt != 0 || s.Reused != 2 {
		t.Fatalf("unchanged build: %+v", s)
	}
	base := e.keys(t, find.HomeScope)
	expect := func(step string, s indexStats, changed ...string) {
		t.Helper()
		if s.Rebuilt != len(changed) || s.Reused != 2-len(changed) || s.Packages != 2 {
			t.Fatalf("%s: stats %+v, want %d rebuilt", step, s, len(changed))
		}
		now := e.keys(t, find.HomeScope)
		for _, pkg := range []string{"docs", "tools"} {
			if moved := now[pkg] != base[pkg]; moved != slices.Contains(changed, pkg) {
				t.Fatalf("%s: %s key moved=%v, want changed %v", step, pkg, moved, changed)
			}
		}
		if got := e.segmentFiles(t); got != 2 {
			t.Fatalf("%s: %d segment files after GC, want 2", step, got)
		}
	}
	restore := func(step string, rebuilt int) {
		t.Helper()
		if s := e.build(t, d, pins, e.emb); s.Rebuilt != rebuilt || !maps.Equal(e.keys(t, find.HomeScope), base) {
			t.Fatalf("%s restored: %+v", step, s)
		}
	}

	moved := maps.Clone(pins)
	tools := moved["tools"]
	tools.Tree = strings.Repeat("0", 40)
	moved["tools"] = tools
	expect("lock tree", e.build(t, d, moved, e.emb), "tools")
	restore("lock tree", 1)

	renamed := d
	renamed.Components = maps.Clone(d.Components)
	c := renamed.Components["tools"]
	c.Skills = []string{"do-todo", "do-extra"}
	renamed.Components["tools"] = c
	expect("names", e.build(t, renamed, pins, e.emb), "tools")
	if skills := e.manifest(t).Segments[e.keys(t, find.HomeScope)["tools"]].Skills; !slices.Equal(skills, []string{"do-todo", "do-extra"}) {
		t.Fatalf("renamed segment skills = %v", skills)
	}
	restore("names", 1)

	write(t, findConfig(e.home), "scope = \"all\"\n")
	expect("find.toml scope", e.build(t, d, pins, e.emb), "docs", "tools")
	idx, notes := find.Load(indexDir(e.home), []string{find.HomeScope})
	if len(notes) != 0 || !slices.ContainsFunc(idx.Chunks, func(c find.Chunk) bool { return strings.HasSuffix(c.Path, "do-todo/notes.md") }) {
		t.Fatalf("scope = \"all\" did not index the extra markdown: notes %v", notes)
	}
	if err := os.Remove(findConfig(e.home)); err != nil {
		t.Fatal(err)
	}
	restore("find.toml scope", 2)

	expect("model revision", e.build(t, d, pins, &countingEmbedder{rev: "fake-2"}), "docs", "tools")
	for _, key := range e.keys(t, find.HomeScope) {
		if v := e.manifest(t).Segments[key].Vectors; v != "fake-2" {
			t.Fatalf("new revision segment vectors = %q", v)
		}
	}
	restore("model revision", 2)
	expect("no model", e.build(t, d, pins, nil), "docs", "tools")
	restore("no model", 2)
}

func TestIndexProjectScopesStaySeparate(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\", \"do-extra\", \"do-other\"]\n"+
		"[components.tools.skills.do-extra]\nload = \"project\"\n[components.tools.skills.do-extra.when]\nfiles = [\"a.marker\"]\n"+
		"[components.tools.skills.do-other]\nload = \"project\"\n[components.tools.skills.do-other.when]\nfiles = [\"b.marker\"]\n")
	e.sync(t)
	home := e.keys(t, find.HomeScope)
	if len(home) != 2 {
		t.Fatalf("home scope = %v", home)
	}
	projects := map[string]string{}
	for _, marker := range []string{"a.marker", "b.marker"} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, marker), "\n")
		projects[marker] = gitProject(t, dir)
		env, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json")
		res, raw := decodeData[reindexResult](t, env)
		if code != 0 || res.Rebuilt != 1 || res.Reused != 2 {
			t.Fatalf("reindex in the %s project: code %d data %s", marker, code, raw)
		}
	}
	m := e.manifest(t)
	a, b := m.Scopes[find.ProjectScope(projects["a.marker"])], m.Scopes[find.ProjectScope(projects["b.marker"])]
	if len(a) != 1 || len(b) != 1 || a[0] == b[0] {
		t.Fatalf("project scopes must stay separate: %v", m.Scopes)
	}
	if again := e.keys(t, find.HomeScope); !maps.Equal(again, home) {
		t.Fatalf("a project reindex changed the shared home scope: %v -> %v", home, again)
	}
	skills := func(root string) []string {
		idx, notes := find.Load(indexDir(e.home), []string{find.HomeScope, find.ProjectScope(root)})
		if len(notes) != 0 {
			t.Fatal(notes)
		}
		var names []string
		for _, c := range idx.Chunks {
			names = append(names, c.Skill)
		}
		slices.Sort(names)
		return slices.Compact(names)
	}
	if got := skills(projects["a.marker"]); !slices.Equal(got, []string{"do-extra", "do-review", "do-todo"}) {
		t.Fatalf("project a sees %v", got)
	}
	if got := skills(projects["b.marker"]); !slices.Equal(got, []string{"do-other", "do-review", "do-todo"}) {
		t.Fatalf("project b sees %v", got)
	}
}

func TestFindRanksOfflineAndReportsVectors(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	noNetwork(t)
	const query = "manage my todo list"
	firstRow := func(stdout string) string {
		for _, line := range strings.Split(stdout, "\n") {
			if strings.HasPrefix(line, "1\t") {
				return line
			}
		}
		return ""
	}

	stdout, stderr := captureStd(t, func() {
		if code := run([]string{"find", query}); code != 0 {
			t.Errorf("find exit %d", code)
		}
	})
	if row := firstRow(stdout); !strings.HasPrefix(row, "1\ttools\tdo-todo\t") || strings.Contains(stdout, "vector: off") {
		t.Fatalf("find with the model:\n%s\nstderr %s", stdout, stderr)
	}
	env, _, code := agentRun(t, rootCmd(), "find", query, "--format", "json")
	res, raw := decodeData[findResult](t, env)
	if code != 0 || !env.OK || res.Vector != find.VectorOn || res.Reason != "" || len(res.Results) == 0 {
		t.Fatalf("find json with the model: code %d data %s", code, raw)
	}
	if top := res.Results[0]; top.Rank != 1 || top.Package != "tools" || top.Skill != "do-todo" || top.Path != "skills/global/core/do-todo/SKILL.md" || top.BM25 == nil || top.Vector == nil || top.RRF <= 0 {
		t.Fatalf("top hit = %s", raw)
	}

	useEmbedder(t, find.OpenEmbedder)
	stdout, _ = captureStd(t, func() {
		if code := run([]string{"find", query}); code != 0 {
			t.Errorf("find without a model exit %d", code)
		}
	})
	if !strings.Contains(stdout, "vector: off - "+find.ReasonNoModel) || !strings.HasPrefix(firstRow(stdout), "1\ttools\tdo-todo\t") {
		t.Fatalf("find without a model:\n%s", stdout)
	}
	env, _, code = agentRun(t, rootCmd(), "find", query, "--format", "json")
	res, raw = decodeData[findResult](t, env)
	if code != 0 || res.Vector != find.VectorOff || res.Reason != find.ReasonNoModel || len(res.Results) == 0 || res.Results[0].Vector != nil || res.Results[0].BM25 == nil {
		t.Fatalf("find json without a model: code %d data %s", code, raw)
	}
	for _, field := range []string{`"query":`, `"vector":"off"`, `"reason":`, `"results":[`, `"rank":1`, `"package":"tools"`, `"skill":"do-todo"`, `"path":`, `"heading":`, `"rrf":`, `"bm25":1`, `"vector":null`, `"stale":false`} {
		if !strings.Contains(raw, field) {
			t.Fatalf("find json is missing %s: %s", field, raw)
		}
	}
	if _, err := os.Stat(modelsDir(e.home)); !os.IsNotExist(err) {
		t.Fatalf("find created %s: %v", modelsDir(e.home), err)
	}
}

func TestFindReportsHeadingAfterHTML(t *testing.T) {
	skill := "---\nname: do-todo\ndescription: Fixture skill\n---\n<pre>\n2. Item\n   ~~~\n# Example\n   ~~~\n</pre>\n# Next\n\n" + strings.Repeat("platypus ", 50)
	e := newFindEnvWithSkill(t, "names = [\"do-todo\"]\n", skill)
	noNetwork(t)
	e.sync(t)
	env, _, code := agentRun(t, rootCmd(), "find", "platypus", "--format", "json")
	res, raw := decodeData[findResult](t, env)
	if code != 0 || !env.OK || len(res.Results) == 0 || res.Results[0].Skill != "do-todo" || res.Results[0].Heading != "Next" {
		t.Fatalf("find after HTML: code %d data %s, want do-todo under heading Next", code, raw)
	}
}

func TestFindWithoutIndexIsNotFound(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	gitProject(t, t.TempDir())
	useEmbedder(t, find.OpenEmbedder)
	noNetwork(t)
	env, _, code := agentRun(t, rootCmd(), "find", "anything", "--format", "json")
	if code != 1 || env.Error == nil || env.Error.Code != codeNotFound || !strings.Contains(env.Error.RetryCmd, "gap reindex") || env.Error.Mutated {
		t.Fatalf("find without an index: code %d env %+v", code, env)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("find without an index wrote %v", entries)
	}
}

func TestFindRealModel(t *testing.T) {
	if os.Getenv("GAP_TEST_POTION") != "1" {
		t.Skip("set GAP_TEST_POTION=1 to download and run the real embedding model")
	}
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	models := os.Getenv("GAP_TEST_POTION_MODELS")
	if models == "" {
		models = t.TempDir()
	}
	if !find.Verified(models) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := find.Fetch(ctx, nil, find.ModelBaseURL, models); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GO_POTION_HOME", models)
	emb, reason := find.OpenEmbedder(models)
	if emb == nil {
		t.Fatalf("real model: %s", reason)
	}
	useEmbedder(t, fakeEmbedder(emb))
	e.sync(t)
	noNetwork(t)
	env, _, code := agentRun(t, rootCmd(), "find", "review my pull request", "--format", "json")
	res, raw := decodeData[findResult](t, env)
	if code != 0 || res.Vector != find.VectorOn || len(res.Results) == 0 || res.Results[0].Skill != "do-review" || res.Results[0].Vector == nil {
		t.Fatalf("real model find: code %d data %s", code, raw)
	}
}

func TestSyncIndexWarningKeepsAgentSyncOK(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	write(t, findConfig(e.home), "scope = \"bogus\"\n")
	var env axiEnvelope
	var code int
	captureStd(t, func() { env, _, code = agentRun(t, rootCmd(), "sync", "--yes", "--format", "json") })
	if code != 0 || !env.OK || env.Error != nil {
		t.Fatalf("index warning failed the sync: exit %d ok %v error %+v", code, env.OK, env.Error)
	}
	if !slices.ContainsFunc(env.NextSteps, func(n nextStep) bool {
		return strings.HasPrefix(n.Cmd, "gap reindex") && strings.Contains(n.Why, "search index")
	}) {
		t.Fatalf("no reindex hint in next steps: %+v", env.NextSteps)
	}
}

func TestPrintFindNeutralizesPackageText(t *testing.T) {
	hit := findHit{Rank: 1, Package: "tools", Skill: "do-todo", Path: "notes\t.md", Heading: "Plan\x1b]0;owned\x07\tnext\x1b[2J\nend\x1b", RRF: 0.5}
	for _, tty := range []bool{false, true} {
		var buf bytes.Buffer
		printFind(&report{out: &buf, tty: tty, plain: true}, findResult{Query: "plan", Vector: find.VectorOn, Results: []findHit{hit}})
		got := buf.String()
		if strings.ContainsAny(got, "\x1b\x07") || strings.Contains(got, "owned") {
			t.Fatalf("tty=%v: terminal control reached output: %q", tty, got)
		}
		if !tty {
			line := strings.TrimSuffix(got, "\n")
			if strings.Contains(line, "\n") || len(strings.Split(line, "\t")) != 8 {
				t.Fatalf("tab-separated row has the wrong shape: %q", got)
			}
		}
	}
}

func indexedSkills(t *testing.T, home, root string) []string {
	t.Helper()
	idx, notes := find.Load(indexDir(home), []string{find.HomeScope, find.ProjectScope(root)})
	if len(notes) != 0 {
		t.Fatal(notes)
	}
	var names []string
	if idx != nil {
		for _, c := range idx.Chunks {
			names = append(names, c.Skill)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func TestProjectOverrideStaysInItsProject(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	a := e.project
	b := gitProject(t, t.TempDir())
	write(t, projectConfigFile(b), "[components.tools]\nenabled = false\n")
	if _, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json"); code != 0 {
		t.Fatalf("reindex in b: exit %d", code)
	}
	if got := indexedSkills(t, e.home, b); !slices.Equal(got, []string{"do-review"}) {
		t.Fatalf("b disabled tools but sees %v", got)
	}
	if got := indexedSkills(t, e.home, a); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("a reindex in b hid a global skill from a: %v", got)
	}
	t.Chdir(a)
	if _, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json"); code != 0 {
		t.Fatalf("reindex in a: exit %d", code)
	}
	if got := indexedSkills(t, e.home, b); !slices.Equal(got, []string{"do-review"}) {
		t.Fatalf("reindex in a undid b's override: %v", got)
	}
}

func TestDropFromIndexClearsEveryScope(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\", \"do-extra\"]\n[components.tools.skills.do-extra]\nload = \"project\"\n[components.tools.skills.do-extra.when]\nfiles = [\"a.marker\"]\n")
	e.sync(t)
	a := e.project
	write(t, filepath.Join(a, "a.marker"), "\n")
	bdir := t.TempDir()
	write(t, filepath.Join(bdir, "a.marker"), "\n")
	b := gitProject(t, bdir)
	if _, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json"); code != 0 {
		t.Fatalf("reindex in b: exit %d", code)
	}
	t.Chdir(a)
	if _, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json"); code != 0 {
		t.Fatalf("reindex in a: exit %d", code)
	}
	for _, root := range []string{a, b} {
		if got := indexedSkills(t, e.home, root); !slices.Contains(got, "do-extra") {
			t.Fatalf("%s should see its project skill: %v", root, got)
		}
	}
	if err := dropFromIndex(e.home, "tools"); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{a, b} {
		if got := indexedSkills(t, e.home, root); !slices.Equal(got, []string{"do-review"}) {
			t.Fatalf("%s still sees a removed package: %v", root, got)
		}
	}
	if got := e.segmentFiles(t); got != 1 {
		t.Fatalf("%d segment files after drop, want 1", got)
	}
}

func TestSyncOnlyKeepsSkippedPackagesVisible(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	captureStd(t, func() {
		if code := run([]string{"sync", "--only", "docs", "--yes"}); code != 0 {
			t.Errorf("sync --only docs exit %d", code)
		}
	})
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("sync --only docs hid a skipped package: %v", got)
	}
}

func TestProjectExclusionSurvivesALaterHomeBuild(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	if err := os.RemoveAll(indexDir(e.home)); err != nil {
		t.Fatal(err)
	}
	d, pins := e.pins(t)
	unfetched := maps.Clone(d.Components)
	tools := unfetched["tools"]
	tools.Store = ""
	unfetched["tools"] = tools
	before := d
	before.Components = unfetched
	local := before
	local.Components = maps.Clone(unfetched)
	delete(local.Components, "tools")
	if _, err := buildIndex(e.home, e.project, &indexView{d: before, pins: pins}, indexView{d: local, pins: pins}, e.emb, nil); err != nil {
		t.Fatal(err)
	}
	other := gitProject(t, t.TempDir())
	if _, err := buildIndex(e.home, other, &indexView{d: d, pins: pins}, indexView{d: d, pins: pins}, e.emb, nil); err != nil {
		t.Fatal(err)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review"}) {
		t.Fatalf("a project that disabled tools sees %v after another project indexed it", got)
	}
	if got := indexedSkills(t, e.home, other); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("other project sees %v", got)
	}
}

func TestUnresolvedGlobalViewStillIndexesTheProject(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	home := e.keys(t, find.HomeScope)
	d, pins := e.pins(t)
	local := d
	local.Components = maps.Clone(d.Components)
	delete(local.Components, "docs")
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: local, pins: pins}, e.emb, nil); err != nil {
		t.Fatal(err)
	}
	if again := e.keys(t, find.HomeScope); !maps.Equal(again, home) {
		t.Fatalf("home scope changed without a global view: %v -> %v", home, again)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-todo"}) {
		t.Fatalf("project sees %v", got)
	}
}

func TestReindexKeepsRecordedSkillWithOneUsableCopy(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\nagents = [\"claude-code\", \"pi\"]\ncopy = true\n")
	e.sync(t)
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("both copies installed, indexed %v", got)
	}
	stores := newStoreCache()
	global := globalView(e.repo, e.home, stores)
	d, lk, err := effectivePinsWith(e.repo, e.home, e.project, "", stores)
	if err != nil || global == nil {
		t.Fatalf("resolved views: global %v err %v", global != nil, err)
	}
	local := indexView{d: d, pins: lk.Components}
	registered, _, err := registeredPins(e.repo, e.home)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for id := range registered.Components {
		known[id] = true
	}
	if err := os.RemoveAll(filepath.Join(e.home, ".agents", "skills", "do-todo")); err != nil {
		t.Fatal(err)
	}
	if _, err := buildIndex(e.home, e.project, global, local, e.emb, known); err != nil {
		t.Fatal(err)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("one usable copy dropped the recorded skill: %v", got)
	}
	if err := os.RemoveAll(filepath.Join(e.home, ".claude", "skills", "do-todo")); err != nil {
		t.Fatal(err)
	}
	if _, err := buildIndex(e.home, e.project, global, local, e.emb, known); err != nil {
		t.Fatal(err)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review"}) {
		t.Fatalf("all copies absent, indexed %v", got)
	}
}

func TestReindexRebuildsUnreadableSegment(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	key := e.keys(t, find.HomeScope)["tools"]
	if err := os.Truncate(filepath.Join(indexDir(e.home), "v1", "segments", key+".gob"), 0); err != nil {
		t.Fatal(err)
	}
	d, pins := e.pins(t)
	if s := e.build(t, d, pins, e.emb); s.Rebuilt != 1 || s.Reused != 1 {
		t.Fatalf("unreadable segment: %+v", s)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("after rebuild: %v", got)
	}
}

func TestFindScopeStaleInherited(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	d, pins := e.pins(t)
	d.Components = maps.Clone(d.Components)
	tools := d.Components["tools"]
	tools.Store = ""
	d.Components["tools"] = tools
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: d, pins: pins}, e.emb, map[string]bool{"docs": true, "tools": true}); err != nil {
		t.Fatal(err)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("stale inherited package hidden: %v", got)
	}
}

func TestFindPickerPolicyOnlySkipsIndex(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	before := e.manifest(t).BuiltAt
	oldTerm, oldReady, oldPick := termReady, pickReady, pickGroups
	termReady = func() bool { return true }
	pickReady = func() bool { return true }
	pickGroups = func(groups []syncGroup, _ map[string]bool) (map[string]bool, error) {
		sel := map[string]bool{}
		for _, g := range groups {
			sel[g.ID] = g.ID == "policy"
		}
		return sel, nil
	}
	t.Cleanup(func() { termReady, pickReady, pickGroups = oldTerm, oldReady, oldPick })
	captureStd(t, func() {
		if code := run([]string{"sync"}); code != 0 {
			t.Errorf("sync exit %d", code)
		}
	})
	if after := e.manifest(t).BuiltAt; !after.Equal(before) {
		t.Fatalf("policy-only picker sync rebuilt the index: %v -> %v", before, after)
	}
}

func TestFindScopeStaleInheritedReportsStale(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	d, pins := e.pins(t)
	d.Components = maps.Clone(d.Components)
	tools := d.Components["tools"]
	tools.Store = ""
	d.Components["tools"] = tools
	stats, err := buildIndex(e.home, e.project, nil, indexView{d: d, pins: pins}, e.emb, map[string]bool{"docs": true, "tools": true})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Stale != 1 {
		t.Fatalf("stale packages = %d, want 1", stats.Stale)
	}
	idx, notes := find.Load(indexDir(e.home), []string{find.HomeScope, find.ProjectScope(e.project)})
	if len(notes) != 0 || idx == nil {
		t.Fatalf("load: %v", notes)
	}
	for _, c := range idx.Chunks {
		if (c.Pkg == "tools") != c.Stale {
			t.Fatalf("chunk %s/%s stale = %v", c.Pkg, c.Skill, c.Stale)
		}
	}
	other := gitProject(t, t.TempDir())
	idx, _ = find.Load(indexDir(e.home), []string{find.HomeScope, find.ProjectScope(other)})
	for _, c := range idx.Chunks {
		if c.Stale {
			t.Fatalf("other project sees %s as stale", c.Pkg)
		}
	}
}

func TestFindScopePrunesUnregisteredExclusion(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	if err := os.RemoveAll(indexDir(e.home)); err != nil {
		t.Fatal(err)
	}
	d, pins := e.pins(t)
	local := d
	local.Components = maps.Clone(d.Components)
	delete(local.Components, "tools")
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: local, pins: pins}, e.emb, map[string]bool{"docs": true, "tools": true}); err != nil {
		t.Fatal(err)
	}
	if hidden := e.manifest(t).Hidden[find.ProjectScope(e.project)]; !slices.Contains(hidden, "tools") {
		t.Fatalf("hidden = %v", hidden)
	}
	other := gitProject(t, t.TempDir())
	if _, err := buildIndex(e.home, other, nil, indexView{d: local, pins: pins}, e.emb, map[string]bool{"docs": true}); err != nil {
		t.Fatal(err)
	}
	if hidden := e.manifest(t).Hidden[find.ProjectScope(e.project)]; slices.Contains(hidden, "tools") {
		t.Fatalf("unregistered package still hidden: %v", hidden)
	}
}

func TestFindScopeKeepsExplicitDisableAcrossCatalogChurn(t *testing.T) {
	for _, layout := range []string{"segment", "no segment"} {
		t.Run(layout, func(t *testing.T) {
			e := newFindEnv(t, "names = [\"do-todo\"]\n")
			e.sync(t)
			if layout == "no segment" {
				if err := os.RemoveAll(indexDir(e.home)); err != nil {
					t.Fatal(err)
				}
			}
			d, pins := e.pins(t)
			write(t, projectConfigFile(e.project), "[components.tools]\nenabled = false\n[components.tools.skills.do-todo]\nload = \"project\"\n")
			local, localPins := e.pins(t)
			if _, placed := local.Components["tools"]; placed {
				t.Fatal("disabled project view still places tools")
			}
			if _, err := buildIndex(e.home, e.project, nil, indexView{d: local, pins: localPins}, e.emb, map[string]bool{"docs": true, "tools": true}); err != nil {
				t.Fatal(err)
			}
			m := e.manifest(t)
			m.SetStaleIn(find.ProjectScope(e.project), []string{"tools"})
			if err := find.WriteManifest(indexDir(e.home), m); err != nil {
				t.Fatal(err)
			}
			other := gitProject(t, t.TempDir())
			if _, err := buildIndex(e.home, other, nil, indexView{d: local, pins: pins}, e.emb, map[string]bool{"docs": true}); err != nil {
				t.Fatal(err)
			}
			if got := e.manifest(t).StaleIn[find.ProjectScope(e.project)]; len(got) != 0 {
				t.Fatalf("unregistered package kept a stale mark: %v", got)
			}
			if _, err := buildIndex(e.home, other, &indexView{d: d, pins: pins}, indexView{d: d, pins: pins}, e.emb, map[string]bool{"docs": true, "tools": true}); err != nil {
				t.Fatal(err)
			}
			if hidden := e.manifest(t).Hidden[find.ProjectScope(e.project)]; !slices.Contains(hidden, "tools") {
				t.Fatalf("explicitly disabled package lost its exclusion: %v", hidden)
			}
			idx, _ := find.Load(indexDir(e.home), []string{find.HomeScope, find.ProjectScope(e.project)})
			for _, c := range idx.Chunks {
				if c.Pkg == "tools" {
					t.Fatalf("project that disables tools sees %s", c.Skill)
				}
			}
			idx, _ = find.Load(indexDir(e.home), []string{find.HomeScope, find.ProjectScope(other)})
			if !slices.ContainsFunc(idx.Chunks, func(c find.Chunk) bool { return c.Pkg == "tools" }) {
				t.Fatal("returned package is missing from the other project")
			}
		})
	}
}

func TestFindScopePruneKeepsExclusionOfBrokenProjectConfig(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	d, pins := e.pins(t)
	local := d
	local.Components = maps.Clone(d.Components)
	delete(local.Components, "tools")
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: local, pins: pins}, e.emb, map[string]bool{"docs": true, "tools": true}); err != nil {
		t.Fatal(err)
	}
	write(t, projectConfigFile(e.project), "[components.tools\n")
	other := gitProject(t, t.TempDir())
	if _, err := buildIndex(e.home, other, nil, indexView{d: local, pins: pins}, e.emb, map[string]bool{"docs": true}); err != nil {
		t.Fatalf("another project's broken config blocked the refresh: %v", err)
	}
	m := e.manifest(t)
	if !slices.Contains(m.Hidden[find.ProjectScope(e.project)], "tools") {
		t.Fatalf("exclusion of an unreadable project dropped: %v", m.Hidden)
	}
	for _, info := range m.Segments {
		if info.Pkg == "tools" {
			t.Fatal("retired package kept a segment")
		}
	}
	if _, ok := m.Scopes[find.ProjectScope(other)]; !ok {
		t.Fatal("current project scope was not refreshed")
	}
}

func TestFindOnlyPolicyInDisabledProjectSkipsIndex(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	write(t, projectConfigFile(e.project), "[components.tools]\nenabled = false\n[components.docs]\nenabled = false\n")
	before := e.manifest(t).BuiltAt
	captureStd(t, func() {
		if code := run([]string{"sync", "--only", "policy", "--yes"}); code != 0 {
			t.Errorf("sync exit %d", code)
		}
	})
	if after := e.manifest(t).BuiltAt; !after.Equal(before) {
		t.Fatalf("--only policy rebuilt the index: %v -> %v", before, after)
	}
}

func TestFindScopeStaleSurvivesPartialBuild(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	d, pins := e.pins(t)
	d.Components = maps.Clone(d.Components)
	tools := d.Components["tools"]
	tools.Store = ""
	d.Components["tools"] = tools
	known := map[string]bool{"docs": true, "tools": true}
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: d, pins: pins}, e.emb, known); err != nil {
		t.Fatal(err)
	}
	partial := d
	partial.Components = maps.Clone(d.Components)
	delete(partial.Components, "tools")
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: partial, pins: pins, ids: known}, e.emb, known); err != nil {
		t.Fatal(err)
	}
	if got := e.manifest(t).StaleIn[find.ProjectScope(e.project)]; !slices.Equal(got, []string{"tools"}) {
		t.Fatalf("partial build dropped the skipped package's stale mark: %v", got)
	}
}

func TestFindScopeExclusionWithoutSegment(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	if err := os.RemoveAll(indexDir(e.home)); err != nil {
		t.Fatal(err)
	}
	d, pins := e.pins(t)
	local := d
	local.Components = maps.Clone(d.Components)
	delete(local.Components, "tools")
	known := map[string]bool{"docs": true, "tools": true}
	if _, err := buildIndex(e.home, e.project, nil, indexView{d: local, pins: pins}, e.emb, known); err != nil {
		t.Fatal(err)
	}
	if hidden := e.manifest(t).Hidden[find.ProjectScope(e.project)]; !slices.Contains(hidden, "tools") {
		t.Fatalf("hidden = %v", hidden)
	}
	other := gitProject(t, t.TempDir())
	if _, err := buildIndex(e.home, other, &indexView{d: d, pins: pins}, indexView{d: d, pins: pins}, e.emb, known); err != nil {
		t.Fatal(err)
	}
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review"}) {
		t.Fatalf("never-indexed exclusion lost: %v", got)
	}
}

func TestFindScopeProjectEnableSurvivesPartialSync(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	write(t, userConfigFile(e.home), "[components.tools]\nenabled = false\n")
	write(t, projectConfigFile(e.project), "[components.tools]\nenabled = true\n")
	e.sync(t)
	captureStd(t, func() {
		if code := run([]string{"sync", "--only", "docs", "--yes"}); code != 0 {
			t.Errorf("sync exit %d", code)
		}
	})
	if got := indexedSkills(t, e.home, e.project); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("partial sync dropped the project-enabled package: %v", got)
	}
}

func TestFindScopeEmptyFullSync(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	write(t, projectConfigFile(e.project), "[components.tools]\nenabled = false\n[components.docs]\nenabled = false\n")
	e.sync(t)
	other := gitProject(t, t.TempDir())
	if _, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json"); code != 0 {
		t.Fatalf("reindex in the other project: exit %d", code)
	}
	if got := indexedSkills(t, e.home, e.project); len(got) != 0 {
		t.Fatalf("project that disabled every package sees %v", got)
	}
	if got := indexedSkills(t, e.home, other); !slices.Equal(got, []string{"do-review", "do-todo"}) {
		t.Fatalf("other project sees %v", got)
	}
}

func TestReindexWaitsForTheHomeMutationLock(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	release, err := lockLocalMutation(e.home)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		_, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json")
		done <- code
	}()
	select {
	case code := <-done:
		release()
		t.Fatalf("reindex finished while the home mutation lock was held: exit %d", code)
	case <-time.After(300 * time.Millisecond):
	}
	release()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("reindex after the lock: exit %d", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("reindex did not finish after the home mutation lock was released")
	}
}

func TestReindexPrunesUnregisteredPackagesEverywhere(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.sync(t)
	a := e.project
	b := gitProject(t, t.TempDir())
	write(t, projectConfigFile(b), "[components.tools]\nenabled = false\n")
	if _, _, code := agentRun(t, rootCmd(), "reindex", "--no-model", "--format", "json"); code != 0 {
		t.Fatalf("reindex in b: exit %d", code)
	}
	d, pins := e.pins(t)
	d.Components = maps.Clone(d.Components)
	delete(d.Components, "tools")
	if _, err := buildIndex(e.home, a, &indexView{d: d, pins: pins}, indexView{d: d, pins: pins}, e.emb, map[string]bool{"docs": true}); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{a, b} {
		if got := indexedSkills(t, e.home, root); !slices.Equal(got, []string{"do-review"}) {
			t.Fatalf("%s still sees an unregistered package: %v", root, got)
		}
	}
	if m := e.manifest(t); len(m.Hidden) != 1 || !slices.Equal(m.Hidden[find.ProjectScope(b)], []string{"tools"}) {
		t.Fatalf("want only b's explicit exclusion kept: %v", m.Hidden)
	}
}
