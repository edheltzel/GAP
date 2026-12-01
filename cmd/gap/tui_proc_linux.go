//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

func init() { groupAlive = linuxGroupAlive }

func linuxGroupAlive(pgid int) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return syscall.Kill(-pgid, 0) == nil
	}
	group := strconv.Itoa(pgid)
	for _, entry := range entries {
		name := entry.Name()
		if _, err := strconv.Atoi(name); err != nil {
			continue
		}
		dir := "/proc/" + name
		state := linuxTaskState(dir, group)
		if state == "" {
			continue
		}
		if state != "Z" {
			return true
		}
		tasks, _ := os.ReadDir(dir + "/task")
		for _, task := range tasks {
			if task.Name() == name {
				continue
			}
			if state := linuxTaskState(dir+"/task/"+task.Name(), group); state != "" && state != "Z" {
				return true
			}
		}
	}
	return false
}

func linuxTaskState(dir, group string) string {
	stat, err := os.ReadFile(dir + "/stat")
	if err != nil {
		return ""
	}
	text := string(stat)
	end := strings.LastIndexByte(text, ')')
	if end < 0 {
		return ""
	}
	fields := strings.Fields(text[end+1:])
	if len(fields) < 3 || fields[2] != group {
		return ""
	}
	return fields[0]
}
