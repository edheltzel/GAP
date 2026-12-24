package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"slices"

	"strings"
)

func (a gapReadApp) planSelected(ctx context.Context, plan *gapMutationPlan, scratch string, sel gapManageSelection, in gapManageInput) error {
	ctx = gapRenderContext(ctx)
	p := a.Project
	changes := gapChanges{plan: plan, scratch: scratch, targets: map[string]bool{}, approved: map[string]string{}, restore: in.Operation == "restore"}
	previous := map[string]string{}
	state, err := p.state()
	if err != nil {
		return err
	}
	ledgerPath := filepath.Join(p.Home, ".gap", "published.json")
	ledger, err := p.ledger()
	if err != nil {
		return err
	}
	selected := map[string]component{}
	var personalNames map[string]bool
	touchLedger := false
	checkClaims := false
	touchState := false
	publication := map[string][]byte{}
	if in.Operation == "sync" {
		if !p.publishable(ctx, publication) {
			return &axiError{Code: codeValidation, Message: "Sync requires a clean primary GAP checkout."}
		}
	}
	for _, id := range sel.IDs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if id == "policy" {
			if err := changes.policy(ctx, p, ledger, publication); err != nil {
				return err
			}
			touchLedger = true
			continue
		}
		c, exists := sel.Config.Components[id]
		old := sel.Lock.Components[id]
		pin := old
		if in.Operation == "update" && !c.User {
			d, e := p.distro()
			if e != nil {
				return e
			}
			if d.Components[id].Ref != c.Ref {
				return &axiError{Code: "MUTATION_CONFLICT", Message: "Project ref cannot replace a lock of a default package."}
			}
		}

		if in.Operation == "add" {
			if exists && (!c.User || !c.ProjectOnly || c.Repo != sel.Catalog.Repo) {
				return &axiError{Code: "PROJECT_BOUNDARY", Message: "Package is already registered with a different scope or source."}
			}
			if !exists {
				c = component{ID: id, Repo: sel.Catalog.Repo, Ref: "HEAD", User: true, ProjectOnly: true}
				pending, _, e := p.configLayers(true, &c, nil)
				if e != nil {
					return e
				}
				c = pending.Components[id]
				if c.Disabled {
					return disabledPackage(id)
				}
			}
		}
		latest := in.Operation == "update" || in.Operation == "add" && pin.Commit == ""
		if !latest && pin.Commit == "" {
			return &axiError{Code: codeIncomplete, Message: "Selected package has no lock."}
		}
		if !latest && old.Ref != c.Ref {
			return &axiError{Code: "MUTATION_CONFLICT", Message: "The configured ref does not match the lock."}
		}
		if e := gapKnownParent(p.Home, storePath(p.Home, id, "locked")); e != nil {
			return e
		}
		dir := ""
		reused := false
		if !latest {
			var st string
			var e error
			dir, st, e = gapCaptureStore(ctx, p.Home, storePath(p.Home, id, pin.Commit), scratch, pin.Commit, pin.Tree)
			if e != nil {
				return e
			}
			if st == storeChanged {
				return &axiError{Code: codeChanged, Message: "Selected store differs from its lock."}
			}
			reused = st == storeOK
			if !reused {
				dir = ""
			}
		}
		if dir == "" {
			dir, err = os.MkdirTemp(scratch, "package-")
			if err != nil {
				return err
			}
			fetch := a.fetch
			if fetch == nil {
				fetch = stageGapPackage
			}
			pin, err = fetch(ctx, dir, c, pin, latest)
			if err != nil {
				return err
			}
			if !isHexLen(pin.Commit, 40) || !isHexLen(pin.Tree, 40) {
				return errors.New("invalid package identity")
			}
			if st, e := gapStoreCheck(ctx, dir, pin.Tree); e != nil || st != storeOK {
				return &axiError{Code: codeChanged, Message: "Fetched package differs from the planned tree."}
			}
			dest := storePath(p.Home, id, pin.Commit)
			_, st, e := gapCaptureStore(ctx, p.Home, dest, scratch, pin.Commit, pin.Tree)
			if e != nil {
				return e
			}
			if st == storeMissing {
				if e = changes.add(ctx, id+":store", p.Home, dest, dir, false); e != nil {
					return e
				}
			} else if st != storeOK {
				return &axiError{Code: codeChanged, Message: "Existing store differs from the lock."}
			} else {
				reused = true
			}
		}
		if reused {
			plan.Preconditions = append(plan.Preconditions, func(ctx context.Context) error {
				probe, err := os.MkdirTemp(scratch, "recheck-")
				if err != nil {
					return err
				}
				defer os.RemoveAll(probe)
				_, state, err := gapCaptureStore(ctx, p.Home, storePath(p.Home, id, pin.Commit), probe, pin.Commit, pin.Tree)
				if err != nil {
					return err
				}
				if state != storeOK {
					return &axiError{Code: codeChanged, Message: "Reused store no longer matches the lock."}
				}
				return nil
			})
		}
		if in.Operation == "add" {
			c, err = changes.projectAdd(ctx, p, c, in, dir, pin, state)
		} else {
			c, err = applyManifest(c, dir)
		}
		if err != nil {
			return err
		}
		c.Store = dir
		selected[id] = c
		checkClaims = checkClaims || len(c.Commands) > 0
		_, neededHook := installHook(c, state.Components[id])
		if in.checkInstall(c) && neededHook != "" && state.Components[id].Installed != pin.Commit {
			return gapHookDenied(id)
		}
		if in.checkInstall(c) && len(c.MCP) > 0 {
			return &axiError{Code: "PROJECT_BOUNDARY", Message: "This package requires machine-wide MCP registration. Use the local CLI."}
		}
		if in.Operation == "add" && len(c.Commands) > 0 {
			return &axiError{Code: "PROJECT_BOUNDARY", Message: "This package installs machine-wide commands. Use the local CLI."}
		}
		if (in.Operation == "add" || in.Operation == "update") && pin != old {
			root, base := p.Source, p.Source
			if c.User {
				root, base = userConfigDir(p.Home), p.Home
			}
			lk, e := gapLocalLock(base, root)
			if e != nil {
				return e
			}
			lk.Components[id] = pin
			if e = changes.file(ctx, id+":lock", base, filepath.Join(root, "gap.lock"), writeLockTOML(lk.Components), true); e != nil {
				return e
			}
		}
		if in.Operation == "update" && !c.User {
			continue
		}
		entry := state.Components[id]
		for _, selection := range selectedEntries(c, dir, p.Root) {
			target := entryHome(p.Home, selection)
			for _, name := range selection.Skills {
				if !gapSkillName.MatchString(name) {
					return errors.New("invalid skill name")
				}
				src := realSkillDir(selection, name)
				if src == "" || !withinRoot(dir, src) {
					return errors.New("skill source not in the locked tree")
				}
				dests := entryDests(target, selection, name)
				if len(dests) == 0 {
					return errors.New("no destinations for selected skill")
				}
				for idx, d := range dests {
					if e := gapKnownParent(target, d.Dir); e != nil {
						return e
					}
					for other, rec := range state.Components {
						if other == id {
							continue
						}
						if gapLegacyOwner(rec, p.Home, d.Dir) {
							return &axiError{Code: "MUTATION_CONFLICT", Message: "Another package owns the selected skill destination."}
						}

					}
					full, current, e := gapFingerprints(ctx, d.Dir, false, changes.restore)
					if e != nil {
						return e
					}
					changes.approved[d.Dir] = full
					stage, e := gapRendered(ctx, scratch, src, selection, name, d)
					if e != nil {
						return e
					}
					want, e := gapFingerprint(ctx, stage, false)
					if e != nil {
						return e
					}
					if len(categoryConflict(d.Dir)) > 0 {
						return &axiError{Code: codeInteraction, Message: "A skill destination is a category directory."}
					}
					replace := in.Operation == "restore"
					priorPin := old
					baseline := entry.Installed
					if selection.Project == "" && entry.SkillCopies[name] != "" {
						baseline = entry.SkillCopies[name]
					}
					if baseline != old.Commit && isHexLen(baseline, 40) {
						priorPin.Commit, priorPin.Tree = baseline, ""
					}
					if !replace && full != "absent" && current != want && priorPin.Commit != "" && priorPin.Commit != pin.Commit {
						prior := selection
						key := storePath(p.Home, id, priorPin.Commit)
						prior.Path = previous[key]
						if prior.Path == "" {
							captured, st, e := gapCaptureStore(ctx, p.Home, key, scratch, priorPin.Commit, priorPin.Tree)
							if e != nil {
								return e
							}
							if st != storeOK {
								return &axiError{Code: codeChanged, Message: "Previous store is unavailable for drift verification."}
							}
							prior.Path = captured
							previous[key] = captured
						}
						prev := realSkillDir(prior, name)
						if prev != "" {
							prevRender, e := gapRendered(ctx, scratch, prev, prior, name, d)
							if e != nil {
								return e
							}
							left, e := gapFingerprint(ctx, prevRender, false)
							if e != nil {
								return e
							}
							replace = left == current
						}
					}

					if err := changes.add(ctx, fmt.Sprintf("%s:%s:%d", id, name, idx), target, d.Dir, stage, replace, true); err != nil {
						return err
					}
					if d.LinkTo == "" {
						if err := noteTree(&entry, gapDestKey(d.Dir), stage); err != nil {
							return err
						}
					}
				}
				addDests(&entry, target, name, destDirs(dests))
				if selection.Project != "" {
					addProjectSkill(&entry, target, name)
				} else {
					entry.Skills = appendMissing(entry.Skills, name)
					if entry.SkillCopies == nil {
						entry.SkillCopies = map[string]string{}
					}
					entry.SkillCopies[name] = pin.Commit
				}
			}
		}
		if in.Operation != "restore" {
			for i, rel := range c.Commands {
				b, e := readUtilityFile(dir, rel)
				if e != nil {
					return e
				}
				if personalNames == nil {
					if personalNames, e = personalCommandKeys(p.Home, p.Source, ledger, changes.commandNames(p.Home)); e != nil {
						return e
					}
				}
				for j, path := range commandDests(p.Home, filepath.Base(rel)) {
					if personalNames[changes.commandNames(p.Home)(filepath.Base(rel))] {
						return &axiError{Code: codeInteraction, Message: "A package command has the same name as a personal command; resolve it with a local gap sync."}
					}
					if e = changes.publish(ctx, p, ledger, path, string(b), fmt.Sprintf("%s:command:%d:%d", id, i, j)); e != nil {
						return e
					}
					entry.Commands = appendMissing(entry.Commands, path)
					touchLedger = true
				}
			}
			entry.Installed = pin.Commit
		}
		state.Components[id] = entry
		touchState = true
	}
	if touchLedger || checkClaims {
		views, e := p.packageViews(ctx, scratch, func(id string, _ component) bool { _, staged := selected[id]; return !staged })
		if e != nil {
			return e
		}
		for id, v := range views {
			if _, ok := selected[id]; !ok {
				if v.state != storeOK && !v.component.Disabled {
					return &axiError{Code: codeIncomplete, Message: "Cannot verify a registered command owner."}
				}
				selected[id] = v.component
			}
		}
		var globals []string
		if in.Operation == "sync" {
			for path := range publication {
				if name, ok := strings.CutPrefix(path, "global/commands/"); ok {
					globals = append(globals, name)
				}
			}
			slices.Sort(globals)
		} else if globals, e = globalCommandNames(p.Source); e != nil {
			return e
		}
		if e = checkCommandClaims(globals, distro{Components: selected}, state, changes.commandNames(p.Home)); e != nil {
			return e
		}
	}
	if touchLedger {
		b, e := json.MarshalIndent(ledger, "", "  ")
		if e != nil {
			return e
		}
		if e = changes.file(ctx, "publication ledger", p.Home, ledgerPath, string(b)+"\n", true); e != nil {
			return e
		}
	}
	if touchState {
		b, e := json.MarshalIndent(state, "", "  ")
		if e != nil {
			return e
		}
		return changes.file(ctx, "package ledger", p.Home, statePath(p.Home), string(b)+"\n", true)
	}
	return nil
}

func gapDestKey(dir string) string {
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink == 0 {
		return realOr(dir)
	}
	return filepath.Join(gapRealPrefix(filepath.Dir(dir)), filepath.Base(dir))
}

func gapRealPrefix(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return filepath.Clean(dir)
	}
	return filepath.Join(gapRealPrefix(parent), filepath.Base(dir))
}

func gapRendered(ctx context.Context, scratch, src string, e manifestEntry, name string, d skillDest) (string, error) {
	tmp, err := os.MkdirTemp(scratch, "skill-")
	if err != nil {
		return "", err
	}
	stage := filepath.Join(tmp, "staged")
	if d.LinkTo != "" {
		rel, err := filepath.Rel(filepath.Dir(d.Dir), d.LinkTo)
		if err != nil {
			return "", err
		}
		return stage, os.Symlink(rel, stage)
	}
	rename := ""
	if e.From[name] != "" {
		rename = name
	}
	budget, _ := ctx.Value(gapRenderKey{}).(*gapRenderBudget)
	return stage, renderSkill(src, stage, renderOpts{Eve: d.Eve, Rename: rename, Quiet: true, budget: budget})
}
func (c *gapChanges) projectAdd(ctx context.Context, p gapProject, item component, in gapManageInput, dir string, pin lockEntryM1, state stateFile) (component, error) {
	id := item.ID
	var manifest []string
	if hasUtilityManifest(dir) {
		m, err := readUtilityManifest(dir)
		if err != nil {
			return component{}, err
		}
		manifest = m.Skills
	}
	sel := addSelection{names: in.Skills, agents: in.Agents, copy: in.Copy, manifest: manifest}
	user, e := gapConfigEdit(p.Home, userConfigFile(p.Home), "", id, func(cc componentConfig, declared bool) componentConfig {
		if cc.Repo == "" {
			cc.Repo, cc.Ref = item.Repo, item.Ref
		}
		cc.Load = "project"
		return cc
	})
	if e != nil {
		return component{}, e
	}
	project, e := gapConfigEdit(p.Root, projectConfigFile(p.Root), p.Profile, id, func(cc componentConfig, declared bool) componentConfig {
		cc.Load = "project"
		sel.from = map[string]string{}
		for _, name := range sel.names {
			if from := cc.From[name]; from != "" {
				sel.from[name] = from
			}
		}
		return mergeSelection(cc, declared, sel)
	})
	if e != nil {
		return component{}, e
	}
	files := map[string]string{userConfigFile(p.Home): user, projectConfigFile(p.Root): project}
	view, _, e := p.configLayers(true, nil, files)
	if e != nil {
		return component{}, e
	}
	candidate := view.Components[id]
	if candidate.Disabled {
		return component{}, disabledPackage(id)
	}
	if !candidate.User || !candidate.ProjectOnly || !candidate.InProject || candidate.Repo != item.Repo || candidate.Ref != pin.Ref {
		return component{}, &axiError{Code: "PROJECT_BOUNDARY", Message: "The proposed registration does not match the selected project package."}
	}
	owners := recordedSkillOwners(state, id, p.Home, p.Root)
	views, e := p.packageViews(ctx, c.scratch, func(other string, cfg component) bool { return other != id && !cfg.Disabled })
	if e != nil {
		return component{}, e
	}
	for _, other := range slices.Sorted(maps.Keys(views)) {
		owners.claimSelected(views[other].component, p.Home, p.Root, p.Root)
	}
	candidate, e = validateAddSelection(candidate, dir, p.Root, owners)
	if e != nil {
		return component{}, e
	}
	if e = c.file(ctx, id+":user config", p.Home, userConfigFile(p.Home), user, true); e != nil {
		return component{}, e
	}
	return candidate, c.file(ctx, id+":project config", p.Root, projectConfigFile(p.Root), project, true)
}

// personalCommandKeys is the destination key of every personal command name: the active personal layer's
// commands/*.md entries and the basename of each recorded personal copy. It reads names only, never file
// contents, so no core or personal file can block it.
func personalCommandKeys(home, source string, ledger map[string]string, key func(string) string) (map[string]bool, error) {
	keys := map[string]bool{}
	for k := range ledger {
		if dest, ok := strings.CutPrefix(k, ledgerPersonalCommand); ok {
			keys[key(filepath.Base(dest))] = true
		}
	}
	personal, err := resolvePersonal(home, source, false)
	if err != nil {
		return nil, &axiError{Code: codeInteraction, Message: "The personal policy needs local approval: " + err.Error()}
	}
	if !personal.enabled() {
		return keys, nil
	}
	entries, err := os.ReadDir(filepath.Join(personal.dir, "commands"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			keys[key(e.Name())] = true
		}
	}
	return keys, nil
}

func (c *gapChanges) publish(ctx context.Context, p gapProject, ledger map[string]string, path, text, label string) error {
	old, e := gapLocalBytes(p.Home, path)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if err := c.rememberFile(path, old, e == nil); err != nil {
		return err
	}
	if !ours(string(old), e == nil, text, ledger[path]) {
		return &axiError{Code: codeInteraction, Message: "A publication destination requires local approval."}
	}
	ledger[path] = digest(text)
	return c.file(ctx, label, p.Home, path, text, true)
}
func (c *gapChanges) policy(ctx context.Context, p gapProject, ledger map[string]string, publication map[string][]byte) error {
	personal, err := resolvePersonal(p.Home, p.Source, false)
	if err != nil {
		return &axiError{Code: codeInteraction, Message: "The personal policy needs local approval: " + err.Error()}
	}
	if cmds, err := policyCommands(p.Source, personal); err != nil || slices.ContainsFunc(cmds, func(c policyCommand) bool { return c.owner == "personal" }) {
		return &axiError{Code: codeInteraction, Message: "Personal commands publish only through a local gap sync."}
	}
	if slices.ContainsFunc(slices.Collect(maps.Keys(ledger)), func(key string) bool { return strings.HasPrefix(key, ledgerPersonalCommand) }) {
		return &axiError{Code: codeInteraction, Message: "Published personal commands are retired only through a local gap sync."}
	}
	policy, err := effectivePolicy(policyInput{read: func(rel string) ([]byte, error) {
		raw, ok := publication[rel]
		if !ok {
			return nil, errors.New("policy is not in the verified revision")
		}
		return raw, nil
	}, docs: filepath.Join(p.Source, "global", "docs", "agents"), personal: personal})
	if err != nil {
		return err
	}
	if personal.enabled() && ledger[ledgerPersonalSource] != personal.dir {
		return &axiError{Code: codeInteraction, Message: "A new personal policy source is recorded only by a local gap sync; run gap sync once, then apply again."}
	}
	if !personal.enabled() {
		delete(ledger, ledgerPersonalSource)
	}
	body := policy.body
	for _, h := range harnesses {
		path, e := harnessPolicyPath(h, p.Home)
		if e != nil {
			return e
		}
		if _, e = gapRelative(p.Home, path); e != nil {
			return e
		}
		old, e := gapLocalBytes(p.Home, path)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if err := c.rememberFile(path, old, e == nil); err != nil {
			return err
		}
		next, marked := replaceBlock(string(old), body)
		if !marked {
			if !ours(string(old), e == nil, policyFor(body, h.cursor), ledger[path]) {
				return &axiError{Code: codeInteraction, Message: "A foreign policy requires local approval."}
			}
			next = canonical(body, h.cursor)
		}
		if e = c.file(ctx, "policy:"+h.name, p.Home, path, next, true); e != nil {
			return e
		}
		ledger[path] = digest(body)
		if h.name == "codex" {
			codex := filepath.Dir(filepath.Dir(path))
			hp := filepath.Join(codex, "hooks.json")
			b, e := gapLocalBytes(p.Home, hp)
			if err := c.rememberFile(hp, b, e == nil); err != nil {
				return err
			}
			if os.IsNotExist(e) {
				b = []byte(`{"hooks":{}}`)
			} else if e != nil {
				return e
			}
			text, result := insertGapHook(string(b), path)
			if result == hookMalformed {
				return errors.New("invalid hooks configuration")
			}
			if result == hookChanged {
				if e = c.file(ctx, "policy:Codex loading configuration", p.Home, hp, text, true); e != nil {
					return e
				}
			}
		}
	}
	for i, rel := range slices.Sorted(maps.Keys(publication)) {
		if !strings.HasPrefix(rel, "global/commands/") {
			continue
		}
		b := publication[rel]
		for j, path := range commandDests(p.Home, filepath.Base(rel)) {
			if e := c.publish(ctx, p, ledger, path, string(b), fmt.Sprintf("policy:command:%d:%d", i, j)); e != nil {
				return e
			}
		}
	}
	return nil
}
