package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const approvedSetupBlock = "```bash\ngap policy init --dry-run   # list what it would create\ngap policy init             # copy the starter into ~/.config/gap\n```\n"

var (
	fenceLine    = regexp.MustCompile("(?m)^ {0,3}(```|~~~)")
	indentedCode = regexp.MustCompile("(?m)^[ \t]+\\S")
)

// setupDocProblems lists every code block in a setup doc other than the approved one: the manual fallback is
// written steps, so a fence of either kind, or any line that starts with whitespace, fails.
func setupDocProblems(text string, approved string) []string {
	var out []string
	rest := text
	if approved != "" {
		if strings.Count(rest, approved) != 1 {
			out = append(out, "the approved gap policy init block is missing or repeated")
		}
		rest = strings.Replace(rest, approved, "", 1)
	}
	for _, m := range fenceLine.FindAllString(rest, -1) {
		out = append(out, "code fence "+strings.TrimSpace(m))
	}
	for _, m := range indentedCode.FindAllString(rest, -1) {
		out = append(out, "indented code "+strings.TrimSpace(m))
	}
	return out
}

func TestPolicySetupDocsHaveNoFallbackScript(t *testing.T) {
	readme := readString(t, filepath.Join("..", "..", "README.md"))
	_, section, ok := strings.Cut(readme, "\n## Set up a personal config\n")
	if !ok {
		t.Fatal("README has no Set up a personal config section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for name, doc := range map[string]struct{ text, approved string }{
		"README.md (Set up a personal config)": {section, approvedSetupBlock},
		"templates/personal-config/README.md":  {readString(t, filepath.Join("..", "..", "templates", "personal-config", "README.md")), ""},
		"templates/AGENTS.md":                  {readString(t, filepath.Join("..", "..", "templates", "AGENTS.md")), ""},
	} {
		for _, p := range setupDocProblems(doc.text, doc.approved) {
			t.Errorf("%s: %s; write the fallback as steps", name, p)
		}
	}
	if !strings.Contains(section, "Without the command, do the same by hand:") {
		t.Error("the README no longer describes the manual steps")
	}
}

// Each runnable fallback form a review found passing the earlier guard fails now.
func TestSetupDocProblemsCatchesEveryCodeForm(t *testing.T) {
	for name, text := range map[string]string{
		"tilde fence":          "~~~sh\ncp -R x y\n~~~\n",
		"chained gap command":  "```bash\ngap source && echo extra\n```\n",
		"bare echo":            "```bash\necho hi\n```\n",
		"indented code":        "steps:\n\n    cp -R x y\n",
		"five-space code":      "steps:\n\n     echo extra\n",
		"tab and spaces code":  "steps:\n\n\t  echo extra\n",
		"space then tab code":  "steps:\n\n \techo extra\n",
		"two-space line":       "steps:\n\n  echo extra\n",
		"second approved copy": approvedSetupBlock + approvedSetupBlock,
		"edited approved":      strings.Replace(approvedSetupBlock, "--dry-run", "--dry-run; rm -rf x", 1),
	} {
		if name != "second approved copy" && name != "edited approved" {
			text = approvedSetupBlock + "\n" + text
		}
		if p := setupDocProblems(text, approvedSetupBlock); len(p) == 0 {
			t.Errorf("%s passed", name)
		}
	}
	if p := setupDocProblems("Intro.\n\n"+approvedSetupBlock+"\n1. Make the folder.\n", approvedSetupBlock); len(p) != 0 {
		t.Errorf("the approved section failed: %v", p)
	}
}
