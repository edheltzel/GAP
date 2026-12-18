package main

import (
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"
)

func TestVersionFromBuild(t *testing.T) {
	rev := []debug.BuildSetting{{Key: "vcs.revision", Value: "3c7875f0123456789"}}
	dirty := append(rev, debug.BuildSetting{Key: "vcs.modified", Value: "true"})
	cases := []struct {
		name, release, module string
		settings              []debug.BuildSetting
		want                  string
	}{
		{"release without v", "0.10.0", "", nil, "v0.10.0"},
		{"release with v", "v0.10.0", "", nil, "v0.10.0"},
		{"exact prerelease", "", "v0.11.0-rc.1", rev, "v0.11.0-rc.1 (devel+3c7875f)"},
		{"source at a tag", "", "v0.10.0", rev, "v0.10.0 (devel+3c7875f)"},
		{"source at a dirty tag", "", "v0.10.0+dirty", dirty, "v0.10.0 (devel+3c7875f-dirty)"},
		{"source past a tag", "", "v0.10.1-0.20261208191200-3c7875f01234", rev, "v0.10.0 (devel+3c7875f)"},
		{"dirty source past a tag", "", "v0.10.1-0.20261208191200-3c7875f01234+dirty", dirty, "v0.10.0 (devel+3c7875f-dirty)"},
		{"source past a pre-release", "", "v0.11.0-rc.1.0.20261208191200-3c7875f01234", rev, "v0.11.0-rc.1 (devel+3c7875f)"},
		{"source without module version", "", "(devel)", rev, "devel+3c7875f"},
		{"dirty source without module version", "", "(devel)", dirty, "devel+3c7875f-dirty"},
		{"empty module version", "", "", rev, "devel+3c7875f"},
		{"no revision", "", "(devel)", nil, ""},
		{"no build info", "", "", nil, ""},
	}
	for _, c := range cases {
		info := &debug.BuildInfo{Main: debug.Module{Version: c.module}, Settings: c.settings}
		if got := versionFrom(c.release, info); got != c.want {
			t.Errorf("%s: versionFrom(%q, %q) = %q, want %q", c.name, c.release, c.module, got, c.want)
		}
	}
}

func TestVersionFlagPrintsNameAndVersion(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gap")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=0.10.0", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("gap --version: %v\n%s", err, out)
	}
	if string(out) != "gap v0.10.0\n" {
		t.Fatalf("gap --version printed %q, want %q", out, "gap v0.10.0\n")
	}
}
