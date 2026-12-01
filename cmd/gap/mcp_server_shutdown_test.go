package main

import (
	"context"
	"testing"
)

func TestMCPServerShutdownWaitsForBoundary(t *testing.T) {
	a, _ := mcpReadFixture(t)
	s, e := newGapMCPService(a.Project, gapMCPServerOptions{AllowMutations: true})
	if e != nil {
		t.Fatal(e)
	}
	ctx, release, e := s.admit(t.Context(), "gap_manage")
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- s.stop(t.Context()) }()
	<-ctx.Done()
	if _, _, e := s.admit(t.Context(), "gap_list"); e == nil {
		t.Fatal("admitted during shutdown")
	}
	select {
	case <-done:
		t.Fatal("stopped during active step")
	default:
	}
	s.uncertain.Store(true)
	release()
	if e := <-done; e == nil {
		t.Fatal("unknown outcome reported clean shutdown")
	}
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, e := s.admit(expired, "gap_manage"); e == nil {
		t.Fatal("reopened admission")
	}
}
