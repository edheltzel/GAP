package main

import (
	"context"
	"regexp"
	"slices"
)

type gapManageInput struct {
	Operation string   `json:"operation"`
	RequestID string   `json:"request_id"`
	Confirm   bool     `json:"confirm_mutation"`
	Only      []string `json:"only,omitempty"`
	PackageID string   `json:"package_id,omitempty"`
	Skills    []string `json:"skills,omitempty"`
	Agents    []string `json:"agents,omitempty"`
	Copy      bool     `json:"copy,omitempty"`
	RunHooks  bool     `json:"run_hooks,omitempty"`
}
type gapManageSelection struct {
	IDs     []string
	Catalog catalogEntry
	Config  distro
	Lock    lockFile
}

var gapPackageID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var gapSkillName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (a gapReadApp) selectManage(ctx context.Context, in gapManageInput) (gapManageSelection, error) {
	var target gapManageSelection
	p := a.Project
	if err := p.check(ctx); err != nil {
		return target, err
	}
	if p.Profile == "crew" {
		return target, &axiError{Code: codeCrew, Message: "Package changes are disabled in crew projects."}
	}
	d, lk, err := registeredPins(p.Source, p.Home)
	if err != nil {
		return target, err
	}
	d, err = mergeOverridesFromPins(p)
	if err != nil {
		return target, err
	}
	target.Config, target.Lock = d, lk
	bad := &axiError{Code: codeValidation, Message: "Select valid explicit package, skill and agent names."}
	switch in.Operation {
	case "sync":
		if len(in.Only) == 0 || len(in.Only) > 100 {
			return target, bad
		}
		target.IDs = slices.Clone(in.Only)
	case "update", "restore":
		target.IDs = []string{in.PackageID}
	case "add":
		if c, ok := d.Components[in.PackageID]; ok && c.Disabled {
			return target, &axiError{Code: codeDisabled, Message: "The selected package is disabled."}
		}
		if p.Root == p.Home {
			return target, &axiError{Code: "PROJECT_BOUNDARY", Message: "Catalog add needs a project distinct from home."}
		}
		if !gapPackageID.MatchString(in.PackageID) || len(in.Skills) < 1 || len(in.Skills) > 100 || len(in.Agents) < 1 || len(in.Agents) > 32 {
			return target, bad
		}
		for _, name := range in.Skills {
			if !gapSkillName.MatchString(name) {
				return target, bad
			}
		}
		for _, agent := range in.Agents {
			if _, ok := agentByID(agent); !ok {
				return target, bad
			}
		}
		matches, _, err := a.catalogMatches(ctx, in.PackageID)
		if err != nil {
			return target, err
		}
		for _, m := range matches {
			if m.ID == in.PackageID && validCatalogRepo(m.Repo) == nil && gapGithubPackage.MatchString(m.Repo) {
				target.Catalog = m
				target.IDs = []string{m.ID}
				return target, nil
			}
		}
		return target, &axiError{Code: "SOURCE_NOT_ALLOWED", Message: "Package is not in the fixed GAP catalog."}
	default:
		return target, bad
	}
	seen := map[string]bool{}
	for _, id := range target.IDs {
		if !gapPackageID.MatchString(id) || seen[id] {
			return target, bad
		}
		seen[id] = true
		if id == "policy" && in.Operation == "sync" {
			continue
		}
		c, ok := d.Components[id]
		if !ok {
			return target, &axiError{Code: codeNotFound, Message: "The selected package does not exist."}
		}
		if c.Disabled {
			return target, &axiError{Code: codeDisabled, Message: "The selected package is disabled."}
		}
	}
	return target, nil
}
func mergeOverridesFromPins(p gapProject) (distro, error) {
	d, err := readDistro(p.Source)
	if err != nil {
		return d, err
	}
	return mergeOverrides(d, p.Home, p.Source, p.Root, p.Selector)
}
