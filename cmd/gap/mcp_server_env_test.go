package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestMCPServerIsolatedEnvironment(t *testing.T) {
	const child = "GAP_ENV_FIXTURE"
	if os.Getenv(child) != "1" {
		home := t.TempDir()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMCPServerIsolatedEnvironment$")
		cmd.Env = []string{"HOME=" + home, "TMPDIR=" + os.TempDir(), "PATH=" + os.Getenv("PATH"), "XDG_STATE_HOME=" + home, "GIT_DIR=" + home, child + "=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture environment: %v\n%s", err, out)
		}
		return
	}
	if got := os.Getenv("GIT_CONFIG_NOSYSTEM"); got != "1" {
		t.Fatalf("fixture system git config not disabled: %q", got)
	}
	for _, kv := range os.Environ() {
		if kv == "GIT_CONFIG_NOSYSTEM=1" {
			continue
		}
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "XDG_") || strings.HasPrefix(k, "GIT_") {
			t.Errorf("inherited %s", k)
		}
	}
}
