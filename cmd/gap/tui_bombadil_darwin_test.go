package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const bombadilSandbox = `(version 1)
(allow default)
(deny network*)
(deny file-write*)
(allow file-write* (subpath %q) (subpath "/dev"))
(deny file-read* (subpath %q))
`

func TestTUIBombadil(t *testing.T) {
	bombadil := os.Getenv("GAP_BOMBADIL")
	if bombadil == "" {
		t.Skip("set GAP_BOMBADIL to the bombadil binary to explore the TUI")
	}
	spec, err := filepath.Abs(filepath.Join("testdata", "tui.bombadil.ts"))
	if err != nil {
		t.Fatal(err)
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}

	e := newUtilityEnv(t, "schema = \"1\"\nname = \"util\"\nskills = [\"util-skill\"]\n")
	trustedUtilities(t, e, "ua", "ub", "uc", "ud", "ue", "uf")
	if err := recordProject(e.home, e.project); err != nil {
		t.Fatal(err)
	}
	world := filepath.Dir(e.home)
	if filepath.Dir(e.repo) != world || filepath.Dir(e.project) != world {
		t.Fatalf("fixture folders do not share %s", world)
	}

	out, err := os.MkdirTemp("", "gap-bombadil-")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(out, "gap")
	if output, err := exec.Command("/bin/cp", self, binary).CombinedOutput(); err != nil {
		t.Fatalf("copy %s: %v\n%s", self, err, output)
	}
	snapshot := filepath.Join(out, "snapshot")
	if err := os.CopyFS(snapshot, os.DirFS(world)); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(out, "sandbox.sb")
	write(t, profile, fmt.Sprintf(bombadilSandbox, canonicalRoot(world), canonicalRoot(account.HomeDir)))
	reset := filepath.Join(out, "reset.sh")
	write(t, reset, `: "${GAP_BINARY:?}" "${GAP_WORLD:?}"
pkill -KILL -f "$GAP_BINARY [a-z]"
tries=0
until find "$GAP_WORLD" -mindepth 1 -delete; do
	tries=$((tries + 1))
	[ "$tries" -lt 50 ] || exit 1
	sleep 0.1
done
`)
	launcher := filepath.Join(out, "gap.sh")
	write(t, launcher, `set -eu
/bin/sh "$GAP_RESET"
cp -Rp "$GAP_SNAPSHOT/." "$GAP_WORLD"
mkdir -p "$TMPDIR"
cd "$GAP_PROJECT"
exec sandbox-exec -f "$GAP_PROFILE" "$GAP_BINARY" tui
`)

	args := []string{"terminal", "fuzz", "--swarm", "--time-limit-run", "12s", "--time-limit-fuzz", cmp.Or(os.Getenv("GAP_BOMBADIL_TIME"), "1m")}
	if trace := os.Getenv("GAP_BOMBADIL_REPRODUCE"); trace != "" {
		args = []string{"terminal", "test", "--reproduce", trace}
	}
	args = append(args, "--specification", spec, "--quiescence-timeout-ms", "60", "--output-path", filepath.Join(out, "trace.bin"), "--", "/bin/sh", launcher)
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-15*time.Second))
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, bombadil, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = out
	cmd.Env = []string{
		"HOME=" + e.home, "TMPDIR=" + filepath.Join(world, "tmp"), "PATH=/usr/bin:/bin", "TERM=xterm-256color",
		"VISUAL=/usr/bin/true", "GIT_CONFIG_NOSYSTEM=1", "GAP_TEST_AS_GAP=1", "GAP_TEST_SOURCE=" + e.repo,
		"GAP_WORLD=" + world, "GAP_SNAPSHOT=" + snapshot, "GAP_PROFILE=" + profile,
		"GAP_PROJECT=" + e.project, "GAP_BINARY=" + binary, "GAP_RESET=" + reset,
	}
	t.Cleanup(func() {
		clean := exec.Command("/bin/sh", reset)
		clean.Env = cmd.Env
		if output, err := clean.CombinedOutput(); err != nil {
			t.Errorf("reset: %v\n%s", err, output)
		}
	})
	report, err := cmd.CombinedOutput()
	summary := string(report)
	if last := strings.LastIndex(summary, "Worker  Run"); last >= 0 {
		summary = summary[last:]
	}
	t.Logf("traces: %s\n%s", out, summary)
	if err != nil {
		t.Fatalf("bombadil: %v", err)
	}
}
