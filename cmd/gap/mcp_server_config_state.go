package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func (p gapProject) state() (stateFile, error) {
	var s stateFile
	b, e := gapLocalBytes(p.Home, statePath(p.Home))
	if !os.IsNotExist(e) {
		if e != nil {
			return s, e
		}
		if e = json.Unmarshal(b, &s); e != nil {
			return s, e
		}
	}
	if s.Components == nil {
		s.Components = map[string]stateEntry{}
	}
	return s, nil
}
func (p gapProject) ledger() (map[string]string, error) {
	var s map[string]string
	b, e := gapLocalBytes(p.Home, filepath.Join(p.Home, ".gap", "published.json"))
	if !os.IsNotExist(e) {
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &s); e != nil {
			return nil, e
		}
	}
	if s == nil {
		s = map[string]string{}
	}
	return s, nil
}
func gapConfigEdit(base, path, profile, id string, f func(componentConfig, bool) componentConfig) (string, error) {
	b, e := gapLocalBytes(base, path)
	if e != nil && !os.IsNotExist(e) {
		return "", e
	}
	return updatedConfigText(string(b), path, base, profile, id, f)
}
