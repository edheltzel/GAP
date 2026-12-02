package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type refSave struct {
	ID       string
	Ref      string
	Config   []byte
	Previous lockEntryM1
}

func refSavePath(home string) string {
	return filepath.Join(userConfigDir(home), ".ref-save.json")
}

func (j refSave) prepare(home string) error {
	path := refSavePath(home)
	f, err := os.CreateTemp(filepath.Dir(path), ".ref-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(j)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func recoverRefSave(home string) error {
	path := refSavePath(home)
	data, err := readRefFile(path)
	if err != nil || data == nil {
		return err
	}
	var j refSave
	if err := json.Unmarshal(data, &j); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return j.abort(home, nil)
}

func (j refSave) abort(home string, held *os.File) error {
	if err := j.rollback(home, held); err != nil {
		return fmt.Errorf("recover ref save %s: %w", refSavePath(home), err)
	}
	return os.Remove(refSavePath(home))
}

func (j refSave) rollback(home string, held *os.File) error {
	before := string(j.Config)
	cc, ok, err := readComponentConfig(before, j.ID)
	if err != nil || !ok || !validID(j.ID) || j.Ref == "" {
		return errors.New("invalid saved ref transaction")
	}
	path := userConfigFile(home)
	live, err := readRefFile(path)
	if err != nil || bytes.Equal(live, j.Config) {
		return err
	}
	written, err := withKey(before, j.ID, "ref", tomlString(j.Ref))
	if err != nil {
		return err
	}
	restore := before
	if string(live) != written {
		doc, err := parseTOML(string(live))
		if err != nil {
			return err
		}
		components, _ := doc["components"].(map[string]any)
		table, _ := components[j.ID].(map[string]any)
		if table["repo"] != cc.Repo || table["ref"] != j.Ref {
			return nil
		}
		restore, err = withKey(string(live), j.ID, "ref", tomlString(cc.Ref))
		if err != nil {
			return err
		}
	}
	lock, err := readRefSnapshot(filepath.Join(userConfigDir(home), "gap.lock"))
	if os.IsPermission(err) && held != nil {
		err = lock.readFrom(held)
	}
	if err != nil && (lock.info == nil || lock.info.Mode().IsRegular()) {
		return err
	}
	if lock.data != nil {
		if current, err := parseLockBytes(lock.data); err == nil && current.Components[j.ID] != j.Previous && current.Components[j.ID].Ref == j.Ref {
			return lock.unchanged()
		}
	}
	return writeRefFile(path, live, restore, nil, lock.unchanged)
}
