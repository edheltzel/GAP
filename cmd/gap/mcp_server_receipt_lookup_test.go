package main

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMCPServerNoWriteLookupFailureStaysIO(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(home, ".gap", "mcp", "operations"), "not a directory")
	req := gapMutationRequest{Home: home, Operation: "update", ID: "lookup-failure-no-write", Allowed: true, Confirm: true}
	r := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
		t.Fatal("preflight ran without a readable journal")
		return gapMutationPlan{}, nil
	})
	if r.State != "not_started" || r.Code != codeIO || r.Manual || !r.RetrySafe {
		t.Fatalf("lookup failure latched uncertainty: %+v", r)
	}
	again := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
		t.Fatal("retry still blocked")
		return gapMutationPlan{}, nil
	})
	if again.State != "not_started" || again.Code != codeIO || again.Manual {
		t.Fatalf("lookup failure stayed latched: %+v", again)
	}
}
