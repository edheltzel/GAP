package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerLookupFailureKeepsCleanShutdown(t *testing.T) {
	a, _ := mcpReadFixture(t)
	home := a.Project.Home
	if err := os.MkdirAll(refSavePath(home), 0700); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(home, ".gap", "mcp", "operations")
	write(t, journal, "not a directory")
	s, err := newGapMCPService(a.Project, gapMCPServerOptions{AllowMutations: true})
	if err != nil {
		t.Fatal(err)
	}
	in, out, err := gapToolSchemas("manage")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.dispatch(t.Context(), "gap_manage", []byte(`{"operation":"restore","package_id":"demo","request_id":"lookup-failure-0001","confirm_mutation":true}`), in, out)
	if err != nil || !r.IsError {
		t.Fatalf("lookup failure: %+v %v", r, err)
	}
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(refSavePath(home)); err != nil {
		t.Fatal(err)
	}
	if err := s.stop(t.Context()); err != nil {
		t.Fatalf("no-write lookup failure latched shutdown uncertainty: %v", err)
	}
}
