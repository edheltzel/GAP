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
	plan.Expected, err = p.digest()
	if err != nil {
		return plan, err
	}
	sel, err := a.selectManage(ctx, in)
	if err != nil {
		return plan, err
	}
	for _, id := range sel.IDs {
		c := sel.Config.Components[id]
		if (in.Operation == "sync" || in.Operation == "update" || in.Operation == "add") && (c.Install != "" || c.Update != "") {
			return plan, gapHookDenied(id)
		}
	}
	if err := preflightGapHooks(allowHooks, in.RunHooks, false, ""); err != nil {
		return plan, err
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
	plan.Result = func() (json.RawMessage, error) {
		return json.Marshal(gapFields{"action": in.Operation, "affected_packages": slices.DeleteFunc(slices.Clone(sel.IDs), func(id string) bool { return id == "policy" }), "summary": "Selected steps completed."})
	}
	return plan, nil
}
