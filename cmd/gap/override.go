package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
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
		return distro{}, fmt.Errorf("%s: %w", path, err)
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
				return distro{}, fmt.Errorf("%s: %w", path, err)
			}
			c.User = true
			c.Config = path
			found = true
		}
		if !found {
			continue
		}
		if path != c.Config && !slices.Contains(c.Overrides, path) && overrideApplies(table, c, user) {
			c.Overrides = append(slices.Clone(c.Overrides), path)
		}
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
			}
			if err := applyTargets(&c, table); err != nil {
				return distro{}, fmt.Errorf("%s: components.%s: %w", path, id, err)
			}
		}
		if ref, ok := table["ref"].(string); ok && ref != "" {
			c.Ref = ref
			c.RefOverride = true
		}
		if skills, ok := table["skills"].(map[string]any); ok {
			c.SkillSet = maps.Clone(c.SkillSet)
			for name, value := range skills {
				if len(name) > 0 && name[0] == 0 {
					continue
				}
				if c.Named && !slices.Contains(c.Skills, name) {
					return distro{}, fmt.Errorf("%s: skill %s is not in package %s", path, name, id)
				}
				spec, ok := value.(map[string]any)
				if !ok {
					continue
				}
				s := c.SkillSet[name]
				if load, ok := spec["load"].(string); ok {
					switch load {
					case "always", "listed", "project", "command", "off":
					default:
						return distro{}, fmt.Errorf("%s: invalid load %q for %s", path, load, name)
					}
					s.Load = load
				}
				if when, ok := spec["when"].(map[string]any); ok {
					if files, exists := when["files"]; exists {
						var ok bool
						s.WhenFiles, ok = files.([]string)
						if !ok {
							return distro{}, fmt.Errorf("%s: %s when.files must be a string array", path, name)
						}
					}
				}
				if raw, set := spec["from"]; set && !user && c.User && c.ProjectOnly {
					from, ok := raw.(string)
					if !ok || from == "" {
						return distro{}, fmt.Errorf("%s: skill %s from must be a nonempty string", path, name)
					}
					s.From = from
				}
				if c.SkillSet == nil {
					c.SkillSet = map[string]skillSpec{}
				}
				c.SkillSet[name] = s
			}
		}
		if err := validateUtilityLoads(c); err != nil {
			return distro{}, fmt.Errorf("%s: %w", path, err)
		}
		d.Components[id] = c
	}
	return d, nil
}

func overrideApplies(table map[string]any, c component, user bool) bool {
	for key, value := range table {
		switch key {
		case "enabled":
			if _, ok := value.(bool); ok {
				return true
			}
		case "ref":
			if ref, ok := value.(string); ok && ref != "" {
				return true
			}
		case "load", "pin", "color":
			return true
		case "names", "agents", "copy", "subagents":
			if !user && c.User && c.ProjectOnly {
				return true
			}
		case "skills":
			skills, _ := value.(map[string]any)
			for name, raw := range skills {
				spec, ok := raw.(map[string]any)
				if !ok || (len(name) > 0 && name[0] == 0) {
					continue
				}
				if _, ok := spec["load"].(string); ok {
					return true
				}
				if when, ok := spec["when"].(map[string]any); ok {
					if _, ok := when["files"]; ok {
						return true
					}
				}
				if _, ok := spec["from"]; ok && !user && c.User && c.ProjectOnly {
					return true
				}
			}
		}
	}
	return false
}

func validateUtilityLoads(c component) error {
	if c.User {
		for name, spec := range c.SkillSet {
			if spec.Load == "project" {
				return fmt.Errorf("package %s: skill %s cannot use project load; packages you add install under home", c.ID, name)
			}
		}
	}
	return nil
}
