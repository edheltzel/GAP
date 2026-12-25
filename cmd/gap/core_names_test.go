package main

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// coreNames are tools, harnesses, models, providers and people that GAP core must not name: core is a policy any
// user can adopt, and those choices belong in a personal config or a project's AGENTS.md. Each is checked as a
// whole token in any case, wherever it appears: prose, code spans, fences, paths and identifiers. Names that are
// also ordinary words (a text cursor, to recall) are left to the split ledger, which already pins every core line
// to a reviewed digest.
var coreNames = []string{"claude", "codex", "omp", "empryo", "jcode", "grok", "gemini", "gpt", "openai", "anthropic", "tuxedo", "edheltzel", "nessa", "context7", "codegraph", "ecko", "gitbutler", "do-skills", "todo.txt"}

// englishDo are English compounds the do-<skill> rule spares.
var englishDo = []string{"do-while", "do-not", "do-nothing", "do-it-yourself", "do-or-die", "do-over", "do-gooder"}

var nameToken = regexp.MustCompile(`[a-z0-9]+(?:[.-][a-z0-9]+)*`)

// coreName returns the first forbidden name in a line of core Markdown, or "".
func coreName(line string) string {
	for _, tok := range nameToken.FindAllString(strings.ToLower(strings.ReplaceAll(line, "_", " ")), -1) {
		dots := strings.Split(tok, ".")
		for i, part := range dots {
			if i+1 < len(dots) && slices.Contains(coreNames, part+"."+dots[i+1]) {
				return part + "." + dots[i+1]
			}
			for _, word := range strings.Split(part, "-") {
				if slices.Contains(coreNames, word) {
					return word
				}
			}
			if slices.Contains(coreNames, part) {
				return part
			}
			if strings.HasPrefix(part, "do-") && !slices.ContainsFunc(englishDo, func(w string) bool { return part == w || strings.HasPrefix(part, w+"-") }) {
				return part
			}
		}
	}
	return ""
}

// coreNameExceptions are core files allowed to name tools until a later change moves them out.
var coreNameExceptions = map[string]bool{
	"global/commands/state-docs.md": true,
}

func TestCoreNamesNoPersonalTools(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(filepath.Join(root, "global"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if coreNameExceptions[rel] {
			return nil
		}
		for i, line := range strings.Split(readString(t, path), "\n") {
			if m := coreName(line); m != "" {
				t.Errorf("%s:%d names %q; move it to personal config or say it generically", rel, i+1, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCoreNamesCatchesAName(t *testing.T) {
	for _, line := range []string{"Use the `tuxedo` CLI.", "Ask Codex.", "Run codex.", "Use claude.", "Run omp.", "Use CODEX_HOME for configuration.", "see `do-commit`", "see do-commit", "Claude reads it", "Read `CLAUDE.md` before editing.", "Use https://api.openai.com/v1 for requests.", "~~~sh\ncodegraph index", "Run ``ecko start``.", "Track work in `todo.txt`.", "Use the do-not-use-claude label.", "Track work in todo.txt.md.", "Use skills.do-commit."} {
		if coreName(line) == "" {
			t.Errorf("missed a name in %q", line)
		}
	}
	for _, line := range []string{"Follow the project's version-control process.", "a recoverable delete", "forget nothing", "Use a do-while loop.", "Use a `do-while` loop.", "Preserve the `do-not-delete` marker.", "- [ ] Recall earlier decisions.", "forge ahead", "Cursor position must remain stable.", "Prefer a do-it-yourself approach.", "Avoid do-or-die deadlines.", "Follow [DOX](docs/agents/dox.md).", "Keep a todo list.", "Allow a do-over after a failed attempt.", "a do-gooder"} {
		if m := coreName(line); m != "" {
			t.Errorf("flagged %q in %q", m, line)
		}
	}
}
