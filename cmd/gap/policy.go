package main

import (
	"os"
	"path/filepath"
	"strings"
)

// policyBuild is the policy body every consumer publishes, and the sources it was built from.
type policyBuild struct {
	body, core, personal string
	coreSHA              string
	sources              []string
}

// policyInput is what one consumer builds from: read returns a core repo file by its slash path,
// docs is the absolute folder core links point at, and personal is the resolved personal layer.
type policyInput struct {
	read     func(rel string) ([]byte, error)
	docs     string
	personal personalPolicy
}

// effectivePolicy is the only builder of published policy bytes: sync, status, Codex, MCP apply and policy show all use it.
// It writes nothing. With no personal layer the body is the adapted core alone.
func effectivePolicy(in policyInput) (policyBuild, error) {
	const core = "global/AGENTS.md"
	raw, err := in.read(core)
	if err != nil {
		return policyBuild{}, err
	}
	adapted := adaptDocs(string(raw), in.docs)
	b := policyBuild{body: adapted, core: adapted, coreSHA: digest(string(raw)), sources: []string{core}}
	if in.personal.enabled() {
		b.personal = personalFragment(in.personal)
		b.body += "\n" + b.personal
		b.sources = append(b.sources, in.personal.entryPath())
	}
	return b, nil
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
