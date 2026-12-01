package main

import (
	"context"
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

func (p gapProject) packageViews(ctx context.Context) (map[string]gapPackageView, error) {
	d, e := mergeOverridesFromPins(p)
	if e != nil {
		return nil, e
	}
	_, lk, e := registeredPins(p.Source, p.Home)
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
		v := gapPackageView{component: c, pin: lk.Components[id], state: storeUnpinned}
		var uninst string
		if v.pin.Commit != "" {
			dir := storePath(p.Home, id, v.pin.Commit)
			if err := gapKnownParent(p.Home, dir); err != nil {
				return nil, err
			}
			v.state, e = gapStoreCheck(ctx, dir, v.pin.Tree)
			if e != nil {
				return nil, e
			}
			if v.state == storeOK {
				c, e = applyManifest(c, dir)
				if e != nil {
					return nil, e
				}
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
func (p gapProject) packageRows(ctx context.Context, status bool) ([]itemRow, map[string]gapPackageView, error) {
	rows, e := registeredRows(p.Home, p.Source)
	if e != nil {
		return nil, nil, e
	}
	views, e := p.packageViews(ctx)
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
		r.Off, r.Held, r.Store = c.Disabled, c.Pin, v.state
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
					stage, e := gapRendered(scratch, src, entry, name, dest)
					if e != nil {
						return nil, nil, e
					}
					want, e := gapFingerprint(ctx, stage, false)
					if e != nil {
						return nil, nil, e
					}
					got, e := gapFingerprint(ctx, dest.Dir, false)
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
