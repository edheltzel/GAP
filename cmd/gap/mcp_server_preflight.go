package main

import "slices"

type gapHookIdentity struct{ Package, Name, Tree, Command string }

func preflightGapHooks(operator, opted, required bool, hooks []gapHookIdentity, approved map[gapHookIdentity]bool) ([]gapHookIdentity, error) {
	if opted && !operator {
		return nil, &axiError{Code: "HOOKS_DISABLED", Message: "The operator has not enabled hooks."}
	}
	if !opted {
		if required && len(hooks) > 0 {
			return nil, &axiError{Code: "HOOK_APPROVAL_REQUIRED", Message: "The selected operation requires a hook."}
		}
		return nil, nil
	}
	for _, h := range hooks {
		if !isHexLen(h.Tree, 40) || h.Command == "" || !approved[h] {
			return nil, &axiError{Code: codeUntrusted, Message: "A selected hook has no approval for its exact content."}
		}
	}
	return slices.Clone(hooks), nil
}
