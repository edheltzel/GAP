package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"fmt"

	"maps"
	"os"
	"path/filepath"
	"slices"
)

type gapDoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}
type gapDoctorHook struct {
	Package string   `json:"package_id"`
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Output  []string `json:"output"`
}
type gapDoctorReport struct {
	Checks []gapDoctorCheck `json:"checks"`
	Hooks  []gapDoctorHook  `json:"hooks"`
}

func (p gapProject) digest() (string, error) {
	s, err := p.inputSnapshot()
	if err != nil {
		return "", err
	}
	return s.hash(), nil
}

type gapInputs map[string]string

func (s gapInputs) hash() string {
	h := sha256.New()
	for _, path := range slices.Sorted(maps.Keys(s)) {
		fmt.Fprintf(h, "%q:%s\n", path, s[path])
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
func (p gapProject) inputSnapshot() (gapInputs, error) {
	snapshot := gapInputs{}
	files := [][2]string{{p.Source, filepath.Join(p.Source, "gap.toml")}, {p.Source, filepath.Join(p.Source, "gap.lock")}, {p.Home, userConfigFile(p.Home)}, {p.Home, filepath.Join(userConfigDir(p.Home), "gap.lock")}, {p.Root, projectConfigFile(p.Root)}, {p.Home, statePath(p.Home)}, {p.Home, filepath.Join(p.Home, ".gap", "published.json")}}
	if p.Selector != "" || p.Profile == "crew" {
		selector := p.Selector
		if selector == "" {
			selector = p.Profile
		}
		files = append(files, [2]string{p.Source, filepath.Join(p.Source, "profiles", selector+".toml")})
	}
	for _, path := range files {
		b, err := gapLocalBytes(path[0], path[1])
		if os.IsNotExist(err) {
			snapshot[path[1]] = "absent"
			continue
		}
		if err != nil {
			return nil, err
		}
		snapshot[path[1]] = fmt.Sprintf("%x", sha256.Sum256(b))
	}
	return snapshot, nil
}

func (a gapReadApp) doctor(ctx context.Context, ids []string, allowHooks, runHooks bool) (gapMutationPlan, error) {
	p := a.Project
	plan := gapMutationPlan{Digest: p.digest}
	if err := p.check(ctx); err != nil {
		return plan, err
	}
	digest, err := p.digest()
	if err != nil {
		return plan, err
	}
	plan.Expected = digest
	d, lk, err := p.config(true)
	if err != nil {
		return plan, err
	}
	for _, id := range sortedIDs(d.Components) {
		c, pin := d.Components[id], lk.Components[id]
		if !c.Disabled && (len(ids) == 0 || slices.Contains(ids, id)) && pin.Commit != "" && settleRef(c, pin, true).Ref != pin.Ref {
			return plan, &axiError{Code: "MUTATION_CONFLICT", Message: "Configured ref does not match its lock."}
		}
	}
	views, err := p.packageViews(ctx, "", func(id string, c component) bool {
		if len(ids) == 0 {
			return !c.Disabled
		}
		return slices.Contains(ids, id)
	})
	if err != nil {
		return plan, err
	}
	if len(ids) == 0 {
		ids = slices.DeleteFunc(slices.Sorted(maps.Keys(views)), func(id string) bool { return views[id].component.Disabled })
	} else {
		ids = slices.Clone(ids)
		slices.Sort(ids)
	}
	rep := gapDoctorReport{Checks: []gapDoctorCheck{}, Hooks: []gapDoctorHook{}}

	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		v, ok := views[id]
		c := v.component
		if c.Disabled {
			return plan, &axiError{Code: codeDisabled, Message: "Selected package is disabled."}
		}
		if !ok {
			return plan, &axiError{Code: codeNotFound, Message: "Unknown package."}
		}
		if c.Doctor != "" {
			if err := preflightGapHooks(allowHooks, runHooks, false, id); err != nil {
				return plan, err
			}
			rep.Hooks = append(rep.Hooks, gapDoctorHook{id, "doctor", "skipped", []string{}})
		}
		if v.pin.Commit != "" && v.pin.Ref != c.Ref {
			return plan, &axiError{Code: "MUTATION_CONFLICT", Message: "Configured ref does not match its lock."}
		}
		if v.pin.Commit == "" {
			rep.Checks = append(rep.Checks, gapDoctorCheck{id, "warn", "No locked version."})
			if runHooks {
				return plan, gapHookDenied(id)
			}
			continue
		}
		if c.Store == "" {
			rep.Checks = append(rep.Checks, gapDoctorCheck{id, "warn", "The locked store was not verified."})
			if runHooks {
				return plan, gapHookDenied(id)
			}
			continue
		}
		rep.Checks = append(rep.Checks, gapDoctorCheck{id, "ok", "Store matches its lock."})

	}
	for _, h := range gapHarnessReport(ctx, p.Home, p.Source) {
		status := "skipped"
		if h.installed {
			status = "ok"
		}
		rep.Checks = append(rep.Checks, gapDoctorCheck{h.name, status, h.policy})
	}
	if err := preflightGapHooks(allowHooks, runHooks, false, ""); err != nil {
		return plan, err
	}
	plan.Result = func() (json.RawMessage, error) { return json.Marshal(rep) }
	return plan, nil
}
