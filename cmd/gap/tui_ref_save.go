package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

type refSave struct {
	ID       string
	Ref      string
	Config   []byte
	Previous lockEntryM1
}

func refSavePath(home string) string {
	return filepath.Join(userConfigDir(home), ".ref-save")
}

func (j refSave) prepare(home, config, lock string) error {
	dir := refSavePath(home)
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(j)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "original.part"), data, 0600)
	}
	if err == nil {
		err = os.Rename(filepath.Join(dir, "original.part"), filepath.Join(dir, "original.json"))
	}
	if err == nil {
		err = stageText(userConfigFile(home), filepath.Join(dir, "gap.toml"), config)
	}
	if err == nil {
		err = stageText(filepath.Join(userConfigDir(home), "gap.lock"), filepath.Join(dir, "gap.lock"), lock)
	}
	if err != nil {
		return errors.Join(err, finishRefSave(dir))
	}
	return nil
}

func finishRefSave(dir string) error {
	for _, name := range []string{"rollback.toml", "gap.lock", "gap.toml", "original.json", "original.part"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Remove(dir)
}

func recoverRefSave(home string) error {
	dir := refSavePath(home)
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 || !gapOwnedFile(info) {
		return fmt.Errorf("invalid ref save directory: %s", dir)
	}
	_, cfgErr := os.Lstat(filepath.Join(dir, "gap.toml"))
	_, lockErr := os.Lstat(filepath.Join(dir, "gap.lock"))
	for _, e := range []error{cfgErr, lockErr} {
		if e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	path := filepath.Join(dir, "original.json")
	data, err := readRefFile(path)
	if err != nil {
		return err
	}
	var j refSave
	if data != nil || cfgErr == nil || lockErr == nil {
		if err := json.Unmarshal(data, &j); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !validID(j.ID) || j.Ref == "" || len(j.Config) == 0 {
			return fmt.Errorf("invalid ref save: %s", path)
		}
	}
	if cfgErr == nil || os.IsNotExist(lockErr) {
		return finishRefSave(dir)
	}
	return j.abort(home, nil)
}

func (j refSave) abort(home string, held *os.File) error {
	if err := j.rollback(home, held); err != nil {
		return fmt.Errorf("recover ref save %s: %w", refSavePath(home), err)
	}
	return finishRefSave(refSavePath(home))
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
	tmp := filepath.Join(refSavePath(home), "rollback.toml")
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	return writeStagedAt(path, tmp, restore, func(stage string) error {
		f, err := os.OpenFile(stage, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		return commitRefFile(f, path, live, nil, lock.unchanged)
	})
}
