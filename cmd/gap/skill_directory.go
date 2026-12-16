package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

type directoryOptions struct {
	global, project, discover, dryRun, strict, override, force bool
	path                                                       string
	adopt                                                      []string
}

type directorySkill struct {
	path, name, reason string
	info               os.FileInfo
}

func (o directoryOptions) root(home, project string) (string, error) {
	path := o.path
	switch {
	case o.global:
		path = filepath.Join(home, ".agents", "skills")
	case o.project && project != "" && project != home:
		path = filepath.Join(project, ".agents", "skills")
	case path == "" || o.project:
		return "", fmt.Errorf("choose a skills directory or run inside a project")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func directoryInventory(root *os.Root) ([]directorySkill, error) {
	var rows []directorySkill
	var scan func(string, int) error
	scan = func(rel string, parent int) error {
		entries, err := readDirOnly(root, rel)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() != "SKILL.md" {
				continue
			}
			info, err := root.Lstat(rel)
			if err != nil {
				return err
			}
			row := directorySkill{path: rel, info: info}
			file := filepath.Join(rel, entry.Name())
			if !entry.Type().IsRegular() {
				row.reason = "not a regular SKILL.md"
			} else if data, err := root.ReadFile(file); err != nil {
				row.reason = err.Error()
			} else if meta, ok := parseSkillMD(file, data, true, nil); ok {
				row.name = meta.Name
			} else {
				row.reason = "invalid SKILL.md metadata"
			}
			if parent >= 0 {
				rows[parent].reason = "contains nested skill: " + rel
				row.reason = "nested inside skill: " + rows[parent].path
			}
			parent = len(rows)
			rows = append(rows, row)
			break
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == ".git" || name == "SKILL.md" || strings.HasPrefix(name, ".gap-skill-") {
				continue
			}
			child := filepath.Join(rel, name)
			if entry.Type()&os.ModeSymlink != 0 {
				if _, err := root.Stat(child); err != nil {
					rows = append(rows, directorySkill{path: child, reason: "external, broken or cyclic link"})
					if parent >= 0 {
						rows[parent].reason = "unsafe link: " + child
					}
				}
			} else if entry.IsDir() {
				if err := scan(child, parent); err != nil {
					rows = append(rows, directorySkill{path: child, reason: err.Error()})
					if parent >= 0 {
						rows[parent].reason = "unreadable child: " + child
					}
				}
			}
		}
		return nil
	}
	if err := scan(".", -1); err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b directorySkill) int { return strings.Compare(a.path, b.path) })
	return rows, nil
}

func directoryFlags(cmd *cobra.Command) bool {
	for _, name := range []string{"global", "project", "path", "discover", "dry-run", "no-lock", "override-holds", "force", "adopt"} {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

func (o directoryOptions) validate(cmd *cobra.Command, args []string) error {
	if len(args) != 0 || cmd.Flags().Changed("tui-from-ref") || cmd.Flags().Changed("tui-to-ref") {
		return errors.New("directory updates cannot take a package id or change refs")
	}
	if !o.project && !o.global && o.path == "" {
		return errors.New("choose --global, --project or --path <directory>")
	}
	if o.discover && (o.dryRun || o.force || o.override || len(o.adopt) > 0) {
		return errors.New("--discover only lists installations")
	}
	if len(o.adopt) > 0 && (o.strict || o.force || o.override) {
		return errors.New("--adopt cannot override holds, replace edits or bypass locks")
	}
	for _, rel := range o.adopt {
		if !filepath.IsLocal(rel) || rel != filepath.Clean(rel) {
			return fmt.Errorf("invalid relative skill path %q", rel)
		}
	}
	return nil
}

func (o directoryOptions) run() error {
	home, repo, err := gapHomes()
	if err != nil {
		return err
	}
	project, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	base, err := o.root(home, project)
	if err != nil {
		return err
	}
	if o.path != "" {
		for dir := base; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if filepath.Base(dir) == "skills" && filepath.Base(filepath.Dir(dir)) == ".agents" {
				if parent := filepath.Dir(filepath.Dir(dir)); !sameInstallRoot(parent, home) {
					project = parent
				}
				break
			}
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	if o.strict && !o.discover {
		fmt.Println("Warning: no version locks. Lock-only holds are invisible. Stale records can let sync or restore undo these updates.")
	}
	if !o.dryRun && !o.discover {
		release, err := lockSkillWriter(home, o.strict)
		if err != nil {
			return err
		}
		defer release()
	}
	rows, err := directoryInventory(root)
	if err != nil {
		return err
	}
	fmt.Printf("Skills in %q\n", base)
	if o.discover {
		for _, r := range rows {
			fmt.Printf("%q  %q  %s\n", r.path, r.name, sanitizeMetadata(r.reason))
		}
		return nil
	}
	for _, path := range o.adopt {
		if !slices.ContainsFunc(rows, func(r directorySkill) bool { return r.path == path }) {
			return fmt.Errorf("no installed skill at %q", path)
		}
	}
	scratch, err := os.MkdirTemp("", "gap-directory-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	b := skillBatch{directoryOptions: o, home: home, project: project, repo: repo, base: base, scratch: scratch}
	if err := b.load(); err != nil {
		return err
	}
	changes := b.changes(rows)
	if !o.dryRun {
		b.apply(changes)
	}
	counts := map[string]int{}
	for _, c := range changes {
		counts[c.action]++
		source := c.remote
		if strings.ContainsAny(source, "@?#") {
			source = "[redacted]"
		}
		target := ""
		if c.target != nil {
			target = c.target.commit
			if c.action == "adopt" || c.action == "adopted" {
				target = c.current
			}
		}
		fmt.Printf("%s %q  %s %q  %s -> %s", c.action, c.path, c.manager, source, cmp.Or(sanitizeMetadata(c.current), "?"), cmp.Or(target, "?"))
		if c.reason != "" {
			fmt.Printf("  %s", sanitizeMetadata(c.reason))
		}
		if c.backup != "" {
			fmt.Printf("  backup: %q", c.backup)
		}
		fmt.Println()
	}
	if o.dryRun {
		fmt.Printf("Preview: %d to update, %d to adopt", counts["update"], counts["adopt"])
	} else {
		fmt.Printf("%d updated, %d adopted", counts["updated"], counts["adopted"])
	}
	fmt.Printf(", %d current, %d skipped, %d failed\n", counts["current"], counts["skipped"], counts["failed"])
	if counts["failed"] > 0 {
		return errors.New("directory update failed")
	}
	if !o.dryRun && counts["skipped"] > 0 {
		return errSkipped
	}
	return nil
}
