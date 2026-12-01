//go:build !unix

package main

import (
	"os"
	"syscall"
)

var terminationSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

func restoreOnSignal(*progressBar) {}
