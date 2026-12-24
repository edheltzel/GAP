package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallerRetainsSourcesAndHonorsLocalInvocation(t *testing.T) {
	cacheOutput, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	var caches map[string]string
	if err := json.Unmarshal(cacheOutput, &caches); err != nil {
		t.Fatal(err)
	}
	repo, home, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range sources {
		if !strings.HasSuffix(src, "_test.go") {
			write(t, filepath.Join(repo, "cmd", "gap", src), readString(t, src))
		}
	}
	for _, name := range []string{"go.mod", "go.sum", "scripts/install.sh", "docs/tldr/gap.md", "docs/tldr/tldr.go"} {
		write(t, filepath.Join(repo, name), readString(t, filepath.Join("../..", name)))
	}
	writeInternalPackages(t, repo)
	write(t, filepath.Join(repo, "global", "AGENTS.md"), "policy\n")
	const config = "schema = \"2\"\n[components.%s]\nrepo = \"github.com/example/component\"\nref = \"master\"\nnames = []\n"
	write(t, filepath.Join(repo, "gap.toml"), strings.Replace(config, "%s", "remote", 1))
	commit, _ := gitFixture(t, repo, "skill\n")
	if _, err := git(repo, "tag", "v0.11.0-rc.1"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "gap.toml"), strings.Replace(config, "%s", "local", 1))
	remoteURL := (&url.URL{Scheme: "file", Path: repo}).String()
	binDir := filepath.Join(home, "bin")
	env := append(os.Environ(),
		"HOME="+home, "GOBIN="+binDir, "GOENV=off", "GOFLAGS=", "GOWORK=off",
		"SHELL=/bin/fish", "XDG_CONFIG_HOME=", "XDG_DATA_HOME=",
		"GOCACHE="+caches["GOCACHE"], "GOMODCACHE="+caches["GOMODCACHE"],
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url."+remoteURL+".insteadOf",
		"GIT_CONFIG_VALUE_0=https://github.com/edheltzel/GAP.git",
	)
	installer := filepath.Join(repo, "scripts", "install.sh")
	var retained []string
	for _, mode := range []string{"local", "piped", "piped-again"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command("sh", installer, "--source")
			want := "local"
			if mode != "local" {
				cmd = exec.Command("/bin/sh")
				cmd.Stdin = strings.NewReader(readString(t, installer))
				want = "remote"
			}
			cmd.Dir = elsewhere
			cmd.Env = env
			if mode != "local" {
				cmd.Env = append(append([]string{}, env...), "GAP_FROM_SOURCE=1")
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("installer: %v\n%s", err, out)
			}
			if got := readString(t, filepath.Join(home, ".config", "fish", "completions", "gap.fish")); !strings.Contains(got, "complete -c gap") {
				t.Fatalf("installer did not install fish completions for $SHELL:\n%s", got)
			}
			versionCmd := exec.Command(filepath.Join(binDir, "gap"), "--version")
			versionCmd.Dir, versionCmd.Env = elsewhere, env
			suffix := ""
			if mode == "local" {
				suffix = "-dirty"
			}
			wantVersion := "gap v0.11.0-rc.1 (devel+" + commit[:7] + suffix + ")\n"
			if out, err := versionCmd.CombinedOutput(); err != nil || string(out) != wantVersion {
				t.Fatalf("installed version: got %q (%v), want %q", out, err, wantVersion)
			}
			status := exec.Command(filepath.Join(binDir, "gap"), "status")
			status.Dir, status.Env = elsewhere, env
			out, err := status.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.HasPrefix(string(out), want+" ref=master commit=unpinned store=unpinned\n") {
				t.Fatalf("installed binary must read the %s checkout after installer exits: %v\n%s", want, err, out)
			}
			checkouts, err := filepath.Glob(filepath.Join(home, ".gap", "checkouts", "*"))
			if err != nil {
				t.Fatal(err)
			}
			if mode == "local" {
				if len(checkouts) != 0 {
					t.Fatal("local invocation cloned instead of using its checkout")
				}
				return
			}
			if len(checkouts) != len(retained)+1 {
				t.Fatalf("curl install must retain a new checkout: %v", checkouts)
			}
			for _, dir := range retained {
				if _, err := os.Stat(filepath.Join(dir, "global", "AGENTS.md")); err != nil {
					t.Fatalf("reinstall removed an earlier source checkout: %v", err)
				}
			}
			retained = checkouts
		})
	}
}

func TestInstallerReleaseWithoutGo(t *testing.T) {
	cmd := exec.Command("sh", "../../scripts/install_test.sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("release installer: %v\n%s", err, out)
	}
}
