package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMCPServerHookPreflight(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		operator, opted, required bool
		pkg, code                 string
	}{{false, false, false, "fixture", ""}, {true, false, true, "fixture", codeUntrusted}, {false, true, true, "fixture", codeUntrusted}, {true, true, false, "fixture", codeUntrusted}, {true, true, false, "", ""}, {false, true, false, "", "HOOKS_DISABLED"}} {
		err := preflightGapHooks(tc.operator, tc.opted, tc.required, tc.pkg)
		if tc.code == "" {
			if err != nil {
				t.Fatal(err)
			}
			continue
		}
		var issue *axiError
		if !errors.As(err, &issue) || issue.Code != tc.code || !strings.Contains(issue.Message, tc.pkg) {
			t.Fatal(tc, err)
		}
	}
}

func TestMCPServerCancellationAtBoundary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := gapMutationRequest{Home: home, Project: home, Operation: "sync", Allowed: true, Confirm: true, ID: "cancel-1234567890"}
	got := executeGapMutation(ctx, req, func(context.Context) (gapMutationPlan, error) {
		return gapMutationPlan{Expected: "digest", Digest: func() (string, error) { return "digest", nil }, Steps: []gapMutationStep{{"first", func(context.Context) (bool, error) { cancel(); return true, nil }}, {"second", func(context.Context) (bool, error) { t.Fatal("ran after cancellation"); return true, nil }}}}, nil
	})
	if got.State != "partial" || !got.Mutated || !got.Manual || got.RetrySafe {
		t.Fatal(got)
	}
}
