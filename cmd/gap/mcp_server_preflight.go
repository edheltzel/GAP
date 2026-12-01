package main

func gapHookDenied(id string) error {
	return &axiError{Code: codeUntrusted, Message: id + ": hook approval not available in M2"}
}
func preflightGapHooks(operator, opted, required bool, id string) error {
	if id != "" && (required || opted) {
		return gapHookDenied(id)
	}
	if opted && !operator {
		return &axiError{Code: "HOOKS_DISABLED", Message: "The operator has not enabled hook requests."}
	}
	return nil
}
