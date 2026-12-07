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

func (p gapProject) packageViews(ctx context.Context, scratch string, filter ...func(string, component) bool) (map[string]gapPackageView, error) {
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
		v := gapPackageView{component: c, pin: lk.Components[id], state: storeUnpinned}
		var uninst string
		if v.pin.Commit != "" {
			dir := storePath(p.Home, id, v.pin.Commit)
			var verified *os.Root
			if e = gapKnownParent(p.Home, dir); e != nil {
				v.state = storeChanged
			} else if scratch != "" {
				dir, v.state, verified, e = gapCaptureCheckout(ctx, p.Home, dir, scratch, v.pin.Commit, v.pin.Tree)
			} else {
				v.state, e = gapStoreCheck(ctx, dir, v.pin.Tree)
			}
			if ctx.Err() != nil {
				if verified != nil {
					verified.Close()
				}
				return nil, ctx.Err()
			}
			if e != nil {
				if verified != nil {
					verified.Close()
				}
				if scratch != "" {
					return nil, e
				}
				v.state = storeChanged
			}
			if v.state == storeOK {
				if verified != nil {
					c, e = applyManifestRoot(c, verified)
				} else {
					c, e = applyManifest(c, dir)
				}
				if e != nil {
					if verified != nil {
						verified.Close()
					}
					return nil, e
				}
				c.Store = dir
				v.component = c
				if c.Manifest {
					var h utilityHooks
					if verified != nil {
						h, e = storeHooksRoot(verified)
					} else {
						h, e = storeHooks(dir)
					}
					if e != nil {
						if verified != nil {
							verified.Close()
						}
						return nil, e
					}
					uninst = h.Uninstall
				}
			}
			if verified != nil {
				verified.Close()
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
func (p gapProject) packageRows(ctx context.Context, status bool) ([]itemRow, map[string]gapPackageView, error) {
	ctx = gapRenderContext(ctx)
	d, lk, e := p.config(false)
	rows := registeredRowsFor(d, lk, nil)
	if e != nil {
		return nil, nil, e
	}
	views, e := p.packageViews(ctx, "")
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
