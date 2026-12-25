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
var coreNames = regexp.MustCompile(`\b(Claude|Codex|OMP|Empryo|Cursor|jcode|Grok|Gemini|GPT|OpenAI|Anthropic|tuxedo|todo\.txt|Recall|Atlas|captain|edheltzel|Do-Skills|do-[a-z]+|Muse|Nessa|nessa|Context7|CodeGraph|codegraph|Ecko|Forge|Stow|GitButler)\b`)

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
			if m := coreNames.FindString(line); m != "" {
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
	for _, line := range []string{"Use the `tuxedo` CLI.", "Ask Codex.", "see do-commit", "Claude reads it"} {
		if coreNames.FindString(line) == "" {
			t.Errorf("missed a name in %q", line)
		}
	}
	for _, line := range []string{"Follow the project's version-control process.", "a recoverable delete", "forget nothing"} {
		if m := coreNames.FindString(line); m != "" {
			t.Errorf("flagged %q in %q", m, line)
		}
	}
}
