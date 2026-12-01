package main

import "golang.org/x/sys/unix"

func init() {
	foregroundStopped = func(pid int) bool {
		const stopped = 4
		info, e := unix.SysctlKinfoProc("kern.proc.pid", pid)
		return e == nil && info.Proc.P_stat == stopped
	}
}
