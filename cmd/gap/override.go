package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// applyOverrides layers the user's and the repo's overrides onto the distro.
// Later wins: ~/.config/gap/gap.toml, then <repo>/.gap/gap.toml. A missing file changes nothing.
// Scalars replace. A skill's load replaces. enabled = false drops the component.
func applyOverrides(d distro, home, distroRoot, projectRoot, profile string) (distro, error) {
	d, err := mergeOverrides(d, home, distroRoot, projectRoot, profile, nil)
	if err != nil {
		return distro{}, err
	}
	dropDisabled(d)
	return d, nil
}

func dropDisabled(d distro) {
	maps.DeleteFunc(d.Components, func(_ string, c component) bool { return c.Disabled })
}

// overrideView merges the overrides into a copy of d, so the caller's components keep their own refs.
func overrideView(d distro, home, distroRoot, projectRoot string) (distro, error) {
	d.Components = maps.Clone(d.Components)
	return mergeOverrides(d, home, distroRoot, projectRoot, "", nil)
}

func mergeOverrides(d distro, home, distroRoot, projectRoot, profile string, files map[string]string) (distro, error) {
	d, err := mergeOverrideFile(d, userConfigFile(home), true, files)
	if err != nil {
		return distro{}, err
	}
	return mergeProjectOverrides(d, distroRoot, projectRoot, profile, files)
}

func mergeProjectOverrides(d distro, distroRoot, projectRoot, profile string, files map[string]string) (distro, error) {
	var paths []string
	if projectRoot != "" {
		paths = append(paths, projectConfigFile(projectRoot))
	}
	if profile != "" {
		if filepath.Base(profile) != profile || profile == "." || profile == ".." {
			return distro{}, fmt.Errorf("invalid profile %q", profile)
		}
		path := filepath.Join(distroRoot, "profiles", profile+".toml")
		if _, err := os.Stat(path); err != nil {
			return distro{}, err
		}
		paths = append(paths, path)
	}
	for _, path := range paths {
		var err error
		d, err = mergeOverrideFile(d, path, false, files)
		if err != nil {
			return distro{}, err
		}
	}
	if profile == "" && d.Profile == "crew" {
		var err error
		d, err = mergeOverride(d, filepath.Join(distroRoot, "profiles", "crew.toml"), false)
		if err != nil {
			return distro{}, err
		}
	}
	return d, nil
}

func mergeOverrideFile(d distro, path string, user bool, files map[string]string) (distro, error) {
	if text, ok := files[path]; ok {
		return mergeOverrideText(d, path, user, text)
	}
	return mergeOverride(d, path, user)
}

// mergeOverride reads one override file. A missing file returns the distro unchanged.
// Only the user file (user true) may add a component: a table with repo whose id the distro does not use.
func mergeOverride(d distro, path string, user bool) (distro, error) {
	b, err := readRegular(path)
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return distro{}, err
	}
	return mergeOverrideText(d, path, user, string(b))
}

func mergeOverrideText(d distro, path string, user bool, text string) (distro, error) {
	doc, err := parseTOML(text)
	if err != nil {
		return distro{}, configParseError(path, err)
	}
	if _, ok := doc["policy"]; ok && !user {
		return distro{}, fmt.Errorf("%s: [policy] belongs in ~/.config/gap/gap.toml, not a project or profile file", path)
	}
	if profile, ok := doc["profile"].(string); ok {
		d.Profile = profile
	}
	tables, ok := doc["components"].(map[string]any)
	if !ok {
		return d, nil
	}
	for id, raw := range tables {
		if len(id) > 0 && id[0] == 0 {
			continue
		}
		table, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		c, found := d.Components[id]
		_, adds := table["repo"]
		if adds && found && !c.User {
			return distro{}, fmt.Errorf("%s: %s is already a default package; pick another id, or change it with enabled, ref, or skills", path, id)
		}
		if adds && !found {
			if !user {
				return distro{}, fmt.Errorf("%s: only ~/.config/gap/gap.toml can add a package (%s)", path, id)
			}
			c, err = parseComponent(id, table)
			if err != nil {
				return distro{}, configFault(path, err)
			}
			c.User = true
			c.Config = path
			found = true
		}
		if !found {
			continue
		}
		before := c
		if enabled, ok := table["enabled"].(bool); ok {
			c.Disabled = !enabled
		}
		if raw, set := table["load"]; set {
			load, ok := raw.(string)
			if !ok || (load != "global" && load != "project") {
				return distro{}, fmt.Errorf("%s: components.%s load must be \"global\" or \"project\"", path, id)
			}
			if !c.User {
				return distro{}, fmt.Errorf("%s: components.%s load is only for packages added with gap add; set load on each skill instead", path, id)
			}
			if user {
				c.ProjectOnly = load == "project"
			} else {
				c.InProject = load == "project"
			}
		}
		if raw, set := table["pin"]; set {
			hold, ok := raw.(bool)
			if !ok {
				return distro{}, fmt.Errorf("%s: components.%s pin must be true or false", path, id)
			}
			c.Pin = hold
		}
		if _, set := table["color"]; set {
			if c.Color, err = componentColor(id, table); err != nil {
				return distro{}, fmt.Errorf("%s: %w", path, err)
			}
		}
		if !user && c.User && c.ProjectOnly {
			if raw, named := table["names"]; named {
				names, _, err := componentSkills(map[string]any{"names": raw})
				if err != nil {
					return distro{}, fmt.Errorf("%s: components.%s: %w", path, id, err)
				}
				sort.Strings(names)
				c.Skills, c.Named = names, true
				c.NameFrom = map[string]string{}
				for _, name := range names {
					c.NameFrom[name] = path
				}
			}
			if err := applyTargets(&c, table); err != nil {
				return distro{}, fmt.Errorf("%s: components.%s: %w", path, id, err)
			}
		}
		if ref, ok := table["ref"].(string); ok && ref != "" {
			if ref != c.Ref || !c.RefOverride {
				c.Ref, c.RefFrom = ref, path
			}
			c.RefOverride = true
		}
		if skills, ok := table["skills"].(map[string]any); ok {
			c.SkillSet = maps.Clone(c.SkillSet)
			c.SkillFrom = maps.Clone(c.SkillFrom)
			c.AliasFrom = maps.Clone(c.AliasFrom)
			for name, value := range skills {
				if strings.HasPrefix(name, "\x00") {
					continue
				}
				spec, ok := value.(map[string]any)
				if !ok || emptyTable(spec) {
					continue
				}
				if c.Named && !slices.Contains(c.Skills, name) {
					return distro{}, &axiError{Code: codeValidation, Message: fmt.Sprintf("%s: skill %s is not in package %s", path, name, id)}
				}
				s, set, err := overrideSkill(c.SkillSet[name], spec, !user && c.User && c.ProjectOnly)
				if err != nil {
					return distro{}, &axiError{Code: codeValidation, Message: fmt.Sprintf("%s: package %s skill %s: %s", path, id, name, err)}
				}
				_, known := c.SkillSet[name]
				if !set && (c.Named || known) {
					continue
				}
				if c.SkillFrom == nil {
					c.SkillFrom = map[string]string{}
				}
				c.SkillFrom[name] = path
				if s.From != c.SkillSet[name].From {
					if c.AliasFrom == nil {
						c.AliasFrom = map[string]string{}
					}
					c.AliasFrom[name] = path
				}
				if c.SkillSet == nil {
					c.SkillSet = map[string]skillSpec{}
				}
				c.SkillSet[name] = s
			}
		}
		if err := validateUtilityLoads(c); err != nil {
			return distro{}, configFault(path, err)
		}
		rest := c
		rest.Ref = before.Ref
		ref, sets := table["ref"].(string)
		layer := refLayer{Path: path, Ref: ref, Sets: sets && ref != "", Other: componentChanged(before, rest)}
		if layer.Sets || layer.Other {
			c.RefLayers = append(slices.Clone(c.RefLayers), layer)
		}
		if path != c.Config && !slices.Contains(c.Overrides, path) && componentChanged(before, c) {
			c.Overrides = append(slices.Clone(c.Overrides), path)
		}
		d.Components[id] = c
	}
	return d, nil
}

// overrideSkill applies one skill table. A table that sets nothing, including an
// empty [components.<id>.skills.<name>], is not an override. A load, when.files, or
// from that already matches is not an override either. rename is true only for the
// project file of a project-scoped package, the one layer that can set from.
func overrideSkill(s skillSpec, spec map[string]any, rename bool) (skillSpec, bool, error) {
	set := false
	if raw, present := spec["load"]; present {
		load, ok := raw.(string)
		if !ok {
			return skillSpec{}, false, errors.New("load must be always, listed, project, command, or off")
		}
		switch load {
		case "always", "listed", "project", "command", "off":
		default:
			return skillSpec{}, false, errors.New("load must be always, listed, project, command, or off")
		}
		if sameLoad(load, s.Load) {
			load = s.Load
		}
		if load != s.Load {
			s.Load = load
			set = true
		}
	}
	if when, ok := spec["when"].(map[string]any); ok {
		if files, exists := when["files"]; exists {
			list, ok := files.([]string)
			if !ok {
				return skillSpec{}, false, errors.New("when.files must be a string array")
			}
			if !slices.Equal(list, s.WhenFiles) {
				s.WhenFiles = list
				set = true
			}
		}
	}
	if raw, present := spec["from"]; present && rename {
		from, ok := raw.(string)
		if !ok || from == "" {
			return skillSpec{}, false, errors.New("from must be a nonempty string")
		}
		if from != s.From {
			s.From = from
			set = true
		}
	}
	return s, set, nil
}

func lockMismatch(c component, pin lockEntryM1) bool {
	return pin.Commit != "" && (c.RefOverride || c.User) && c.Ref != pin.Ref
}

func settleRef(c component, pin lockEntryM1, pinned bool) component {
	if !pinned || c.RefFrom == "" {
		return c
	}
	below := pin.Ref
	var listed []string
	for _, layer := range c.RefLayers {
		moved := layer.Sets && layer.Ref != below
		if layer.Sets {
			below = layer.Ref
		}
		if layer.Path != c.Config && (layer.Other || moved) {
			listed = append(listed, layer.Path)
		}
	}
	c.Overrides = listed
	if c.Ref == pin.Ref {
		c.RefOverride, c.RefFrom = false, ""
	}
	return c
}

type refLayer struct {
	Path  string
	Ref   string
	Sets  bool
	Other bool
}

func sameLoad(a, b string) bool {
	plain := func(s string) bool { return s == "" || s == "listed" || s == "always" }
	return a == b || plain(a) && plain(b)
}

func emptyTable(table map[string]any) bool {
	for key, value := range table {
		if strings.HasPrefix(key, "\x00") {
			continue
		}
		if sub, ok := value.(map[string]any); !ok || !emptyTable(sub) {
			return false
		}
	}
	return true
}

func skillSettingsOf(c component) map[string]skillSpec {
	out := map[string]skillSpec{}
	for name, spec := range c.SkillSet {
		if spec.Load != "" || len(spec.WhenFiles) > 0 || spec.From != "" {
			out[name] = spec
		}
	}
	return out
}

func componentChanged(a, b component) bool {
	askill, bskill := skillSettingsOf(a), skillSettingsOf(b)
	a.SkillSet, b.SkillSet = nil, nil
	a.SkillFrom, b.SkillFrom = nil, nil
	a.NameFrom, b.NameFrom = nil, nil
	a.AliasFrom, b.AliasFrom = nil, nil
	a.RefOverride, b.RefOverride = false, false
	a.RefFrom, b.RefFrom = "", ""
	a.RefLayers, b.RefLayers = nil, nil
	return !reflect.DeepEqual(a, b) || !reflect.DeepEqual(askill, bskill)
}

type skillSettingError struct{ msg string }

func (e *skillSettingError) Error() string { return e.msg }

func configParseError(path string, err error) error {
	return &axiError{Code: codeValidation, Message: fmt.Sprintf("%s: %s", path, err)}
}

func configFault(path string, err error) error {
	var bad *skillSettingError
	if errors.As(err, &bad) {
		return &axiError{Code: codeValidation, Message: fmt.Sprintf("%s: %s", path, err)}
	}
	return fmt.Errorf("%s: %w", path, err)
}

func validateUtilityLoads(c component) error {
	if c.User {
		for name, spec := range c.SkillSet {
			if spec.Load == "project" {
				return &skillSettingError{fmt.Sprintf("package %s: skill %s cannot use project load; packages you add install under home", c.ID, name)}
			}
		}
	}
	return nil
}
