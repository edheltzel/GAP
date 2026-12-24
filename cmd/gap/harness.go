package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// harness is one agent GAP delivers to. An empty policy is Codex, whose file lives under CODEX_HOME.
// commands is the folder the harness loads user slash commands from; empty means GAP publishes no commands there.
// mcp registers servers through the harness's own CLI. Add a path or CLI only after proving the harness loads it.
// homeEnv names an environment variable that moves the harness home; policy is then relative to that home, which defaults to homeDir under $HOME.
type harness struct {
	name     string
	policy   string
	cursor   bool
	commands string
	mcp      *mcpCLI
	homeEnv  string
	homeDir  string
}

var harnesses = []harness{
	{name: "claude", policy: ".claude/rules/global-agent-policy.md", commands: ".claude/commands", mcp: claudeMCP, homeDir: ".claude"},
	{name: "pi", policy: ".pi/agent/APPEND_SYSTEM.md", commands: ".pi/agent/prompts", mcp: piMCP, homeDir: ".pi"},
	{name: "omp", policy: ".omp/agent/APPEND_SYSTEM.md", commands: ".omp/agent/commands", homeDir: ".omp"},
	{name: "codex", mcp: codexMCP},
	{name: "cursor", policy: ".cursor/rules/global-agent-policy.mdc", cursor: true, homeDir: ".cursor"},
	{name: "empryo", policy: ".empryo/EMPRYO.md", homeDir: ".empryo"},
	{name: "jcode", policy: "prompt-overlay.md", homeEnv: "JCODE_HOME", homeDir: ".jcode"},
}

// resolveHarnessHome returns the harness home from its environment variable. Empty means unset; a relative value is refused.
func resolveHarnessHome(name, env, fallback string) (string, error) {
	if env == "" {
		return fallback, nil
	}
	if !filepath.IsAbs(env) {
		return "", fmt.Errorf("%s must be an absolute path: %s", name, env)
	}
	return env, nil
}

// harnessHome resolves a harness home from homeEnv. Unlike CODEX_HOME, a set but empty value is refused:
// jcode reads it as an empty path and loads its files from the working folder.
func harnessHome(h harness, home string) (string, error) {
	env, set := os.LookupEnv(h.homeEnv)
	if set && env == "" {
		return "", fmt.Errorf("%s is set but empty, so %s would read %s from its working folder; unset it", h.homeEnv, h.name, h.policy)
	}
	return resolveHarnessHome(h.homeEnv, env, filepath.Join(home, h.homeDir))
}

type policyDest struct {
	dest   string
	cursor bool
}

func policyDests(home, codexPolicy string) ([]policyDest, error) {
	dests := make([]policyDest, 0, len(harnesses))
	for _, h := range harnesses {
		dest := codexPolicy
		if h.policy != "" {
			var err error
			if dest, err = harnessPolicyPath(h, home); err != nil {
				return nil, err
			}
		}
		dests = append(dests, policyDest{dest, h.cursor})
	}
	return dests, nil
}

func harnessPolicyPath(h harness, home string) (string, error) {
	if h.policy == "" {
		codexHome, err := resolveCodexHome(os.Getenv("CODEX_HOME"), home)
		if err != nil {
			return "", err
		}
		return filepath.Join(codexHome, "gap", "global-agent-policy.md"), nil
	}
	base := home
	if h.homeEnv != "" {
		var err error
		if base, err = harnessHome(h, home); err != nil {
			return "", err
		}
	}
	return filepath.Join(base, filepath.FromSlash(h.policy)), nil
}

type harnessState struct {
	name      string
	installed bool
	policy    string
	detail    string
}

const (
	policyCurrent = "current"
	policyStale   = "stale"
	policyMissing = "missing"
	policyNA      = "n/a"
	policyUnread  = "unreadable"
	policyForeign = "foreign"
)

var harnessInstalled = func(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func harnessReport(home, repoRoot string) []harnessState {
	return harnessReportWith(home, repoRoot, readRegular)
}

func gapHarnessReport(ctx context.Context, home, repoRoot string) []harnessState {
	return harnessReportWith(home, repoRoot, func(path string) ([]byte, error) { return readRegularBounded(ctx, path, 2<<20) })
}

func harnessReportWith(home, repoRoot string, read func(string) ([]byte, error)) []harnessState {
	personal, perr := resolvePersonal(home, repoRoot, false)
	policy, err := effectivePolicy(policyInput{read: func(rel string) ([]byte, error) { return read(filepath.Join(repoRoot, filepath.FromSlash(rel))) }, docs: filepath.Join(repoRoot, "global", "docs", "agents"), personal: personal})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = perr
	}
	payload := policy.body
	states := make([]harnessState, 0, len(harnesses))
	for _, h := range harnesses {
		s := harnessState{name: h.name}
		s.installed = harnessInstalled(h.name)
		switch dest, derr := harnessPolicyPath(h, home); {
		case err != nil:
			s.policy, s.detail = policyUnread, err.Error()
		case derr != nil:
			s.policy, s.detail = policyUnread, derr.Error()
		default:
			s.policy, s.detail = policyStateWith(dest, payload, read)
		}
		states = append(states, s)
	}
	return states
}

func policyState(dest, payload string) (string, string) {
	return policyStateWith(dest, payload, readRegular)
}

func policyStateWith(dest, payload string, read func(string) ([]byte, error)) (string, string) {
	if dest == "" {
		return policyNA, ""
	}
	if info, err := os.Lstat(dest); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return policyForeign, ""
	}
	b, err := read(dest)
	if errors.Is(err, fs.ErrNotExist) {
		return policyMissing, ""
	}
	if err != nil {
		return policyUnread, err.Error()
	}
	inner, ok := blockInner(string(b))
	switch {
	case !ok:
		return policyMissing, ""
	case inner == payload:
		return policyCurrent, ""
	default:
		return policyStale, ""
	}
}

func readRegular(path string) ([]byte, error) {
	return readRegularBounded(context.Background(), path, -1)
}

func readRegularBounded(ctx context.Context, path string, limit int64) ([]byte, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if limit < 0 {
		return io.ReadAll(f)
	}
	if info.Size() > limit {
		return nil, errors.New("oversized policy")
	}
	var out []byte
	var buf [32 << 10]byte
	for {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		n, e := f.Read(buf[:])
		if int64(len(out)+n) > limit {
			return nil, errors.New("oversized policy")
		}
		out = append(out, buf[:n]...)
		if e == io.EOF {
			return out, nil
		}
		if e != nil {
			return nil, e
		}
	}
}

func commandDests(home, name string) []string {
	var dests []string
	for _, h := range harnesses {
		if h.commands != "" {
			dests = append(dests, filepath.Join(home, filepath.FromSlash(h.commands), name))
		}
	}
	return dests
}

func harnessNamed(name string) harness {
	for _, h := range harnesses {
		if h.name == name {
			return h
		}
	}
	return harness{name: name}
}
