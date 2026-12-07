package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type gapPackageView struct {
	component component
	pin       lockEntryM1
	state     string
	hooks     int
}

func (p gapProject) packageViews(ctx context.Context, scratch string, filter ...func(string, component) bool) (map[string]gapPackageView, error) {
	return p.scanPackages(ctx, scratch, false, filter...)
}

func (p gapProject) scanPackages(ctx context.Context, scratch string, inventory bool, filter ...func(string, component) bool) (map[string]gapPackageView, error) {
	d, lk, e := p.config(true)
	if e != nil {
		return nil, e
	}
	out := map[string]gapPackageView{}
	for _, id := range sortedIDs(d.Components) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if len(out) >= 1000 {
			return nil, fmt.Errorf("package limit exceeded")
		}
		c := d.Components[id]
		if len(filter) > 0 && !filter[0](id, c) {
			continue
		}
		pin, pinned := lk.Components[id]
		c = settleRef(c, pin, pinned)
		v := gapPackageView{component: c, pin: pin, state: storeUnpinned}
		var uninst string
		if v.pin.Commit != "" {
			dir := storePath(p.Home, id, v.pin.Commit)
			if e = gapKnownParent(p.Home, dir); e != nil {
				v.state = storeChanged
			} else if scratch != "" {
				dir, v.state, e = gapCaptureStore(ctx, p.Home, dir, scratch, v.pin.Commit, v.pin.Tree)
			} else {
				v.state, e = gapStoreCheck(ctx, dir, v.pin.Tree)
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if e != nil {
				if scratch != "" {
					return nil, e
				}
				v.state = storeChanged
			}
			loose := c.Disabled || lockMismatch(c, pin)
			if v.state == storeOK && !(inventory && loose) {
				probe := c
				if loose && hasUtilityManifest(dir) {
					probe.Named, probe.Skills, probe.SkillSet = false, nil, nil
				}
				probe, e = applyManifest(probe, dir)
				pending := e != nil && !c.Disabled && lockMismatch(c, pin)
				if e != nil && !pending {
					return nil, manifestFailure(e)
				}
				if !pending {
					if loose {
						probe.Named, probe.SkillSet = c.Named, c.SkillSet
						if c.Named {
							probe.Skills = c.Skills
						}
					}
					c = probe
					c.Store = dir
					v.component = c
					if c.Manifest {
						h, e := storeHooks(dir)
						if e != nil {
							return nil, e
						}
						uninst = h.Uninstall
					}
				}
				e = nil
			}
			if scratch != "" && dir != "" && e == nil && v.state == storeOK {
				if e := os.RemoveAll(dir); e != nil {
					return nil, e
				}
				v.component.Store = storePath(p.Home, id, v.pin.Commit)
			}
		}
		for _, hook := range []string{c.Install, c.Doctor, c.Update, uninst} {
			if hook != "" {
				v.hooks++
			}
		}
		out[id] = v
	}
	return out, nil
}
func manifestFailure(err error) error {
	var m *manifestError
	if errors.As(err, &m) {
		return &axiError{Code: codeValidation, Message: fmt.Sprintf("package %s: %s is invalid; gap list shows why", m.id, m.file)}
	}
	return &axiError{Code: codeValidation, Message: err.Error()}
}

func (p gapProject) packageRows(ctx context.Context, status bool) ([]itemRow, map[string]gapPackageView, error) {
	ctx = gapRenderContext(ctx)
	d, lk, e := p.config(false)
	rows := registeredRowsFor(d, lk, nil)
	if e != nil {
		return nil, nil, e
	}
	views, e := p.scanPackages(ctx, "", true)
	if e != nil {
		return nil, nil, e
	}
	if !status {
		return rows, views, nil
	}
	scratch, e := os.MkdirTemp("", "gap-mcp-drift-")
	if e != nil {
		return nil, nil, e
	}
	defer os.RemoveAll(scratch)
	for i := range rows {
		r := &rows[i]
		v := views[r.ID]
		c := v.component
		if !c.Disabled && v.pin.Commit != "" && v.pin.Ref != c.Ref {
			return nil, nil, &axiError{Code: "MUTATION_CONFLICT", Message: "Configured ref does not match its lock."}
		}
		r.Ref, r.Off, r.Held, r.Store = c.Ref, c.Disabled, c.Pin, v.state
		if v.pin.Commit != "" {
			r.Commit = v.pin.Commit[:7]
		}
		if c.Disabled || c.Store == "" {
			continue
		}
		for _, entry := range selectedEntries(c, c.Store, p.Root) {
			for _, name := range entry.Skills {
				if !gapSkillName.MatchString(name) {
					return nil, nil, fmt.Errorf("invalid skill name")
				}
				src := realSkillDir(entry, name)
				if src == "" || !withinRoot(c.Store, src) {
					return nil, nil, fmt.Errorf("skill is outside the locked tree")
				}
				n := 0
				for _, dest := range entryDests(entryHome(p.Home, entry), entry, name) {
					root := entryHome(p.Home, entry)
					rel, e := gapRelative(root, dest.Dir)
					if e != nil {
						return nil, nil, e
					}
					dir, e := os.OpenRoot(root)
					if e != nil {
						return nil, nil, e
					}
					_, e = gapSubdirs(dir, filepath.Dir(rel), false)
					dir.Close()
					if e != nil {
						return nil, nil, e
					}
					stage, e := gapRendered(ctx, scratch, src, entry, name, dest)
					if e != nil {
						return nil, nil, e
					}
					want, e := gapFingerprint(ctx, stage, false)
					if e != nil {
						return nil, nil, e
					}
					got, e := gapFingerprint(ctx, dest.Dir, true)
					if e != nil {
						return nil, nil, e
					}
					if got != want {
						n++
					}
				}
				r.Skills = append(r.Skills, []string{name, fmt.Sprintf("drift=%d", n)})
				if n > 0 {
					r.Drift++
				}
			}
		}
	}
	return rows, views, nil
}
