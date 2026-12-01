package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
)

func (a gapReadApp) manage(ctx context.Context, in gapManageInput, allowHooks bool) (gapMutationPlan, error) {
	p := a.Project
	plan := gapMutationPlan{Digest: p.digest}
	var err error
	plan.Inputs, err = p.inputSnapshot()
	plan.Expected = plan.Inputs.hash()
	plan.Transitions = map[string][2]string{}
	if err != nil {
		return plan, err
	}
	sel, err := a.selectManage(ctx, in)
	if err != nil {
		return plan, err
	}
	state, err := readState(p.Home)
	if err != nil {
		return plan, err
	}
	for _, id := range sel.IDs {
		c := sel.Config.Components[id]
		pin := sel.Lock.Components[id]
		entry := state.Components[id]
		_, command := installHook(c, entry)
		if in.Operation != "restore" && command != "" && (pin.Commit == "" || entry.Installed != pin.Commit) {
			return plan, gapHookDenied(id)
		}
	}

	scratch, err := os.MkdirTemp("", "gap-mcp-plan-")
	if err != nil {
		return plan, err
	}
	plan.Cleanup = func() { os.RemoveAll(scratch) }
	err = a.planSelected(ctx, &plan, canonicalRoot(scratch), sel, in)
	if err != nil {
		return plan, err
	}
	if err := preflightGapHooks(allowHooks, in.RunHooks, false, ""); err != nil {
		return plan, err
	}
	plan.Result = func() (json.RawMessage, error) {
		return json.Marshal(gapFields{"action": in.Operation, "affected_packages": slices.DeleteFunc(slices.Clone(sel.IDs), func(id string) bool { return id == "policy" }), "summary": "Selected steps completed. Displaced files are retained under .gap/recovery/mcp in the affected root."})
	}
	return plan, nil
}
