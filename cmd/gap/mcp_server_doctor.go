package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
)

type gapApprovedHooks map[gapHookIdentity]func(context.Context) (bool, error)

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

func (a gapReadApp) doctor(ctx context.Context, ids []string, allowHooks, runHooks bool, approved gapApprovedHooks) (gapMutationPlan, error) {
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
	d, lk, err := effectivePins(p.Source, p.Home, p.Root, p.Selector)
	if err != nil {
		return plan, err
	}
	if len(ids) == 0 {
		ids = sortedIDs(d.Components)
	} else {
		ids = slices.Clone(ids)
		slices.Sort(ids)
	}
	rep := gapDoctorReport{Checks: []gapDoctorCheck{}, Hooks: []gapDoctorHook{}}
	var hooks []gapHookIdentity
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		c, ok := d.Components[id]
		if !ok {
			return plan, &axiError{Code: codeNotFound, Message: "Unknown or disabled package."}
		}
		pin, pinned := lk.Components[id]
		if !pinned {
			rep.Checks = append(rep.Checks, gapDoctorCheck{id, "warn", "No locked version."})
			if runHooks {
				return plan, &axiError{Code: codeUntrusted, Message: "A selected package has no locked tree."}
			}
			continue
		}
		if c.Store == "" {
			rep.Checks = append(rep.Checks, gapDoctorCheck{id, "warn", "The locked store was not verified."})
			if runHooks {
				return plan, &axiError{Code: codeUntrusted, Message: "A selected store is missing or changed."}
			}
			continue
		}
		rep.Checks = append(rep.Checks, gapDoctorCheck{id, "ok", "Store matches its lock."})
		if c.Doctor != "" {
			hooks = append(hooks, gapHookIdentity{Package: id, Name: "doctor", Tree: pin.Tree, Command: c.Doctor})
			if id == "echo" && !c.User {
				hooks = append(hooks, gapHookIdentity{Package: id, Name: "list-installed", Tree: pin.Tree, Command: "scripts/install.sh --list-installed"})
			}
		}
	}
	for _, h := range harnessReport(p.Home, p.Source) {
		status := "skipped"
		if h.installed {
			status = "ok"
		}
		rep.Checks = append(rep.Checks, gapDoctorCheck{h.name, status, h.policy})
	}
	trust := map[gapHookIdentity]bool{}
	for k, run := range approved {
		trust[k] = run != nil
	}
	permitted, err := preflightGapHooks(allowHooks, runHooks, false, hooks, trust)
	if err != nil {
		return plan, err
	}
	for _, h := range hooks {
		rep.Hooks = append(rep.Hooks, gapDoctorHook{h.Package, h.Name, "skipped", []string{}})
	}
	for i, h := range permitted {
		plan.Steps = append(plan.Steps, gapMutationStep{Name: h.Package + ":" + h.Name, Apply: func(ctx context.Context) (bool, error) {
			changed, err := approved[h](ctx)
			if err != nil {
				rep.Hooks[i].Status = "error"
			} else {
				rep.Hooks[i].Status = "ok"
			}
			return changed, err
		}})
	}
	plan.Result = func() (json.RawMessage, error) { return json.Marshal(rep) }
	return plan, nil
}
