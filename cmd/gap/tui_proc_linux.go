//go:build linux

package main

import (
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func init() {
	observeGroup = func(pgid int) groupObservation { return linuxObserveGroup(os.DirFS("/proc"), pgid) }
	reapExitedLeader = func(c *childCmd) {
		if c.ProcessState != nil || c.Process == nil {
			return
		}
		var info unix.Siginfo
		if unix.Waitid(unix.P_PID, c.Process.Pid, &info, unix.WEXITED|unix.WNOHANG|unix.WNOWAIT, nil) == nil && info.Signo != 0 {
			c.Wait()
		}
	}
	foregroundStopped = func(pid int) bool {
		var info unix.Siginfo
		return unix.Waitid(unix.P_PID, pid, &info, unix.WSTOPPED|unix.WNOHANG, nil) == nil && info.Signo != 0
	}
}

func localProcNamespace(proc fs.FS) bool {
	status, err := fs.ReadFile(proc, "self/status")
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(status), "\n") {
		if ids, ok := strings.CutPrefix(line, "NStgid:"); ok {
			return strings.TrimSpace(ids) == strconv.Itoa(os.Getpid())
		}
	}
	return false
}

func procListsAllPIDs(proc fs.FS) bool {
	info, err := fs.ReadFile(proc, "self/mountinfo")
	if err != nil {
		return false
	}
	found := false
	for line := range strings.SplitSeq(string(info), "\n") {
		mount, super, _ := strings.Cut(line, " - ")
		fields := strings.Fields(mount)
		if len(fields) < 5 {
			continue
		}
		if path, ok := strings.CutPrefix(fields[4], "/proc/"); ok {
			name, _, _ := strings.Cut(path, "/")
			if pid, err := strconv.Atoi(name); err == nil && pid > 0 {
				return false
			}
		}
		if fields[4] != "/proc" {
			continue
		}
		fsys := strings.Fields(super)
		if found || len(fields) < 6 || fields[3] != "/" || len(fsys) != 3 || fsys[0] != "proc" {
			return false
		}
		for opt := range strings.SplitSeq(fsys[2], ",") {
			if name, value, _ := strings.Cut(opt, "="); name == "hidepid" && value != "off" && value != "0" {
				return false
			}
		}
		found = true
	}
	return found
}

func linuxObserveGroup(proc fs.FS, pgid int) groupObservation {
	if !localProcNamespace(proc) {
		return groupUnobserved
	}
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return groupUnobserved
	}
	group := strconv.Itoa(pgid)
	result := groupUnobserved
	incomplete := false
	for _, entry := range entries {
		name := entry.Name()
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 {
			continue
		}
		state, err := linuxTaskState(proc, name, group)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			if errors.Is(err, fs.ErrPermission) {
				if actual, err := syscall.Getpgid(pid); err == nil && actual != pgid {
					continue
				}
			}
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
	if incomplete || (result == groupZombies && !procListsAllPIDs(proc)) {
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
