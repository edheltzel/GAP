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
// user can adopt, and those choices belong in a personal config or a project's AGENTS.md. Names in coreNames
// count anywhere, in any case. Names in coreWordNames are also ordinary English words, so they count only in
// code (inside backticks or a link target, or as part of a path or an identifier), or capitalized in the middle
// of a sentence, where they read as a product name.
var (
	coreNames     = []string{"claude", "codex", "omp", "empryo", "jcode", "grok", "gemini", "gpt", "openai", "anthropic", "tuxedo", "edheltzel", "nessa", "context7", "codegraph", "ecko", "gitbutler", "do-skills"}
	coreWordNames = []string{"cursor", "atlas", "muse", "recall", "forge", "stow", "captain", "todo.txt"}
	codeSpan      = regexp.MustCompile("`[^`]*`|\\]\\([^)]*\\)")
	nameToken     = regexp.MustCompile(`[A-Za-z0-9.]+(?:-[A-Za-z0-9.]+)*`)
	capitalWord   = regexp.MustCompile(`\b[A-Z][a-z]+\b`)
)

// englishDo reports whether a do- token is an English compound such as do-while, not a skill name.
func englishDo(tok string) bool {
	for _, w := range []string{"do-while", "do-not", "do-nothing", "do-it-yourself", "do-or-die"} {
		if tok == w || strings.HasPrefix(tok, w+"-") {
			return true
		}
	}
	return false
}

// midSentence reports whether the word at i follows other text in the same sentence.
func midSentence(s string, i int) bool {
	before := strings.TrimRight(s[:i], " \t(\"'*_")
	before = strings.TrimLeft(before, " \t-*>#0123456789.")
	return before != "" && !strings.ContainsAny(before[len(before)-1:], ".!?:")
}

func nameTokens(s string) []string {
	var out []string
	for _, tok := range nameToken.FindAllString(strings.ReplaceAll(s, "_", " "), -1) {
		tok = strings.ToLower(strings.Trim(tok, "."))
		out = append(out, tok)
		for _, part := range strings.FieldsFunc(tok, func(r rune) bool { return r == '.' || r == '-' && !strings.HasPrefix(tok, "do-") }) {
			if part != tok {
				out = append(out, part)
			}
		}
	}
	return out
}

// coreName returns the first forbidden name in a line of core Markdown, or "".
func coreName(line string) string {
	code := strings.Join(codeSpan.FindAllString(line, -1), " ")
	prose := codeSpan.ReplaceAllString(line, " ")
	for _, tok := range nameTokens(prose) {
		if slices.Contains(coreNames, tok) {
			return tok
		}
	}
	for _, loc := range capitalWord.FindAllStringIndex(prose, -1) {
		if w := strings.ToLower(prose[loc[0]:loc[1]]); slices.Contains(coreWordNames, w) && midSentence(prose, loc[0]) {
			return w
		}
	}
	for _, tok := range nameTokens(code) {
		if slices.Contains(coreNames, tok) || slices.Contains(coreWordNames, tok) || strings.HasPrefix(tok, "do-") && !englishDo(tok) {
			return tok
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
		fence := false
		for i, line := range strings.Split(readString(t, path), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fence = !fence
				continue
			}
			if fence {
				line = "`" + strings.ReplaceAll(line, "`", " ") + "`"
			}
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
	for _, line := range []string{"Use the `tuxedo` CLI.", "Ask Codex.", "Run codex.", "Use claude.", "Run omp.", "Use CODEX_HOME for configuration.", "see `do-commit`", "Claude reads it", "Run `recall` first.", "Read `~/.cursor/rules`.", "Track work in `todo.txt`.", "Merge authority (Atlas / captain)", "Use the Recall CLI.", "Avoid using Cursor for this.", "Read `CLAUDE.md` before editing.", "Use https://api.openai.com/v1 for requests.", "`recall add decision`"} {
		if coreName(line) == "" {
			t.Errorf("missed a name in %q", line)
		}
	}
	for _, line := range []string{"Follow the project's version-control process.", "a recoverable delete", "forget nothing", "Use a do-while loop.", "Preserve the do-not-delete marker.", "Recall earlier decisions.", "forge ahead", "move the text cursor", "Cursor position must remain stable.", "a muse of fire", "Prefer a do-it-yourself approach.", "Avoid do-or-die deadlines.", "Follow [DOX](docs/agents/dox.md).", "- Recall what was settled.", "Note: Cursor keys move it.", "Use a `do-while` loop.", "Preserve the `do-not-delete` marker."} {
		if m := coreName(line); m != "" {
			t.Errorf("flagged %q in %q", m, line)
		}
	}
}
