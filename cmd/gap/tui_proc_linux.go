//go:build linux

package main

import (
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

func init() {
	observeGroup = func(pgid int) groupObservation { return linuxObserveGroup(os.DirFS("/proc"), pgid) }
	foregroundStopped = func(pid int) bool {
		name := strconv.Itoa(pid)
		state, err := linuxTaskState(os.DirFS("/proc"), name, name)
		return err == nil && (state == "T" || state == "t")
	}
}

func linuxObserveGroup(proc fs.FS, pgid int) groupObservation {
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return groupUnobserved
	}
	group := strconv.Itoa(pgid)
	result := groupUnobserved
	incomplete := false
	for _, entry := range entries {
		name := entry.Name()
		if _, err := strconv.Atoi(name); err != nil {
			continue
		}
		state, err := linuxTaskState(proc, name, group)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			incomplete = true
		}
		if state == "" {
			continue
		}
		if state != "Z" {
			return groupLive
		}
		result = groupZombies
		tasks, err := fs.ReadDir(proc, name+"/task")
		if err != nil || len(tasks) == 0 {
			incomplete = true
			continue
		}
		for _, task := range tasks {
			if task.Name() == name {
				continue
			}
			state, err := linuxTaskState(proc, name+"/task/"+task.Name(), group)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				incomplete = true
			}
			if state != "" && state != "Z" {
				return groupLive
			}
		}
	}
	if incomplete {
		return groupUnobserved
	}
	return result
}

func linuxTaskState(proc fs.FS, dir, group string) (string, error) {
	stat, err := fs.ReadFile(proc, dir+"/stat")
	if err != nil {
		return "", err
	}
	text := string(stat)
	end := strings.LastIndexByte(text, ')')
	fields := strings.Fields(text[end+1:])
	if end < 0 || len(fields) < 3 {
		return "", fs.ErrInvalid
	}
	if fields[2] != group {
		return "", nil
	}
	return fields[0], nil
}
