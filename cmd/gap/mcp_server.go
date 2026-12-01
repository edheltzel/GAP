package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
)

type gapMCPServerOptions struct{ AllowMutations, AllowHooks bool }
type gapMCPService struct {
	project       gapProject
	options       gapMCPServerOptions
	tools         map[string]bool
	reads, writes chan struct{}
}

func newGapMCPService(p gapProject, options gapMCPServerOptions) (*gapMCPService, error) {
	if options.AllowHooks && !options.AllowMutations {
		return nil, errors.New("--allow-hooks requires --allow-mutations")
	}
	s := &gapMCPService{project: p, options: options, tools: map[string]bool{"gap_dashboard": false, "gap_describe": false, "gap_list": false, "gap_search": false, "gap_source": false, "gap_status": false}, reads: make(chan struct{}, 32), writes: make(chan struct{}, 1)}
	if options.AllowMutations {
		s.tools["gap_manage"] = true
		s.tools["gap_doctor"] = true
	}
	return s, nil
}
func (s *gapMCPService) toolNames() []string { return slices.Sorted(maps.Keys(s.tools)) }
func (s *gapMCPService) admit(ctx context.Context, name string) (context.Context, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	mutation := name == "gap_doctor" || name == "gap_manage"
	if mutation && !s.options.AllowMutations {
		return nil, nil, &axiError{Code: "READ_ONLY_SERVER", Message: "The operator has not enabled mutations."}
	}
	isWrite, ok := s.tools[name]
	if !ok || isWrite != mutation {
		return nil, nil, &axiError{Code: codeNotFound, Message: "No such tool."}
	}
	slots, d := s.reads, time.Minute
	code := "INCOMPLETE"
	if mutation {
		slots, d, code = s.writes, 15*time.Minute, "MUTATION_CONFLICT"
	}
	select {
	case slots <- struct{}{}:
	default:
		return nil, nil, &axiError{Code: code, Message: "The server has no free slot for this call."}
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	return ctx, func() { cancel(); <-slots }, nil
}
