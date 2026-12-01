package main

import (
	"errors"
	"os"

	"github.com/spf13/cobra"
)

var errGapMutationBusy = errors.New("another GAP mutation is active")
var errGapLockUnavailable = errors.New("mutation locking is unavailable on this platform")

func lockLocalMutation(home string) (func(), error) {
	release, err := lockGapMutations(home)
	if errors.Is(err, errGapLockUnavailable) {
		return func() {}, nil
	}
	return release, err
}

func guardLocalMutation(cmd *cobra.Command) {
	run := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Name() == "add" && addWantsHelp(args) {
			return run(cmd, args)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		if release, inherited := takeTUILock(home); inherited {
			defer release()
			return run(cmd, args)
		}
		release, err := lockLocalMutation(home)
		if err != nil {
			return err
		}
		defer release()
		return run(cmd, args)
	}
}
