package main

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// coreNames are tools, harnesses, models, providers and people that GAP core must not name: core is a policy any
// user can adopt, and those choices belong in a personal config or a project's AGENTS.md.
var coreNames = regexp.MustCompile(`(?i:\b(claude|codex|empryo|jcode|grok|gemini|gpt|openai|anthropic|tuxedo|todo\.txt|edheltzel|do-skills|do-[a-z]+|nessa|context7|codegraph|ecko|gitbutler)\b)|\b(OMP|Cursor|Atlas|captain|Muse|Stow)\b|\b(Recall|Forge)\b(?: CLI| MCP|'s)`)

// coreNameWords are English compounds the do-<skill> pattern would otherwise flag.
var coreNameWords = map[string]bool{"do-while": true, "do-not": true, "do-nothing": true}

func coreName(line string) string {
	for _, m := range coreNames.FindAllString(line, -1) {
		if !coreNameWords[strings.ToLower(m)] {
			return m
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
	for _, line := range []string{"Use the `tuxedo` CLI.", "Ask Codex.", "Run codex.", "Use claude.", "see do-commit", "Claude reads it", "the Recall CLI"} {
		if coreName(line) == "" {
			t.Errorf("missed a name in %q", line)
		}
	}
	for _, line := range []string{"Follow the project's version-control process.", "a recoverable delete", "forget nothing", "Use a do-while loop.", "Preserve the do-not-delete marker.", "Recall earlier decisions.", "forge ahead", "move the text cursor", "a muse of fire"} {
		if m := coreName(line); m != "" {
			t.Errorf("flagged %q in %q", m, line)
		}
	}
}
