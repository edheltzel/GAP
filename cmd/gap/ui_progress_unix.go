//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

var terminationSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

func restoreOnSignal(p *progressBar) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, terminationSignals...)
	p.signalsDone = make(chan struct{})
	go func() {
		defer close(p.signalsDone)
		defer signal.Stop(sigs)
		select {
		case sig := <-sigs:
			p.stopTerminal()
			signal.Stop(sigs)
			if s, ok := sig.(syscall.Signal); ok {
				syscall.Kill(os.Getpid(), s)
			}
		case <-p.quit:
		}
	}()
}
