package main

import (
	"os"
	"path/filepath"
	"strings"
)

// policyBuild is the policy body every consumer publishes, and the sources it was built from.
type policyBuild struct {
	body    string
	sources []string
}

// effectivePolicy is the only builder of published policy bytes: sync, status, Codex and MCP apply all use it.
// read returns a repo file by its slash path; docs is the absolute folder policy links point at. It writes nothing.
func effectivePolicy(read func(rel string) ([]byte, error), docs string) (policyBuild, error) {
	const core = "global/AGENTS.md"
	raw, err := read(core)
	if err != nil {
		return policyBuild{}, err
	}
	return policyBuild{body: adaptDocs(string(raw), docs), sources: []string{core}}, nil
}

func repoReader(root string) func(string) ([]byte, error) {
	return func(rel string) ([]byte, error) { return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) }
}

// policyFor is a built body as one harness file holds it without markers; Cursor needs its front matter.
func policyFor(body string, cursor bool) string {
	if cursor {
		return cursorFront + body
	}
	return body
}

func adaptDocs(source, docs string) string {
	text := strings.ReplaceAll(source, "](docs/agents/", "]("+docs+"/")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}
