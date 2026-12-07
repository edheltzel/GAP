package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
