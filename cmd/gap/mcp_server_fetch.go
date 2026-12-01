package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var gapGithubPackage = regexp.MustCompile(`^github\.com/[A-Za-z0-9][A-Za-z0-9.-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)

type gapFetch func(context.Context, string, component, lockEntryM1, bool) (lockEntryM1, error)

func gapGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "http.followRedirects=false", "-c", "gc.auto=0", "-c", "fetch.recurseSubmodules=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	out := gapBoundedOutput{Limit: 1 << 20}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.Truncated {
		return "", errors.New("could not read locked Git source")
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
