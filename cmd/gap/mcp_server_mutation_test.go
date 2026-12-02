package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMCPServerUnreadableJournalDuringRefSave(t *testing.T) {
	home := refWriterFixture(t)
	if err := os.Mkdir(refSavePath(home), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".gap", "mcp", "operations"), "not a directory")
	req := gapMutationRequest{Home: home, Operation: "update", ID: "blocked-receipt-lookup", Allowed: true, Confirm: true}
	r := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
		t.Fatal("preflight ran without checking the receipt")
		return gapMutationPlan{}, nil
	})
	if r.State != "unknown" || !r.Manual || r.RetrySafe || !strings.Contains(r.Message, "Reopen gap tui") {
		t.Fatalf("lost recovery guidance: %+v", r)
	}
}

func TestMCPServerMutationLifecycle(t *testing.T) {
	for _, action := range []string{"sync", "update", "add", "restore", "doctor"} {
		for _, fault := range []string{"preflight", "before", "after", "during", "success"} {
			t.Run(action+"/"+fault, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("HOME", home)
				req := gapMutationRequest{Home: home, Project: t.TempDir(), Profile: "project", Operation: action, ID: "request-1234567890", Confirm: true, Allowed: true, Args: map[string]any{"package_id": "fixture"}}
				calls := 0
				stop := errors.New("injected")
				plan := func(ctx context.Context) (gapMutationPlan, error) {
					if fault == "preflight" {
						return gapMutationPlan{}, stop
					}
					return gapMutationPlan{Expected: "state-digest", Digest: func() (string, error) { return "state-digest", nil }, Steps: []gapMutationStep{{Name: "first", Apply: func(context.Context) (bool, error) {
						calls++
						if fault == "before" {
							return false, stop
						}
						return true, nil
					}}, {Name: "second", Apply: func(context.Context) (bool, error) {
						calls++
						switch fault {
						case "after":
							return false, stop
						case "during":
							return false, errMutationUncertain
						}
						return true, nil
					}}}}, nil
				}
				got := executeGapMutation(t.Context(), req, plan)
				state := map[string]string{"preflight": "not_started", "before": "not_started", "after": "partial", "during": "unknown", "success": "committed"}[fault]
				if got.State != state || got.Mutated != (state == "partial" || state == "unknown" || state == "committed") {
					t.Fatalf("receipt: %+v", got)
				}
				if state == "partial" || state == "unknown" {
					if !got.Manual || got.RetrySafe || !slices.Equal(got.Completed, []string{"first"}) || !slices.Equal(got.Remaining, []string{"second"}) {
						t.Fatalf("unsafe recovery %+v", got)
					}
				}
				p := filepath.Join(home, ".gap", "mcp", "operations", gapReceiptName(req.ID))
				st, err := os.Stat(p)
				if fault == "preflight" {
					if !os.IsNotExist(err) || calls != 0 {
						t.Fatal(st, calls)
					}
					return
				}
				if err != nil || st.Mode().Perm() != 0600 {
					t.Fatal(st, err)
				}
				denyPlan := func(context.Context) (gapMutationPlan, error) {
					t.Fatal("duplicate executed")
					return gapMutationPlan{}, nil
				}
				if err := os.MkdirAll(refSavePath(home), 0700); err != nil {
					t.Fatal(err)
				}
				replay := executeGapMutation(t.Context(), req, denyPlan)
				if replay.State != state || replay.Mutated != got.Mutated || replay.Code != got.Code || replay.RetrySafe != got.RetrySafe || replay.Manual != got.Manual || !slices.Equal(replay.Completed, got.Completed) || !slices.Equal(replay.Remaining, got.Remaining) {
					t.Fatal(replay)
				}
				req.Args = map[string]any{"package_id": "other"}
				if conflict := executeGapMutation(t.Context(), req, denyPlan); conflict.Code != "IDEMPOTENCY_CONFLICT" {
					t.Fatal(conflict)
				}
			})
		}
	}
}

func TestMCPServerMutationGates(t *testing.T) {
	for _, gate := range []string{"permission", "confirmation", "key", "operation", "cancel", "lock"} {
		t.Run(gate, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			req := gapMutationRequest{Home: home, Project: home, ID: "request-1234567890", Operation: "sync", Allowed: true, Confirm: true}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch gate {
			case "permission":
				req.Allowed = false
			case "confirmation":
				req.Confirm = false
			case "key":
				req.ID = "../escaped"
			case "operation":
				req.Operation = "remove"
			case "cancel":
				cancel()
			case "lock":
				release, err := lockGapMutations(home)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			got := executeGapMutation(ctx, req, func(context.Context) (gapMutationPlan, error) {
				t.Fatal("gate bypassed")
				return gapMutationPlan{}, nil
			})
			if got.Mutated || got.State != "not_started" || got.Code == "" {
				t.Fatal(got)
			}
			if _, err := os.Stat(filepath.Join(home, ".gap", "mcp")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}

func TestMCPServerMutationSurvivesExit(t *testing.T) {
	home := os.Getenv("GAP_RECEIPT_TEST_HOME")
	child := home != ""
	if !child {
		home = t.TempDir()
		t.Setenv("HOME", home)
	}
	req := gapMutationRequest{Home: home, Project: home, Profile: "project", Operation: "restore", ID: "restart-1234567890", Confirm: true, Allowed: true, Args: map[string]any{"marker": "secret-not-for-disk"}}
	if child {
		executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
			return gapMutationPlan{Expected: "digest", Digest: func() (string, error) { return "digest", nil }, Steps: []gapMutationStep{{Name: "step", Apply: func(context.Context) (bool, error) { os.Exit(17); return false, nil }}}}, nil
		})
		t.Fatal("did not exercise crash")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPServerMutationSurvivesExit$")
	cmd.Env = append(os.Environ(), "GAP_RECEIPT_TEST_HOME="+home)
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 17 {
		t.Fatal(err)
	}
	got := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
		t.Fatal("restarted an interrupted step")
		return gapMutationPlan{}, nil
	})
	if got.State != "unknown" || !got.Manual || got.RetrySafe {
		t.Fatal(got)
	}
	b, err := os.ReadFile(filepath.Join(home, ".gap", "mcp", "operations", gapReceiptName(req.ID)))
	if err != nil || !json.Valid(b) || strings.Contains(string(b), "secret-not-for-disk") {
		t.Fatal(err, string(b))
	}
}

func TestMCPServerMutationDetectsPreflightDrift(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	n := 0
	req := gapMutationRequest{Home: home, Project: home, Profile: "machine", Operation: "sync", ID: "digest-1234567890", Confirm: true, Allowed: true}
	got := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) {
		return gapMutationPlan{Expected: "before", Digest: func() (string, error) {
			n++
			if n == 1 {
				return "before", nil
			}
			return "changed", nil
		}, Steps: []gapMutationStep{{Name: "write", Apply: func(context.Context) (bool, error) { t.Fatal("stale plan ran"); return true, nil }}}}, nil
	})
	if got.State != "not_started" || got.Code != "MUTATION_CONFLICT" || got.Mutated {
		t.Fatal(got)
	}
}
