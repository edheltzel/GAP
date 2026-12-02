package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerRetainsDisplacedFilesAndRejectsLateCreation(t *testing.T) {
	a, base := mcpReadFixture(t)
	dir := filepath.Join(base, "scratch")
	os.Mkdir(dir, 0700)
	target := filepath.Join(a.Project.Root, "skill")
	write(t, target, "user edit")
	src := filepath.Join(dir, "source")
	write(t, src, "locked content")
	plan := gapMutationPlan{}
	changes := gapChanges{plan: &plan, scratch: dir, targets: map[string]bool{}}
	if e := changes.add(t.Context(), "install", a.Project.Root, target, src, true); e != nil {
		t.Fatal(e)
	}
	if _, e := plan.Steps[0].Apply(t.Context()); e != nil {
		t.Fatal(e)
	}
	matches, e := filepath.Glob(filepath.Join(a.Project.Root, ".gap", "recovery", "mcp", "*", "skill"))
	if e != nil || len(matches) != 1 || readString(t, matches[0]) != "user edit" {
		t.Fatal(matches, e)
	}
	target = filepath.Join(a.Project.Root, "late")
	if e := changes.add(t.Context(), "late-create", a.Project.Root, target, src, false); e != nil {
		t.Fatal(e)
	}
	old := gapMoveExclusive
	defer func() { gapMoveExclusive = old }()
	gapMoveExclusive = func(from int, x string, to int, y string) error {
		write(t, target, "new user file")
		return old(from, x, to, y)
	}
	if _, e := plan.Steps[1].Apply(t.Context()); e == nil || readString(t, target) != "new user file" {
		t.Fatal(e)
	}
}

func TestMCPServerExchangePreservesLateEdit(t *testing.T) {
	a, base := mcpReadFixture(t)
	target := filepath.Join(a.Project.Root, "config")
	write(t, target, "registered")
	p := gapMutationPlan{}
	changes := gapChanges{plan: &p, scratch: base, targets: map[string]bool{}}
	if e := changes.file(t.Context(), "config", a.Project.Root, target, "replacement", true); e != nil {
		t.Fatal(e)
	}
	swap := gapSwap
	t.Cleanup(func() { gapSwap = swap })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	called := false
	gapSwap = func(from int, x string, to int, y string) error {
		if !called {
			called = true
			if readString(t, target) != "registered" {
				t.Fatal("inventory not continuously readable")
			}
			write(t, target, "updated registration")
			cancel()
		}
		return swap(from, x, to, y)
	}
	p.Expected = "initial"
	p.Digest = func() (string, error) {
		if called {
			return "", errors.New("cannot establish after-state")
		}
		return "initial", nil
	}
	receipt := executeGapMutation(ctx, gapMutationRequest{Home: a.Project.Home, Allowed: true, Confirm: true, ID: "exchange-acceptance-01", Operation: "sync"}, func(context.Context) (gapMutationPlan, error) { return p, nil })
	paths, e := filepath.Glob(filepath.Join(a.Project.Root, ".gap", "recovery", "mcp", "*", "config"))
	if e != nil || len(paths) != 1 {
		t.Fatal(paths, e)
	}
	rel, _ := filepath.Rel(a.Project.Root, paths[0])
	if !called || receipt.State != "unknown" || !strings.Contains(receipt.Message, rel) || readString(t, target) != "updated registration" {
		t.Fatal(called, receipt, readString(t, target))
	}
}

func TestMCPServerDetectsOutOfPlanConfigWrites(t *testing.T) {
	a, _ := mcpReadFixture(t)
	p := a.Project
	inputs, e := p.inputSnapshot()
	if e != nil {
		t.Fatal(e)
	}
	r := executeGapMutation(t.Context(), gapMutationRequest{Home: p.Home, Project: p.Root, Profile: p.Profile, Allowed: true, Confirm: true, ID: "state-123456789012", Operation: "sync"}, func(ctx context.Context) (gapMutationPlan, error) {
		return gapMutationPlan{Inputs: inputs, Expected: inputs.hash(), Digest: p.digest, Steps: []gapMutationStep{{"store", func(context.Context) (bool, error) {
			write(t, projectConfigFile(p.Root), "profile = \"crew\"")
			return true, nil
		}}, {"unexpected", func(context.Context) (bool, error) { t.Fatal("applied stale plan"); return false, nil }}}, Result: func() (json.RawMessage, error) { return nil, errors.New("must not finalize") }}, nil
	})
	if r.State != "partial" || len(r.Remaining) != 1 || r.Remaining[0] != "unexpected" {
		t.Fatal(r)
	}
}
