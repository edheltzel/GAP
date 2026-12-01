package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCPServerDeadlineKillsStoreProbe(t *testing.T) {
	a, _ := mcpReadFixture(t)
	root := t.TempDir()
	tree := strings.Repeat("a", 40)
	write(t, filepath.Join(a.Project.Source, "gap.toml"), "schema = \"2\"\n[components.test]\nrepo = \"github.com/example/test\"\nref = \"master\"\n")
	pin := lockEntryM1{Ref: "master", Commit: tree, Tree: tree}
	if err := writeLock(a.Project.Source, lockFile{Components: map[string]lockEntryM1{"test": pin}}); err != nil {
		t.Fatal(err)
	}
	dir := storePath(a.Project.Home, "test", tree)
	os.MkdirAll(filepath.Join(dir, ".git"), 0700)
	if err := os.WriteFile(filepath.Join(root, "git"), []byte("#!/bin/sh\n[ -z \"$GAP_MCP_TOKEN\" ] || exit 13\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("GAP_MCP_TOKEN", "never-forward")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := a.read(ctx, "status", "", "")
	if err == nil || ctx.Err() == nil || time.Since(start) > 3*time.Second {
		t.Fatal("store deadline not enforced", err)
	}
}

func TestMCPServerOversizeReceiptReplay(t *testing.T) {
	a, _ := mcpReadFixture(t)
	req := gapMutationRequest{Home: a.Project.Home, Project: a.Project.Root, Operation: "sync", Allowed: true, Confirm: true, ID: "large-1234567890"}
	r := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
		return gapMutationPlan{Expected: "d", Digest: func() (string, error) { return "d", nil }, Result: func() (json.RawMessage, error) { return json.Marshal(strings.Repeat("a", 2<<20)) }}, nil
	})
	if r.Code == "" || r.State == "unknown" {
		t.Fatal(r)
	}
	replay := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) { t.Fatal("replanned"); return gapMutationPlan{}, nil })
	if replay.State != r.State || replay.Code != r.Code {
		t.Fatal(replay)
	}
}

func TestMCPServerLockCoversCompletionAndRefChange(t *testing.T) {
	a, _ := mcpReadFixture(t)
	release, err := lockGapMutations(a.Project.Home)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, args := range [][]string{{"completion", "--install", "bash"}, {"update", "--tui-from-ref=master", "--tui-to-ref=new", "--", "demo"}} {
		c := rootCmd()
		c.SetArgs(args)
		if err := c.Execute(); !errors.Is(err, errGapMutationBusy) {
			t.Fatal(args, err)
		}
	}
}
