package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edheltzel/gap/internal/find"
)

func TestSearchCatalogParsesRealCatalog(t *testing.T) {
	entries, err := parseCatalog(readString(t, filepath.Join("..", "..", "catalog.toml")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"do-skills": "github.com/edheltzel/Do-Skills",
		"ecko":      "github.com/edheltzel/Ecko",
		"forge":     "github.com/edheltzel/Forge",
		"muse":      "github.com/edheltzel/Muse",
		"recall":    "github.com/edheltzel/Recall",
	}
	if len(entries) != len(want) {
		t.Fatalf("entries = %+v", entries)
	}
	for _, e := range entries {
		if want[e.ID] != e.Repo || e.Description == "" || len(e.Tags) == 0 {
			t.Fatalf("entry %+v", e)
		}
	}
}

func TestSearchCatalogRejectsBadEntries(t *testing.T) {
	for name, text := range map[string]string{
		"uppercase id":  "[utilities.Forge]\nrepo = \"github.com/edheltzel/Forge\"\ndescription = \"x\"\n",
		"reserved id":   "[utilities.policy]\nrepo = \"github.com/edheltzel/Forge\"\ndescription = \"x\"\n",
		"bare repo":     "[utilities.forge]\nrepo = \"edheltzel/Forge\"\ndescription = \"x\"\n",
		"ref":           "[utilities.forge]\nrepo = \"github.com/edheltzel/Forge@v1\"\ndescription = \"x\"\n",
		"git suffix":    "[utilities.forge]\nrepo = \"github.com/edheltzel/Forge.git\"\ndescription = \"x\"\n",
		"subpath":       "[utilities.forge]\nrepo = \"github.com/edheltzel/Forge/skills\"\ndescription = \"x\"\n",
		"no owner":      "[utilities.forge]\nrepo = \"github.com/Forge\"\ndescription = \"x\"\n",
		"file url":      "[utilities.forge]\nrepo = \"file:///tmp/forge\"\ndescription = \"x\"\n",
		"absolute path": "[utilities.forge]\nrepo = \"/tmp/forge\"\ndescription = \"x\"\n",
		"missing repo":  "[utilities.forge]\ndescription = \"x\"\n",
		"missing desc":  "[utilities.forge]\nrepo = \"github.com/edheltzel/Forge\"\n",
		"string tags":   "[utilities.forge]\nrepo = \"github.com/edheltzel/Forge\"\ndescription = \"x\"\ntags = \"a\"\n",
		"unknown key":   "[utilities.forge]\nrepo = \"github.com/edheltzel/Forge\"\ndescription = \"x\"\nref = \"master\"\n",
		"unknown table": "[other.forge]\nrepo = \"github.com/edheltzel/Forge\"\ndescription = \"x\"\n",
	} {
		if _, err := parseCatalog(text); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestSearchCatalogMatchesFieldsInIDOrder(t *testing.T) {
	entries := []catalogEntry{
		{ID: "zeta", Description: "Stores MEMORY on disk"},
		{ID: "alpha", Description: "unrelated", Tags: []string{"Memory"}},
		{ID: "other", Description: "nothing here"},
		{ID: "memory-x", Description: "unrelated"},
		{ID: "beta", Description: "unrelated", Tags: []string{"memory"}},
	}
	var got []string
	for _, e := range searchCatalog(entries, "MEMORY") {
		got = append(got, e.ID)
	}
	if strings.Join(got, ",") != "alpha,beta,memory-x,zeta" {
		t.Fatalf("order = %v", got)
	}
	if all := searchCatalog(entries, "  "); len(all) != len(entries) || all[0].ID != "alpha" {
		t.Fatalf("empty query = %+v", all)
	}
	if none := searchCatalog(entries, "absent"); len(none) != 0 {
		t.Fatalf("absent = %+v", none)
	}
}

func TestSearchIgnoresLocalStateAndStaysPlainWhenPiped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(home, ".gap", "state.json"), `not json`)
	write(t, filepath.Join(home, ".config", "gap", "gap.toml"), "not toml [")
	var stdout, stderr bytes.Buffer
	if code := searchTo(&stdout, &stderr, ""); code != 0 {
		t.Fatalf("code = %d stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, "\x1b") || strings.ContainsAny(out, "│─") {
		t.Fatalf("piped output is styled:\n%s", out)
	}
	for _, want := range []string{
		"ecko - ",
		"recall - ",
		"forge - ",
		"do-skills - ",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	for _, repo := range []string{"Forge", "Do-Skills", "Ecko", "Recall", "Muse"} {
		if !strings.Contains(out, "gap add github.com/edheltzel/"+repo+"\n") {
			t.Fatalf("search must suggest gap add for non-distro utility %s:\n%s", repo, out)
		}
	}
	if strings.Contains(out, "included with GAP") || strings.Count(out, "gap add") != 5 {
		t.Fatalf("search must suggest gap add only for non-distro utilities:\n%s", out)
	}
	stdout.Reset()
	stderr.Reset()
	if code := searchTo(&stdout, &stderr, "no-such-utility"); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "No package matches") {
		t.Fatalf("no match: code = %d stdout = %q stderr = %q", code, stdout.String(), stderr.String())
	}
}

// A phrase matches words that sit next to each other, not only one word that
// equals the whole phrase. Exact ids still rank ahead of those matches.
func TestSearchPackagesMatchesPhrase(t *testing.T) {
	entries := []catalogEntry{
		{ID: "echo", Description: "Local voice notification server", Tags: []string{"voice", "notifications"}},
		{ID: "voice-notification", Description: "unrelated"},
		{ID: "recall", Description: "Local memory", Tags: []string{"memory"}},
	}
	var got []string
	for _, e := range searchCatalog(entries, "voice notification") {
		got = append(got, e.ID)
	}
	if strings.Join(got, ",") != "voice-notification,echo" {
		t.Fatalf("phrase query matched %v; want the exact id first, then the entry whose words contain the phrase", got)
	}
	source := t.TempDir()
	write(t, filepath.Join(source, "gap.toml"), "schema = \"2\"\n")
	ctx := context.Background()
	matches, _, err := gapReadApp{catalog: func(context.Context) ([]byte, error) {
		return []byte("[utilities.echo]\nrepo = \"github.com/edheltzel/Echo\"\ndescription = \"Local voice notification server\"\ntags = [\"voice\", \"notifications\"]\n"), nil
	}, Project: gapProject{Source: source}}.catalogMatches(ctx, "voice notification")
	if err != nil || len(matches) != 1 || matches[0].ID != "echo" {
		t.Fatalf("MCP catalog search for %q = %+v: %v", "voice notification", matches, err)
	}
}

// A literal case-insensitive package id ranks ahead of an id that only matches
// once punctuation is stripped. Phrase search still requires adjacent words.
func TestSearchCatalogLiteralIDBeforePunctuationEquivalent(t *testing.T) {
	entries := []catalogEntry{
		{ID: "do.skills", Description: "Dotted id that tokenizes like do-skills", Tags: []string{"other"}},
		{ID: "do-skills", Description: "The do skill library", Tags: []string{"workflow"}},
		{ID: "echo", Description: "voice notification server", Tags: []string{"voice", "notifications"}},
	}
	var got []string
	for _, e := range searchCatalog(entries, "do.skills") {
		got = append(got, e.ID)
	}
	if strings.Join(got, ",") != "do.skills,do-skills" {
		t.Fatalf("literal id must rank before the punctuation-equivalent id, got %v", got)
	}
	var dashed []string
	for _, e := range searchCatalog(entries, "do-skills") {
		dashed = append(dashed, e.ID)
	}
	if strings.Join(dashed, ",") != "do-skills,do.skills" {
		t.Fatalf("literal dashed id must rank before the dotted equivalent, got %v", dashed)
	}
	var phrase []string
	for _, e := range searchCatalog(entries, "voice notification") {
		phrase = append(phrase, e.ID)
	}
	if strings.Join(phrase, ",") != "echo" {
		t.Fatalf("phrase search must still require adjacent words, got %v", phrase)
	}
}

func TestSearchPackagesMatchesExactID(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "catalog.toml"), ""+
		"[utilities.do-skills]\nrepo = \"github.com/edheltzel/Do-Skills\"\ndescription = \"The do skill library\"\ntags = [\"workflow\"]\n\n"+
		"[utilities.skills]\nrepo = \"github.com/example/skills\"\ndescription = \"A skills package\"\ntags = [\"skills\"]\n\n"+
		"[utilities.do]\nrepo = \"github.com/example/do\"\ndescription = \"Does things\"\ntags = [\"do\"]\n\n"+
		"[utilities.alpha]\nrepo = \"github.com/example/alpha\"\ndescription = \"Unrelated\"\ntags = [\"do-skills\"]\n")
	write(t, filepath.Join(root, "gap.toml"), "schema = \"2\"\n")
	sourceRootFor = root
	t.Cleanup(func() { sourceRootFor = "" })
	var code int
	stdout, stderr := captureStd(t, func() { code = run([]string{"search", "--packages", "do-skills"}) })
	if code != 0 {
		t.Fatalf("gap search --packages do-skills exit %d:\n%s%s", code, stdout, stderr)
	}
	id := ""
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, " - ") {
			id = strings.TrimSpace(strings.SplitN(line, " - ", 2)[0])
			break
		}
	}
	if id != "do-skills" {
		t.Fatalf("exact package id do-skills must rank first, got %q:\n%s", id, stdout)
	}
	second := ""
	seen := 0
	for _, line := range strings.Split(stdout, "\n") {
		if !strings.Contains(line, " - ") {
			continue
		}
		seen++
		if seen == 2 {
			second = strings.TrimSpace(strings.SplitN(line, " - ", 2)[0])
		}
	}
	if second != "alpha" {
		t.Fatalf("after the exact id, the earlier id that matches through its tag must come next, got %q:\n%s", second, stdout)
	}
}

func TestSearchLocalUsesFind(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.index(t)
	noNetwork(t)
	const query = "manage my todo list"
	findOut, _ := captureStd(t, func() {
		if code := run([]string{"find", query}); code != 0 {
			t.Errorf("find exit %d", code)
		}
	})
	localOut, _ := captureStd(t, func() {
		if code := run([]string{"search", "--local", query}); code != 0 {
			t.Errorf("search --local exit %d", code)
		}
	})
	if localOut != findOut || !strings.Contains(localOut, "1\ttools\tdo-todo\t") {
		t.Fatalf("search --local must print gap find's output:\nfind:\n%s\nlocal:\n%s", findOut, localOut)
	}
	env, _, code := agentRun(t, rootCmd(), "search", "--local", query, "--k", "1", "--format", "json")
	found, _, findCode := agentRun(t, rootCmd(), "find", query, "--k", "1", "--format", "json")
	res, raw := decodeData[findResult](t, env)
	_, findRaw := decodeData[findResult](t, found)
	if code != findCode || raw != findRaw {
		t.Fatalf("search --local json must equal gap find:\nfind (%d):\n%s\nlocal (%d):\n%s", findCode, findRaw, code, raw)
	}
	if code != 0 || !env.OK || env.Command != "gap search" || found.Command != "gap find" || res.Query != query || len(res.Results) != 1 || res.Results[0].Skill != "do-todo" || res.Results[0].Package != "tools" {
		t.Fatalf("search --local json: code %d command %q data %s", code, env.Command, raw)
	}
}

func TestSearchLocalDoesNotRewriteModel(t *testing.T) {
	e := newFindEnv(t, "names = [\"do-todo\"]\n")
	e.index(t)
	old := queryEmbedder
	queryEmbedder = find.OpenEmbedderReadOnly
	t.Cleanup(func() { queryEmbedder = old })
	noNetwork(t)
	dir := find.ModelDir(modelsDir(e.home))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	header := []byte(`{"embeddings":{"dtype":"F32","shape":[1,1],"data_offsets":[0,4]}`)
	for len(header) < 4104-1 {
		header = append(header, ' ')
	}
	header = append(header, '}')
	body := binary.LittleEndian.AppendUint64(nil, uint64(len(header)))
	body = append(body, header...)
	body = append(body, 0, 0, 0, 0)
	weights := filepath.Join(dir, "model.safetensors")
	if err := os.WriteFile(weights, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tokenizer.json"), []byte(`{"model":{"type":"WordPiece"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	marker, err := json.Marshal(map[string]string{"revision": find.ModelRevision})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "verified"), append(marker, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	before := shaOf(t, weights)
	beforeScratch := gapModelScratch(t)
	stdout, _ := captureStd(t, func() {
		if code := run([]string{"search", "--local", "manage my todo list"}); code != 0 {
			t.Errorf("search --local exit %d", code)
		}
	})
	if !strings.Contains(stdout, "vector: off") || !strings.Contains(stdout, "1\ttools\tdo-todo\t") {
		t.Fatalf("search --local with an unaligned model:\n%s", stdout)
	}
	if after := shaOf(t, weights); after != before {
		t.Fatalf("search --local rewrote model.safetensors: %s -> %s", before, after)
	}
	if left := newGapModelScratch(t, beforeScratch); len(left) != 0 {
		t.Fatalf("search --local left temp model copies: %v", left)
	}
	if entries, err := os.ReadDir(modelsDir(e.home)); err != nil || len(entries) != 1 || entries[0].Name() != find.ModelName {
		t.Fatalf("search --local changed the models dir: %v %v", entries, err)
	}
}

func gapModelScratch(t *testing.T) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "gap-model-") {
			found[e.Name()] = true
		}
	}
	return found
}

func newGapModelScratch(t *testing.T, before map[string]bool) []string {
	t.Helper()
	var left []string
	for name := range gapModelScratch(t) {
		if !before[name] {
			left = append(left, name)
		}
	}
	return left
}

func shaOf(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestSearchWithoutLocalStaysCatalog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "recall" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"skills":[{"id":"edheltzel/Recall/do-recall","source":"edheltzel/Recall","skillId":"do-recall","name":"do-recall","installs":1}]}`))
	}))
	t.Cleanup(srv.Close)
	old := skillSearchURL
	skillSearchURL = srv.URL
	t.Cleanup(func() { skillSearchURL = old })
	plain, stderr := captureStd(t, func() {
		if code := run([]string{"search", "recall"}); code != 0 {
			t.Errorf("plain search exit %d", code)
		}
	})
	if strings.Contains(plain, "do-todo") || !strings.Contains(plain, "gap add edheltzel/Recall --skill do-recall") || stderr != "" {
		t.Fatalf("plain search changed:\n%s\nstderr %s", plain, stderr)
	}
}

func TestSearchLocalValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, args := range [][]string{
		{"search", "--local"},
		{"search", "--local", "   "},
		{"search", "--k", "3"},
		{"search", "--k", "3", "review"},
	} {
		env, _, code := agentRun(t, rootCmd(), append(args, "--format", "json")...)
		if code != 1 || env.Error == nil || env.Error.Code != codeValidation || env.Error.Mutated || env.Error.Hint == "" {
			t.Fatalf("%v: code %d env %+v", args, code, env)
		}
		if args[1] == "--local" && !strings.Contains(env.Error.Hint, "gap search --local <query>") {
			t.Fatalf("%v hint = %q", args, env.Error.Hint)
		}
		if args[1] == "--k" && !strings.Contains(env.Error.Message, "--k needs --local") {
			t.Fatalf("%v message = %q", args, env.Error.Message)
		}
	}
	env, _, code := agentRun(t, rootCmd(), "search", "--local", "review", "--k", "0", "--format", "json")
	if code != 1 || env.Error == nil || env.Error.Code != codeValidation || env.Error.Message != "--k must be at least 1" || !strings.Contains(env.Error.Hint, "gap search --local <query> --k 10") || !strings.Contains(env.Error.RetryCmd, "gap search --local review") || strings.Contains(env.Error.Hint+" "+env.Error.RetryCmd, "gap find") {
		t.Fatalf("search --local --k 0: code %d env %+v", code, env)
	}
	dashed, _, dashCode := agentRun(t, rootCmd(), "search", "--local", "--k", "0", "--format", "json", "--", "-review")
	if dashCode != 1 || dashed.Error == nil || !strings.Contains(dashed.Error.RetryCmd, "gap search --local") || !strings.HasSuffix(dashed.Error.RetryCmd, " -- -review") || strings.Contains(dashed.Error.RetryCmd, " --k ") {
		t.Fatalf("search --local --k 0 -- -review: code %d env %+v", dashCode, dashed)
	}
	found, _, findCode := agentRun(t, rootCmd(), "find", "review", "--k", "0", "--format", "json")
	if findCode != 1 || found.Error == nil || found.Error.Hint != "gap find <query> --k 10" || !strings.Contains(found.Error.RetryCmd, "gap find review") {
		t.Fatalf("find --k 0: code %d env %+v", findCode, found)
	}
	foundDash, _, findDashCode := agentRun(t, rootCmd(), "find", "--k", "0", "--format", "json", "--", "-review")
	if findDashCode != 1 || foundDash.Error == nil || !strings.HasSuffix(foundDash.Error.RetryCmd, " -- -review") || strings.Contains(foundDash.Error.RetryCmd, " --k ") {
		t.Fatalf("find --k 0 -- -review: code %d env %+v", findDashCode, foundDash)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("validation wrote %v", entries)
	}
}

func TestAddCommandForNonDistroEntry(t *testing.T) {
	e := catalogEntry{ID: "tool", Repo: "github.com/someone/tool"}
	if got := addCommand(e, map[string]bool{}); got != "gap add github.com/someone/tool" {
		t.Fatalf("addCommand = %q", got)
	}
	renamed := catalogEntry{ID: "tool", Repo: "github.com/someone/Other"}
	if got := addCommand(renamed, map[string]bool{}); got != "gap add github.com/someone/Other --id tool" {
		t.Fatalf("addCommand = %q", got)
	}
	if got := addCommand(e, map[string]bool{"tool": true}); strings.Contains(got, "gap add") {
		t.Fatalf("distro entry got an add command: %q", got)
	}
}

func TestSyncIgnoresCatalogChanges(t *testing.T) {
	for _, kind := range []string{"tracked", "staged", "deleted", "untracked", "ignored"} {
		t.Run(kind, func(t *testing.T) {
			e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\n")
			quietStdout(t)
			catalog := filepath.Join(e.repo, "catalog.toml")
			if kind == "tracked" || kind == "staged" || kind == "deleted" {
				write(t, catalog, "original catalog\n")
			}
			if kind == "ignored" {
				write(t, filepath.Join(e.repo, ".gitignore"), "catalog.toml\n")
			}
			readyEnvReviewDistro(t, e.repo)
			if kind == "deleted" {
				if err := os.Remove(catalog); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, catalog, "edited catalog\n")
			}
			if kind == "staged" {
				if _, err := git(e.repo, "add", "catalog.toml"); err != nil {
					t.Fatal(err)
				}
			}
			if code := run([]string{"sync", "--yes"}); code != 0 {
				t.Fatalf("catalog %s blocked sync: exit %d", kind, code)
			}
			if !e.exists(".codex/gap/global-agent-policy.md") {
				t.Fatal("sync did not publish policy")
			}
		})
	}
}
