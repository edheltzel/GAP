package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMCPServerHookPreflight(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	h := gapHookIdentity{Package: "fixture", Name: "doctor", Tree: strings.Repeat("a", 40), Command: "fixture-doctor"}
	second := h
	second.Name = "install"
	second.Command = "fixture-install"
	snapshot := map[gapHookIdentity]bool{h: true, second: true}
	for _, tc := range []struct {
		name                              string
		operator, opted, required, change bool
		code                              string
	}{{"skipped", false, false, false, false, ""}, {"installer", true, false, true, false, "HOOK_APPROVAL_REQUIRED"}, {"permission", false, true, true, false, "HOOKS_DISABLED"}, {"changed", true, true, true, true, "UNTRUSTED_HOOK"}, {"approved", true, true, true, false, ""}} {
		t.Run(tc.name, func(t *testing.T) {
			hooks := []gapHookIdentity{h, second}
			if tc.change {
				hooks[1].Tree = strings.Repeat("b", 40)
			}
			approved, err := preflightGapHooks(tc.operator, tc.opted, tc.required, hooks, snapshot)
			if tc.code != "" {
				var issue *axiError
				if !errors.As(err, &issue) || issue.Code != tc.code || len(approved) != 0 {
					t.Fatal(approved, err)
				}
				return
			}
			if err != nil || len(approved) > 0 != tc.opted {
				t.Fatal(approved, err)
			}
		})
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
