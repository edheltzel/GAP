package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestMCPServerPermissionTable(t *testing.T) {
	a, _ := mcpReadFixture(t)
	_ = mcpServer{}
	_ = gapMCPService{}
	for _, mutate := range []bool{false, true} {
		s, err := newGapMCPService(a.Project, gapMCPServerOptions{AllowMutations: mutate})
		if err != nil {
			t.Fatal(err)
		}
		names := s.toolNames()
		expected := []string{"gap_dashboard", "gap_describe", "gap_list", "gap_search", "gap_source", "gap_status"}
		if mutate {
			expected = append(expected, "gap_doctor", "gap_manage")
			slices.Sort(expected)
		}
		if !slices.Equal(names, expected) {
			t.Fatal(names)
		}
		for _, n := range []string{"gap_manage", "gap_doctor"} {
			ctx, done, err := s.admit(t.Context(), n)
			if !mutate {
				var issue *axiError
				if !errors.As(err, &issue) || issue.Code != "READ_ONLY_SERVER" {
					t.Fatal(err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			end, _ := ctx.Deadline()
			if d := time.Until(end); d > 15*time.Minute || d < 14*time.Minute {
				t.Fatalf("mutation deadline %s", d)
			}
			if _, _, err := s.admit(t.Context(), n); err == nil {
				t.Fatal("concurrent mutation")
			}
			done()
		}
		if _, _, err := s.admit(t.Context(), "gap_exec"); err == nil {
			t.Fatal("extra operation")
		}
	}
	if _, err := newGapMCPService(a.Project, gapMCPServerOptions{AllowHooks: true}); err == nil {
		t.Fatal("hook permission alone")
	}
}
func TestMCPServerReadAdmission(t *testing.T) {
	a, _ := mcpReadFixture(t)
	s, err := newGapMCPService(a.Project, gapMCPServerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 32; i++ {
		ctx, done, err := s.admit(t.Context(), "gap_source")
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		end, _ := ctx.Deadline()
		if d := time.Until(end); d > time.Minute || d < 59*time.Second {
			t.Fatal(d)
		}
	}
	if _, _, err := s.admit(t.Context(), "gap_source"); err == nil {
		t.Fatal("unbounded reads")
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.admit(c, "gap_list"); err == nil {
		t.Fatal("cancelled call admitted")
	}
}
