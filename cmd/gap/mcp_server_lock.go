package main

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/spf13/cobra"
)

var errGapMutationBusy = errors.New("another GAP mutation is active")
var errGapLockUnavailable = errors.New("mutation locking is unavailable on this platform")

func waitMutationLock[T any](ctx context.Context, try func() (T, error)) (T, error) {
	lock, err := try()
	if !errors.Is(err, errGapMutationBusy) {
		return lock, err
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	limit := time.NewTimer(3 * time.Second)
	defer limit.Stop()
	for {
		select {
		case <-ctx.Done():
			return lock, ctx.Err()
		case <-limit.C:
			return lock, errGapMutationBusy
		case <-tick.C:
			if err = ctx.Err(); err != nil {
				return lock, err
			}
			lock, err = try()
			if !errors.Is(err, errGapMutationBusy) {
				return lock, err
			}
		}
	}
}

func lockGapMutations(home string) (func(), error) {
	release, err := waitMutationLock(context.Background(), func() (func(), error) { return tryLockGapMutations(home) })
	if err != nil {
		return nil, err
	}
	if err := recoverRefSave(home); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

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
		acquire := lockLocalMutation
		if cmd.Name() == "update" && cmd.Flags().Changed("tui-to-ref") {
			acquire = lockGapMutations
		}
		release, err := acquire(home)
		if err != nil {
			return err
		}
		defer release()
		return run(cmd, args)
	}
}
