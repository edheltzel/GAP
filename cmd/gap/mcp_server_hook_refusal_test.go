package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPServerRefusesHookBeforeAnyWrite(t *testing.T) {
	a, base := mcpReadFixture(t)
	write(t, filepath.Join(a.Project.Source, "gap.toml"), `schema = "2"
[components.fixture]
repo = "github.com/example/fixture"
ref = "master"
doctor = "fixture-doctor"
install = "fixture-install"
`)
	write(t, userConfigFile(a.Project.Home), "[trust]\nrepos = [\"example/*\"]\n")
	before := mcpFixtureTree(t, base)
	for _, op := range []string{"doctor", "sync", "update"} {
		req := gapMutationRequest{Home: a.Project.Home, Source: a.Project.Source, Project: a.Project.Root, Profile: a.Project.Profile, Allowed: true, Confirm: true, Operation: op, ID: "no-hooks-1234567890"}
		r := executeGapMutation(t.Context(), req, func(ctx context.Context) (gapMutationPlan, error) {
			if op == "doctor" {
				return a.doctor(ctx, []string{"fixture"}, true, true)
			}
			in := gapManageInput{Operation: op, RunHooks: true}
			if op == "sync" {
				in.Only = []string{"fixture"}
			} else {
				in.PackageID = "fixture"
			}
			return a.manage(ctx, in, true)
		})
		if r.State != "not_started" || r.Mutated || r.Code != codeUntrusted || !strings.Contains(r.Message, "fixture: hook approval not available in M2") {
			t.Errorf("%s: %+v", op, r)
		}
		if !reflect.DeepEqual(before, mcpFixtureTree(t, base)) {
			t.Fatal("refusal wrote a file")
		}
	}
}
