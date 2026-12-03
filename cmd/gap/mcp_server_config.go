package main

import (
	"os"
	"path/filepath"
)

func (p gapProject) distro() (distro, error) {
	path := filepath.Join(p.Source, "gap.toml")
	b, e := gapLocalBytes(p.Source, path)
	if os.IsNotExist(e) {
		return distro{Components: map[string]component{}}, nil
	}
	if e != nil {
		return distro{}, e
	}
	return declaredIn(parseDistroBytes(b))(path)
}
func gapLocalLock(base, dir string) (lockFile, error) {
	b, e := gapLocalBytes(base, filepath.Join(dir, "gap.lock"))
	if os.IsNotExist(e) {
		return lockFile{Components: map[string]lockEntryM1{}}, nil
	}
	if e != nil {
		return lockFile{}, e
	}
	return parseLockBytes(b)
}
func (p gapProject) config(project bool) (distro, lockFile, error) {
	return p.configLayers(project, nil, nil)
}

func (p gapProject) configLayers(project bool, registration *component, files map[string]string) (distro, lockFile, error) {
	d, e := p.distro()
	if e != nil {
		return d, lockFile{}, e
	}
	lk, e := gapLocalLock(p.Source, p.Source)
	if e != nil {
		return d, lk, e
	}
	layer := func(base, path string, user, required bool) error {
		if text, ok := files[path]; ok {
			d, e = mergeOverrideText(d, path, user, text)
			return e
		}
		b, e := gapLocalBytes(base, path)
		if os.IsNotExist(e) && !required {
			return nil
		}
		if e != nil {
			return e
		}
		d, e = mergeOverrideText(d, path, user, string(b))
		return e
	}
	if registration != nil {
		d.Components[registration.ID] = *registration
	}
	if e = layer(p.Home, userConfigFile(p.Home), true, false); e != nil {
		return d, lk, e
	}
	if registration != nil {
		c := d.Components[registration.ID]
		c.ProjectOnly = true
		d.Components[c.ID] = c
	}
	userLock, e := gapLocalLock(p.Home, userConfigDir(p.Home))
	if e != nil {
		return d, lk, e
	}
	for id, c := range d.Components {
		if c.User {
			delete(lk.Components, id)
			if pin, ok := userLock.Components[id]; ok {
				lk.Components[id] = pin
			}
		}
	}
	if project {
		if e = layer(p.Root, projectConfigFile(p.Root), false, false); e != nil {
			return d, lk, e
		}
		if p.Selector != "" || d.Profile == "crew" {
			sel := p.Selector
			if sel == "" {
				sel = "crew"
			}
			if !gapPackageID.MatchString(sel) {
				return d, lk, &axiError{Code: codeValidation, Message: "Invalid operator profile."}
			}
			if e = layer(p.Source, filepath.Join(p.Source, "profiles", sel+".toml"), false, p.Selector != ""); e != nil {
				return d, lk, e
			}
		}
	}
	return d, lk, nil
}
