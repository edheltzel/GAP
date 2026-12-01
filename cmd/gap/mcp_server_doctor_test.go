package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestMCPServerDoctorBuiltins(t *testing.T) {
	app, base := mcpReadFixture(t)
	req := gapMutationRequest{Allowed: true, Confirm: true, Home: app.Project.Home, Project: app.Project.Root, Profile: app.Project.Profile, Source: app.Project.Source, Operation: "doctor", ID: "doctor-1234567890"}
	before := mcpFixtureTree(t, base)
	plan, err := app.doctor(t.Context(), nil, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 0 || plan.Expected == "" {
		t.Fatal("unexpected hook or missing digest")
	}
	after := mcpFixtureTree(t, base)
	if len(before) != len(after) {
		t.Fatal("doctor preflight wrote to fixture")
	}
	r := executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) { return plan, nil })
	if r.State != "committed" || r.Mutated {
		t.Fatal(r)
	}
	var data struct {
		Checks []gapFields
		Hooks  []gapFields
	}
	if json.Unmarshal(r.Data, &data) != nil || len(data.Checks) == 0 || data.Hooks == nil {
		t.Fatal(string(r.Data))
	}
	req.ID = "doctor-1234567891"
	write(t, filepath.Join(app.Project.Source, "gap.toml"), "schema = \"2\"\n")
	r = executeGapMutation(t.Context(), req, func(context.Context) (gapMutationPlan, error) { return plan, nil })
	if r.State != "not_started" || r.Code != "MUTATION_CONFLICT" {
		t.Fatal(r)
	}
	if _, err := app.doctor(t.Context(), []string{"missing"}, false, false, nil); err == nil {
		t.Fatal("unknown package allowed")
	}
	_, err = app.doctor(t.Context(), nil, false, true, nil)
	var a *axiError
	if !errors.As(err, &a) || a.Code != "HOOKS_DISABLED" {
		t.Fatal(err)
	}
}
