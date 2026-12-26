package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var lookPathGap = func() (string, error) { return exec.LookPath("gap") }

var gapVersionOf = func(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "GAP_FORMAT=human")
	buf := gapBoundedOutput{Limit: 4096}
	cmd.Stdout = &buf
	err := cmd.Run()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(buf.buf.String()), "\n")
	return line
}

func relativePathEntry(path string) bool {
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			return true
		}
	}
	return false
}

func dotDotPathEntry(path string) bool {
	for _, dir := range filepath.SplitList(path) {
		if slices.Contains(strings.Split(filepath.ToSlash(dir), "/"), "..") {
			return true
		}
	}
	return false
}

func reportPathShadow(out *report, exe string) {
	if msg := pathShadow(exe); msg != "" {
		out.warn("Warning: "+msg, "another gap comes first on PATH", msg)
		if data, ok := axiRun.data.(*statusData); ok {
			data.PathShadow = msg
		}
	}
}

// pathShadow says plainly when typing gap runs a different program than exe.
// It returns "" when exe is the first gap on PATH or no gap is on PATH.
func pathShadow(exe string) string {
	if filepath.Base(exe) != "gap" || goBuildPath(exe) || underGoCache(exe) || dotDotPathEntry(os.Getenv("PATH")) {
		return ""
	}
	found, err := lookPathGap()
	dot := errors.Is(err, exec.ErrDot)
	if err != nil && !dot {
		return ""
	}
	realFound, realExe := found, exe
	if real, err := filepath.EvalSymlinks(found); err == nil {
		realFound = real
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		realExe = real
	}
	if realFound == realExe || sameFile(realFound, realExe) {
		return ""
	}
	version := ""
	if !dot && filepath.IsAbs(found) && !relativePathEntry(os.Getenv("PATH")) {
		version = gapVersionOf(found)
	}
	if version == "" {
		version = "version unknown"
	}
	return fmt.Sprintf("typing gap runs %s (%s), not %s. To use %s, put %s before %s in PATH. Delete %s only after that works and you no longer want it.",
		tildePath(found), version, tildePath(exe), tildePath(exe), tildePath(filepath.Dir(exe)), tildePath(filepath.Dir(found)), tildePath(found))
}

func underGoCache(exe string) bool {
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		return false
	}
	rel, err := filepath.Rel(cache, exe)
	return err == nil && !strings.HasPrefix(rel, "..")
}

func goBuildPath(exe string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(exe), "/") {
		rest, ok := strings.CutPrefix(seg, "go-build")
		if ok && strings.Trim(rest, "0123456789") == "" {
			return true
		}
	}
	return false
}
