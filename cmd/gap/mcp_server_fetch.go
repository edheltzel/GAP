package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var gapGithubPackage = regexp.MustCompile(`^github\.com/[A-Za-z0-9][A-Za-z0-9.-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)

var gapGitDirLog string

type gapFetch func(context.Context, string, component, lockEntryM1, bool) (lockEntryM1, error)

func gapGit(ctx context.Context, dir string, args ...string) (string, error) {
	return gapGitAt(ctx, nil, dir, args...)
}

func gapGitAt(ctx context.Context, root *os.Root, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "http.followRedirects=false", "-c", "gc.auto=0", "-c", "fetch.recurseSubmodules=false"}, args...)...)
	cmd.Dir = dir
	var pinned *os.File
	var opened os.FileInfo
	var gitEnv []string
	if root != nil {
		var err error
		pinned, err = root.Open(".")
		if err != nil {
			return "", err
		}
		defer pinned.Close()
		opened, err = pinned.Stat()
		if err != nil {
			return "", err
		}
		gitDir, err := root.Open(".git")
		if err != nil {
			return "", err
		}
		defer gitDir.Close()
		cmd.Dir = "/dev/fd/" + strconv.Itoa(int(pinned.Fd()))
		gitEnv = []string{"GIT_DIR=/dev/fd/" + strconv.Itoa(int(gitDir.Fd()))}
	}
	if log := gapGitDirLog; log != "" {
		f, err := os.OpenFile(log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return "", err
		}
		_, err = fmt.Fprintln(f, cmd.Dir)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	cmd.Env = append(gitEnv, "PATH="+os.Getenv("PATH"), "HOME="+dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	cmd.WaitDelay = time.Second
	out := gapBoundedOutput{Limit: 1 << 20}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.Truncated {
		return "", errors.New("could not read locked Git source")
	}
	if pinned != nil {
		again, err := pinned.Stat()
		if err != nil || !os.SameFile(opened, again) {
			return "", errors.New("private checkout replaced during verification")
		}
	}
	return strings.TrimSpace(out.buf.String()), nil
}
func stageGapPackage(ctx context.Context, dir string, c component, locked lockEntryM1, latest bool) (lockEntryM1, error) {
	pin := locked
	if !gapGithubPackage.MatchString(c.Repo) {
		return pin, &axiError{Code: "SOURCE_NOT_ALLOWED", Message: "Only configured GitHub packages can be fetched."}
	}
	if _, err := gapGit(ctx, dir, "init", "-q", "--template="); err != nil {
		return pin, err
	}
	ref := locked.Commit
	if latest {
		ref = c.Ref
	}
	if ref == "" {
		ref = "HEAD"
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \n\t:\\") {
		return pin, errors.New("invalid package ref")
	}
	url := "https://" + c.Repo + ".git"
	if _, e := gapGit(ctx, dir, "fetch", "--quiet", "--depth=1", "--no-tags", "--no-recurse-submodules", "--", url, ref); e != nil {
		return pin, e
	}
	if _, e := gapGit(ctx, dir, "checkout", "--quiet", "--detach", "FETCH_HEAD"); e != nil {
		return pin, e
	}
	commit, e := gapGit(ctx, dir, "rev-parse", "HEAD")
	if e != nil {
		return pin, e
	}
	tree, e := gapGit(ctx, dir, "rev-parse", "HEAD^{tree}")
	if e != nil {
		return pin, e
	}
	pin = lockEntryM1{Ref: c.Ref, Commit: commit, Tree: tree}
	if !isHexLen(commit, 40) || !isHexLen(tree, 40) || !latest && (commit != locked.Commit || tree != locked.Tree) {
		return pin, &axiError{Code: codeChanged, Message: "Fetched tree differs from the package lock."}
	}
	if _, e := os.Lstat(filepath.Join(dir, ".gitmodules")); !os.IsNotExist(e) {
		return pin, &axiError{Code: "SOURCE_NOT_ALLOWED", Message: "Submodules require local review."}
	}
	return pin, nil
}
