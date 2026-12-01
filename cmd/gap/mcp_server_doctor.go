package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	h := sha256.New()
	files := []string{filepath.Join(p.Source, "gap.toml"), filepath.Join(p.Source, "gap.lock"), userConfigFile(p.Home), filepath.Join(userConfigDir(p.Home), "gap.lock"), projectConfigFile(p.Root), statePath(p.Home)}
	if p.Selector != "" || p.Profile == "crew" {
		selector := p.Selector
		if selector == "" {
			selector = p.Profile
		}
		files = append(files, filepath.Join(p.Source, "profiles", selector+".toml"))
	}
	for _, path := range files {
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			fmt.Fprint(h, "-\n")
			continue
		}
		if err != nil {
			return "", err
		}
		if !st.Mode().IsRegular() || st.Size() > 2<<20 {
			return "", errors.New("unsafe configuration file")
		}
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		one := sha256.New()
		n, e := io.Copy(one, io.LimitReader(f, (2<<20)+1))
		f.Close()
		if e != nil || n != st.Size() {
			return "", errors.New("configuration changed during preflight")
		}
		fmt.Fprintf(h, "%x\n", one.Sum(nil))
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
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
	views, err := p.packageViews(ctx)
	if err != nil {
		return plan, err
	}
	if len(ids) == 0 {
		ids = slices.Sorted(maps.Keys(views))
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
		if !ok || c.Disabled {
			return plan, &axiError{Code: codeNotFound, Message: "Unknown or disabled package."}
		}
		if c.Doctor != "" {
			if err := preflightGapHooks(allowHooks, runHooks, false, id); err != nil {
				return plan, err
			}
			rep.Hooks = append(rep.Hooks, gapDoctorHook{id, "doctor", "skipped", []string{}})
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
	for _, h := range harnessReport(p.Home, p.Source) {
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
