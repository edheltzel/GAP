//go:build !unix

package main

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func foregroundGroup(*exec.Cmd) (func() error, error) { return func() error { return nil }, nil }

func waitForeground(cmd *exec.Cmd) error { return cmd.Run() }

func ownGroup(*exec.Cmd) {}

func interruptGroup(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	term := p.Signal(syscall.SIGTERM)
	intr := p.Signal(os.Interrupt)
	if term != nil {
		return intr
	}
	return term
}

func killGroup(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Kill() == nil
}

func groupGone(int, time.Duration) bool    { return true }
func groupSettled(int, time.Duration) bool { return true }
func confirmedZombieGroup(int) bool        { return false }

var runOnPty = func(*childCmd, int) ([]byte, error, bool) { return nil, nil, false }
