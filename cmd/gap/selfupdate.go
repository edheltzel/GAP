package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"
)

var (
	releaseBase = "https://github.com/edheltzel/GAP/releases"
	selfPath    = os.Executable
	buildGap    = func(src, root, out string) error {
		flag, err := ldflagQuote(root)
		if err != nil {
			return err
		}
		cmd := exec.Command("go", "build", "-ldflags", "-X "+flag, "-o", out, "./cmd/gap")
		cmd.Dir = src
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
)

const maxReleaseBytes = 256 << 20

func selfUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "self-update",
		Short:   "Update the gap program itself",
		Example: "  gap self-update",
		Long: `self-update updates the gap program itself. It moves no package: moving packages to
newer commits is gap update, a different command. It also fast-forwards the GAP clone,
which can bring in a newer gap.lock for the default packages, installed by the next gap sync.

Source build (you cloned this repo and built gap from that clone with go build or
go install): self-update rebuilds from the same clone. It fetches origin's primary branch
(master), builds that commit with go build from a clean copy, so local files never reach
the binary, then fast-forwards the clone and replaces the running binary.

Release build (installed from a GitHub release by the install script): self-update
downloads the latest release for this OS and architecture, checks it against
checksums.txt, fast-forwards ~/.gap/checkout, and replaces the running binary. It never
moves to an older release.

Either way the clone must stay clean and on the primary branch origin/HEAD names (master
here). It is refused before the checked-out commit or the binary changes when it is on
another branch, has uncommitted changes to tracked files, has commits that are not on
origin, has no origin/HEAD, or when the update would overwrite an ignored local file; the
fetch may already have written fetch metadata such as FETCH_HEAD, but the primary tracking
ref advances only after the clone fast-forwards. A failed build or download leaves the
clone and the binary as they were.
It also fetches origin's release tags, because a source build takes its version name from them, and
ends with a warning when another gap comes first on PATH.
Run gap sync afterwards to publish.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return selfUpdate(newReport(os.Stdout))
		},
	}
}

func selfUpdate(out *report) error {
	exe, err := selfPath()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	root, err := sourceRoot()
	if err != nil {
		return err
	}
	if version == "" {
		if _, err := ldflagQuote(root); err != nil {
			return err
		}
	}
	before, target, tracked, err := fetchPrimary(root)
	if err != nil {
		return err
	}
	advance := func() error {
		if err := fastForward(root, before, target, tracked); err != nil {
			return err
		}
		if before == target {
			out.done(true, fmt.Sprintf("checkout %s already at %s", tildePath(root), short(target)))
		} else {
			out.done(true, fmt.Sprintf("checkout %s %s -> %s", tildePath(root), short(before), short(target)))
		}
		return nil
	}
	if version == "" {
		if err := replaceExe(exe, func(tmp string) error {
			if err := buildCommit(root, target, tmp); err != nil {
				return fmt.Errorf("go build of %s: %w; checkout and binary unchanged", short(target), err)
			}
			return advance()
		}); err != nil {
			return err
		}
		out.done(true, fmt.Sprintf("rebuilt %s from %s", tildePath(exe), short(target)))
	} else {
		tag, err := latestRelease()
		if err != nil {
			return err
		}
		switch cmp := semver.Compare(canonicalVersion(version), canonicalVersion(tag)); {
		case cmp == 0:
			if err := advance(); err != nil {
				return err
			}
			out.done(true, fmt.Sprintf("%s already at %s", tildePath(exe), tag))
		case cmp > 0:
			if err := advance(); err != nil {
				return err
			}
			out.done(true, fmt.Sprintf("%s %s is newer than the latest release %s; kept", tildePath(exe), version, tag))
		default:
			if err := replaceExe(exe, func(tmp string) error {
				if err := downloadRelease(tag, tmp); err != nil {
					return err
				}
				return advance()
			}); err != nil {
				return err
			}
			out.done(true, fmt.Sprintf("%s %s -> %s", tildePath(exe), version, tag))
		}
	}
	installManual(out, exe)
	installTldrFrom(out, exe)
	out.next(syncStep(nil, "publish the updated policy and install the locked packages"))
	reportPathShadow(out, exe)
	return nil
}

func fetchPrimary(root string) (before, target, tracked string, err error) {
	originHead, err := git(root, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", "", "", fmt.Errorf("%s: origin/HEAD is not set; run git -C %s remote set-head origin --auto", root, root)
	}
	primary := strings.TrimPrefix(originHead, "refs/remotes/origin/")
	head, _ := git(root, "symbolic-ref", "--quiet", "HEAD")
	branch := strings.TrimPrefix(head, "refs/heads/")
	if branch != primary {
		return "", "", "", fmt.Errorf("%s is on %q, not %s; switch it to %s, then run gap self-update again", root, branch, primary, primary)
	}
	dirty, err := git(root, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return "", "", "", err
	}
	if dirty != "" {
		return "", "", "", fmt.Errorf("%s has uncommitted changes; commit or move them, then run gap self-update again", root)
	}
	if before, err = git(root, "rev-parse", "HEAD"); err != nil {
		return "", "", "", err
	}
	tracked, _ = git(root, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+primary)
	tagsBefore, _ := git(root, "for-each-ref", "--format=%(refname) %(objectname)", "refs/tags")
	git(root, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-prune", "--refmap=", "origin", "refs/tags/*:refs/tags/*", "^refs/tags/"+primary)
	if tagsAfter, _ := git(root, "for-each-ref", "--format=%(refname) %(objectname)", "refs/tags"); tagsAfter != tagsBefore {
		markMutated()
	}
	if _, err := git(root, "fetch", "--quiet", "--no-tags", "--refmap=", "origin", "refs/heads/"+primary); err != nil {
		return "", "", "", err
	}
	markMutated()
	if target, err = git(root, "rev-parse", "FETCH_HEAD"); err != nil {
		return "", "", "", err
	}
	if _, err := git(root, "merge-base", "--is-ancestor", before, target); err != nil {
		return "", "", "", fmt.Errorf("%s has commits that are not on origin/%s; push or move them, then run gap self-update again", root, primary)
	}
	return before, target, tracked, nil
}

func fastForward(root, before, target, tracked string) error {
	if head, err := git(root, "rev-parse", "HEAD"); err != nil || head != before {
		return fmt.Errorf("%s moved during the update; binary unchanged, run gap self-update again", root)
	}
	if _, err := git(root, "merge", "--ff-only", "--no-overwrite-ignore", "--quiet", target); err != nil {
		return fmt.Errorf("%s cannot fast-forward to %s: %w; binary unchanged", root, short(target), err)
	}
	if head, err := git(root, "rev-parse", "HEAD"); err != nil || head != target {
		return fmt.Errorf("%s is not at %s after the fast-forward; binary unchanged", root, short(target))
	}
	originHead, err := git(root, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err != nil {
		return err
	}
	old := tracked
	if old == "" {
		old = strings.Repeat("0", len(target))
	}
	git(root, "update-ref", originHead, target, old)
	return nil
}

func replaceExe(exe string, write func(tmp string) error) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".gap.self-update-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	f.Close()
	defer os.Remove(tmp)
	if err := write(tmp); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, exe)
}

func latestRelease() (string, error) {
	client := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(releaseBase + "/latest")
	if err != nil {
		return "", fmt.Errorf("latest gap release: %w", err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if !strings.Contains(loc, "/releases/tag/") {
		return "", fmt.Errorf("latest gap release: %s did not redirect to a tag", releaseBase+"/latest")
	}
	return path.Base(loc), nil
}

func ldflagQuote(root string) (string, error) {
	s := "main.sourceRootFor=" + root
	switch {
	case !strings.Contains(s, "'"):
		return "'" + s + "'", nil
	case !strings.Contains(s, `"`):
		return `"` + s + `"`, nil
	}
	return "", fmt.Errorf("%s holds both ' and \"; go build -ldflags cannot pass that path, so move the checkout and reinstall: %s", root, installHint)
}

func canonicalVersion(v string) string {
	return "v" + strings.TrimPrefix(v, "v")
}

func buildCommit(root, commit, out string) error {
	dir, err := os.MkdirTemp("", "gap-self-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	if _, err := git(root, "worktree", "add", "--quiet", "--detach", src, commit); err != nil {
		return err
	}
	defer git(root, "worktree", "remove", "--force", src)
	return buildGap(src, root, out)
}

func releaseArchive() (string, error) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" || runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return "", fmt.Errorf("no gap release for %s/%s; install Go and run the installer: %s", runtime.GOOS, runtime.GOARCH, installHint)
	}
	return fmt.Sprintf("gap_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH), nil
}

func fetch(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxReleaseBytes {
		return nil, fmt.Errorf("%s: larger than %d bytes", url, maxReleaseBytes)
	}
	return body, nil
}

func downloadRelease(tag, dst string) error {
	archive, err := releaseArchive()
	if err != nil {
		return err
	}
	base := releaseBase + "/download/" + tag + "/"
	sums, err := fetch(base + "checksums.txt")
	if err != nil {
		return err
	}
	want := ""
	for line := range strings.Lines(string(sums)) {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == archive {
			want = fields[0]
		}
	}
	if want == "" {
		return fmt.Errorf("checksums.txt for %s has no entry for %s; nothing installed", tag, archive)
	}
	body, err := fetch(base + archive)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("checksum mismatch for %s (want %s, got %s); nothing installed", archive, want, got)
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%s has no gap binary; nothing installed", archive)
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || path.Clean(h.Name) != "gap" {
			continue
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, io.LimitReader(tr, maxReleaseBytes)); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
}
