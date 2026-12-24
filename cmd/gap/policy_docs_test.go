package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var fence = regexp.MustCompile("(?ms)^```[a-z]*\n(.*?)^```")

// The manual fallback for gap policy init is written steps, not a script to copy and run: every code block
// in the setup docs holds only gap commands.
func TestPolicySetupDocsHaveNoFallbackScript(t *testing.T) {
	readme := readString(t, filepath.Join("..", "..", "README.md"))
	_, section, ok := strings.Cut(readme, "\n## Set up a personal config\n")
	if !ok {
		t.Fatal("README has no Set up a personal config section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	docs := map[string]string{
		"README.md (Set up a personal config)": section,
		"templates/personal-config/README.md":  readString(t, filepath.Join("..", "..", "templates", "personal-config", "README.md")),
		"templates/AGENTS.md":                  readString(t, filepath.Join("..", "..", "templates", "AGENTS.md")),
	}
	for name, text := range docs {
		for _, block := range fence.FindAllStringSubmatch(text, -1) {
			for _, line := range strings.Split(strings.TrimSpace(block[1]), "\n") {
				if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "gap ") && !strings.HasPrefix(line, "#") {
					t.Errorf("%s: a code block holds a non-gap command %q; write the fallback as steps", name, line)
				}
			}
		}
	}
	if !strings.Contains(section, "Without the command, do the same by hand:") {
		t.Error("the README no longer describes the manual steps")
	}
}
