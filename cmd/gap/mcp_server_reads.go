package main

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type gapProject struct {
	Home, Source, Root, Profile, Selector string
	anchors                               [3]os.FileInfo
}

func newGapProject(home, source, root, profile string) (gapProject, error) {
	p := gapProject{Selector: profile}
	for i, entry := range []struct {
		raw  string
		dest *string
	}{{home, &p.Home}, {source, &p.Source}, {root, &p.Root}} {
		if !filepath.IsAbs(entry.raw) {
			return p, errors.New("project, home and GAP source must be absolute directories")
		}
		canonical, err := filepath.EvalSymlinks(entry.raw)
		if err != nil {
			return p, err
		}
		st, err := os.Stat(canonical)
		if err != nil {
			return p, err
		}
		if !st.IsDir() || !gapOwnedFile(st) || st.Mode().Perm()&0022 != 0 {
			return p, errors.New("expected a directory")
		}
		*entry.dest = canonical
		p.anchors[i] = st
	}
	label, err := p.profile()
	p.Profile = label
	return p, err
}
func (p gapProject) profile() (string, error) {
	d, _, err := p.config(true)
	return cmp.Or(d.Profile, p.Selector, "machine"), err
}
func (p gapProject) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, dir := range []string{p.Home, p.Source, p.Root} {
		st, err := os.Lstat(dir)
		if err != nil || !os.SameFile(st, p.anchors[i]) {
			return &axiError{Code: "PROJECT_BOUNDARY", Message: "An operator directory changed. Restart the server."}
		}
	}
	label, err := p.profile()
	if err != nil {
		return err
	}
	if label != p.Profile {
		return &axiError{Code: "PROJECT_BOUNDARY", Message: "The fixed profile changed. Restart the server."}
	}
	return nil
}

type gapReadApp struct {
	Project gapProject
	fetch   gapFetch
	catalog func(context.Context) ([]byte, error)
}
type gapFields = map[string]any

type gapPackageRow struct {
	ID        string   `json:"id"`
	Source    string   `json:"source"`
	Scope     string   `json:"scope"`
	Repo      string   `json:"repo"`
	Ref       string   `json:"ref"`
	Commit    string   `json:"commit"`
	Hooks     int      `json:"hooks"`
	Held      bool     `json:"held"`
	Disabled  bool     `json:"disabled"`
	Store     string   `json:"store"`
	Config    string   `json:"config"`
	Overrides []string `json:"overrides"`
}
type gapReadList struct {
	Packages []gapPackageRow `json:"packages"`
}
type gapCatalogMatch struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Add         string   `json:"add"`
}
type gapReadSearch struct {
	Query   string            `json:"query"`
	Matches []gapCatalogMatch `json:"matches"`
}

func (a gapReadApp) read(ctx context.Context, name, command, query string) (any, error) {
	if err := a.Project.check(ctx); err != nil {
		return nil, err
	}
	switch name {
	case "source":
		return sourceData{Path: a.Project.Source}, nil
	case "describe":
		return a.describe(command)
	case "search":
		return a.search(ctx, query)
	case "dashboard", "status", "list":
		return a.inventory(ctx, name)
	}
	return nil, &axiError{Code: codeNotFound, Message: "No such read operation."}
}

func (a gapReadApp) describe(command string) (gapFields, error) {
	root := rootCmd()
	idx := describeAll(root)
	rows := []gapFields{}
	flags := []string{}
	for _, f := range idx.GlobalFlags {
		flags = append(flags, f.Name)
	}
	out := gapFields{"commands": rows, "command": nil, "global_flags": flags, "error_codes": slices.Clone(idx.ErrorCodes)}
	if command == "" {
		for _, c := range idx.Commands {
			rows = append(rows, gapFields{"name": c.Command, "purpose": c.Purpose, "read_only": c.ReadOnly})
		}
		out["commands"] = rows
		return out, nil
	}
	cmd, rest, err := root.Find(strings.Split(command, " "))
	if err != nil || cmd == root || len(rest) > 0 || commandKey(cmd) != command {
		return nil, &axiError{Code: codeNotFound, Message: "No such GAP command."}
	}
	d := describeOneFormatted(cmd, "")
	local := []gapFields{}
	args := []string{}
	for _, f := range d.Flags {
		local = append(local, gapFields{"name": f.Name, "type": f.Type, "required": f.Required, "default": f.Default})
	}
	for _, arg := range d.Args {
		args = append(args, arg.Name)
	}
	s := d.Safety
	if s == nil {
		s = &commandSafety{}
	}
	network := s.MayRunHooks || slices.Contains([]string{"add", "check", "update", "self-update", "sync", "restore", "mcp", "reindex"}, command)
	out["command"] = gapFields{"name": d.Command, "purpose": d.Purpose, "usage": d.Usage, "flags": local, "arguments": args, "examples": d.Examples, "safety": gapFields{"read_only": s.ReadOnly, "mutating": !s.ReadOnly, "network": network, "hooks": s.MayRunHooks}}
	return out, nil
}

func (a gapReadApp) search(ctx context.Context, query string) (gapReadSearch, error) {
	out := gapReadSearch{Query: query, Matches: []gapCatalogMatch{}}
	entries, distro, err := a.catalogMatches(ctx, query)
	if err != nil {
		return out, err
	}
	if len(entries) == 0 {
		return out, &axiError{Code: codeNotFound, Message: "No matching catalog package."}
	}
	for _, e := range entries {
		out.Matches = append(out.Matches, gapCatalogMatch{e.ID, e.Description, e.Tags, addCommand(e, distro)})
	}
	return out, nil
}

func (a gapReadApp) inventory(ctx context.Context, name string) (any, error) {
	p := a.Project
	if name == "status" && p.Profile == "crew" {
		return gapFields{"profile": "crew", "packages": []gapPackageRow{}, "drifted_skills": []gapFields{}, "harnesses": []gapFields{}, "recall_candidates": 0}, nil
	}
	items, views, err := p.packageRows(ctx, name != "list")
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}

	list := gapReadList{Packages: []gapPackageRow{}}
	drift := []gapFields{}
	installed := 0
	for _, r := range items {
		repo := "local"
		if raw := views[r.ID].component.Repo; gapGithubPackage.MatchString(raw) {
			repo = strings.TrimPrefix(raw, "github.com/")
		} else if u, e := url.Parse(views[r.ID].component.Repo); e == nil && slices.Contains([]string{"http", "https", "ssh", "git"}, u.Scheme) && u.Hostname() != "" {
			repo = u.Hostname()
		}
		hooks := views[r.ID].hooks
		config, overrides := r.Config, r.Overrides
		if c := views[r.ID].component; c.Config != "" {
			config, overrides = c.Config, c.Overrides
		}
		list.Packages = append(list.Packages, gapPackageRow{r.ID, r.Source, r.Scope, repo, r.Ref, r.Commit, hooks, r.Held, r.Off, views[r.ID].state, config, append([]string{}, overrides...)})
		if r.Store == storeOK {
			installed++
		}
		for _, v := range r.Skills {
			if n, _ := strconv.Atoi(strings.TrimPrefix(v[1], "drift=")); n > 0 {
				drift = append(drift, gapFields{"package_id": r.ID, "name": v[0], "state": "drifted"})
			}
		}
	}
	if name == "list" {
		return list, nil
	}
	harness := []gapFields{}
	for _, h := range gapHarnessReport(ctx, p.Home, p.Source) {
		if name != "dashboard" || h.installed {
			harness = append(harness, gapFields{"name": h.name, "state": h.policy})
		}
	}
	if name == "status" {
		n := 0
		if p.Profile != "crew" && recallEnabled(p.Home) {
			n, _ = recallCandidateCount(ctx, p.Root)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return gapFields{"profile": p.Profile, "packages": list.Packages, "drifted_skills": drift, "harnesses": harness, "recall_candidates": n}, nil
	}
	counts := countPackages(items)
	cmds := []gapFields{}
	for _, c := range describeAll(rootCmd()).Commands {
		cmds = append(cmds, gapFields{"name": c.Command, "summary": c.Purpose, "read_only": c.ReadOnly})
	}
	return gapFields{"version": cmp.Or(displayVersion(), unknownSection), "source": p.Source, "project": p.Root, "harnesses": harness, "package_counts": gapFields{"configured": counts.Total, "installed": installed, "drifted": counts.Drifted, "disabled": counts.Disabled}, "commands": cmds, "unknown": []string{}}, nil
}
