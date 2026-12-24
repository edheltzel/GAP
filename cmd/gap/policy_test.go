package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEffectivePolicyGoldenPerHarness(t *testing.T) {
	repo := t.TempDir()
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "# Policy\n\nSee [DOX](docs/agents/dox.md) and [scout](docs/agents/scout.md#done).\nLast line")
	docs := filepath.Join(repo, "global", "docs", "agents")
	got, err := effectivePolicy(policyInput{read: repoReader(repo), docs: docs})
	if err != nil {
		t.Fatal(err)
	}
	body := "# Policy\n\nSee [DOX](" + docs + "/dox.md) and [scout](" + docs + "/scout.md#done).\nLast line\n"
	if got.body != body {
		t.Fatalf("body = %q, want %q", got.body, body)
	}
	if !slices.Equal(got.sources, []string{"global/AGENTS.md"}) {
		t.Fatalf("sources = %v", got.sources)
	}
	for _, h := range harnesses {
		want := body
		if h.name == "cursor" {
			want = "---\nalwaysApply: true\n---\n\n" + body
		}
		if payload := policyFor(got.body, h.cursor); payload != want {
			t.Errorf("%s: payload = %q, want %q", h.name, payload, want)
		}
	}
}

func TestEffectivePolicyMissingSourceKeepsNotExist(t *testing.T) {
	_, err := effectivePolicy(policyInput{read: repoReader(t.TempDir()), docs: "/docs"})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

// Every consumer (sync, status, Codex, MCP apply) must take its policy bytes from effectivePolicy.
func TestEffectivePolicyIsTheOnlyAdapter(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var callers []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, file, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == "adaptDocs" {
					callers = append(callers, file+":"+fn.Name.Name)
				}
				return true
			})
		}
	}
	if !slices.Equal(callers, []string{"policy.go:effectivePolicy"}) {
		t.Fatalf("adaptDocs is used by %v; only effectivePolicy may build policy bytes", callers)
	}
}
