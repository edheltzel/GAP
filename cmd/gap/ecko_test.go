package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const eckoInstallScript = "#!/bin/sh\nif [ \"$1\" = --list-installed ]; then touch \"$HOME/probed\"; printf 'codex\\nclaude\\n'; exit 0; fi\nexit 0\n"

func eckoManifest(install string) string {
	return fmt.Sprintf("schema = \"1\"\nname = \"Ecko\"\n[hooks]\ninstall = %q\nuninstall = %q\ndoctor = \"true\"\n", install, "touch \"$HOME/uninstalled\"")
}

func newEckoEnv(t *testing.T, install string, trusted bool) *utilityEnv {
	t.Helper()
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	e := newUtilityEnv(t, eckoManifest(install))
	quietStdout(t)
	write(t, filepath.Join(e.remote, "scripts", "install.sh"), eckoInstallScript)
	if err := os.Chmod(filepath.Join(e.remote, "scripts", "install.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitAll(t, e.remote)
	if trusted {
		write(t, userConfigFile(e.home), fmt.Sprintf("[trust]\nrepos = [%q, \"edheltzel/*\", \"someone/*\"]\n", e.remote))
	}
	return e
}

func (e *utilityEnv) addAs(t *testing.T, id, repo string) {
	t.Helper()
	if code := run(addGlobalArgs("add", e.remote, "--id", id)); code != 0 {
		t.Fatalf("adding %s exited %d", id, code)
	}
	config := userConfigFile(e.home)
	write(t, config, strings.ReplaceAll(readString(t, config), fmt.Sprintf("%q", e.remote)+"\n", fmt.Sprintf("%q", repo)+"\n"))
	if got := readConfigComponents(t, config)[id].(map[string]any)["repo"]; got != repo {
		t.Fatalf("%s repo = %v", id, got)
	}
}

func TestAddRefusesSecondEckoRegistration(t *testing.T) {
	for _, c := range []struct{ id, repo, source string }{
		{"echo", "github.com/edheltzel/Echo", "github.com/edheltzel/Ecko"},
		{"ecko", "github.com/edheltzel/Ecko", "github.com/edheltzel/Echo"},
	} {
		t.Run(c.id, func(t *testing.T) {
			e := newEckoEnv(t, "scripts/install.sh", true)
			e.addAs(t, c.id, c.repo)
			before := readString(t, userConfigFile(e.home))
			code := 0
			_, stderr := captureStd(t, func() { code = run(addGlobalArgs("add", c.source)) })
			if code == 0 {
				t.Fatal("a second registration of the Ecko service was accepted")
			}
			if !strings.Contains(stderr, "gap update "+c.id) || !strings.Contains(stderr, "gap remove "+c.id) {
				t.Fatalf("refusal does not explain the upgrade path:\n%s", stderr)
			}
			if readString(t, userConfigFile(e.home)) != before {
				t.Fatal("the refused add changed the user config")
			}
		})
	}
}

func TestRemoveKeepsSharedEckoService(t *testing.T) {
	e := newEckoEnv(t, "scripts/install.sh", true)
	e.addAs(t, "echo", "github.com/edheltzel/Echo")
	e.addAs(t, "ecko", "github.com/edheltzel/Ecko")
	if code := run([]string{"remove", "echo"}); code != 0 {
		t.Fatalf("remove echo exited %d", code)
	}
	if e.exists("uninstalled") {
		t.Fatal("removing echo uninstalled the service ecko still manages")
	}
	components := readConfigComponents(t, userConfigFile(e.home))
	if _, kept := components["ecko"]; !kept {
		t.Fatal("removing echo dropped ecko")
	}
	if _, kept := components["echo"]; kept {
		t.Fatal("echo is still registered")
	}
	if code := run([]string{"remove", "ecko"}); code != 0 {
		t.Fatalf("remove ecko exited %d", code)
	}
	if !e.exists("uninstalled") {
		t.Fatal("removing the last registration skipped the uninstall hook")
	}
}
