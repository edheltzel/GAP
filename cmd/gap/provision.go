package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func initialProjectConfig(root, profile string) (string, error) {
	slug := filepath.Base(root)
	if !utf8.ValidString(slug) {
		return "", fmt.Errorf("project folder name %q must be valid UTF-8 for a TOML slug", slug)
	}
	return "profile = " + tomlString(profile) + "\nslug = " + tomlString(slug) + "\n", nil
}

func initProject(root, profile string, adopt bool) error {
	if adopt {
		for _, name := range []string{"AGENTS.md", "CLAUDE.md", "todo.txt", "forge", ".codegraph", ".empryo", "package.json", "go.mod", "Cargo.toml", "Package.swift"} {
			if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
				fmt.Println("Found " + name)
			}
		}
	}
	config := filepath.Join(root, ".gap", "gap.toml")
	_, err := os.Lstat(config)
	newConfig := errors.Is(err, os.ErrNotExist)
	if err != nil && !newConfig {
		return fmt.Errorf("read project configuration %s: %w", config, err)
	}
	var configText string
	if newConfig {
		configText, err = initialProjectConfig(root, profile)
		if err != nil {
			return err
		}
	} else {
		b, err := os.ReadFile(config)
		if err != nil {
			return fmt.Errorf("read project configuration %s: %w", config, err)
		}
		configText = string(b)
	}
	doc, err := parseTOML(configText)
	if err != nil {
		return fmt.Errorf("fix project configuration %s before running gap init: %w", config, err)
	}
	slug, ok := doc["slug"].(string)
	if !ok || strings.TrimSpace(slug) == "" || strings.IndexByte(slug, 0) >= 0 {
		return fmt.Errorf("%s: set slug to a non-empty string without NUL before running gap init", config)
	}
	if newConfig {
		if err := writeAtomic(config, configText); err != nil {
			return err
		}
		fmt.Println(config)
	}
	crew := profile == "crew" || doc["profile"] == "crew"
	path := filepath.Join(root, "AGENTS.md")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to append policy pointer to non-regular file %s", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(data)
	switch {
	case adopt && err == nil:
		fmt.Println("Keeping adopted file " + path)
	case strings.Contains(text, gapBegin) || strings.Contains(text, gapEnd):
		fmt.Println("Keeping marked file " + path)
	default:
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		text += gapBegin + "\nFollow the [GAP global agent policy](https://github.com/edheltzel/GAP/blob/master/global/AGENTS.md).\n" + gapEnd + "\n"
		if err := writeAtomic(path, text); err != nil {
			return err
		}
		fmt.Println(path)
	}
	if crew {
		return nil
	}
	if err := provisionBreadcrumb(slug); err != nil {
		return err
	}
	noteProject(root)
	return nil
}

func runComponentCommand(dir, command string) error {
	return runComponentCommandTo(dir, command, os.Stdout)
}

func runComponentCommandTo(dir, command string, stdout io.Writer) error {
	var err error
	markMutated()
	activeProgress.suspended(func() {
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = dir
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, os.Stderr
		err = cmd.Run()
	})
	return err
}

func doctorAll() error {
	work := beginWorking("Reading gap.toml and verifying stores")
	defer work.end()
	home, repoRoot, err := gapHomes()
	if err != nil {
		return err
	}
	projectRoot, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	d, lk, err := effectivePins(repoRoot, home, projectRoot, "")
	if err != nil {
		return err
	}
	gate, err := newHookGate(home)
	if err != nil {
		return err
	}
	out := newReport(os.Stdout)
	data := newDoctorData()
	bad := false
	var missing []string
	var rows [][]string
	crewBad := false
	crew := agentMode() && d.Profile == "crew"
	ids := sortedIDs(d.Components)
	for i, id := range ids {
		c := d.Components[id]
		pin, pinned := lk.Components[id]
		if !pinned {
			rows = append(rows, []string{id, "no locked version; run " + lockRepair(id, c)})
			data.add(id, "unlocked", rows[len(rows)-1][1])
			bad = true
			continue
		}
		dir := storePath(home, id, pin.Commit)
		work.set(fmt.Sprintf("Verifying %s store (%d/%d)", id, i+1, len(ids)))
		state, err := storeState(dir, pin.Tree)
		if err != nil {
			return err
		}
		if state != storeOK {
			detail := "locked source checkout " + state + "; run " + withOutputFlags(syncLine([]string{id}))
			if state == storeChanged {
				detail += " after inspecting local changes"
			}
			switch {
			case crew:
				detail, crewBad = "locked source checkout "+state+"; a person must review it", true
			case agentMode() && state == storeChanged:
				detail = "locked source checkout changed; a person must review it"
				storeChangedIssue(id)
			}
			rows = append(rows, []string{id, detail})
			data.add(id, "store "+state, detail)
			bad = true
			if state == storeMissing {
				missing = append(missing, id)
			}
			continue
		}
		if c.User && eckoRepo(c.Repo) && !eckoSourceMatches(dir, c.Repo) {
			detail := "locked source origin is missing or differs from configured repository; inspect the source configuration, then run gap sync --only " + cliArg(id) + " to refetch before doctor"
			rows = append(rows, []string{id, detail})
			data.add(id, "source mismatch", detail)
			bad = true
			continue
		}
		if c.Doctor == "" {
			rows = append(rows, []string{id, "no doctor configured"})
			data.add(id, "none", "no doctor configured")
			continue
		}
		work.end()
		if !gate.approve(c, "doctor", c.Doctor) {
			rows = append(rows, []string{id, "doctor hook not approved"})
			data.add(id, "untrusted", "doctor hook not approved")
			bad = true
			continue
		}
		rows = append(rows, []string{id, c.Doctor})
		var stdout io.Writer = os.Stdout
		var hookOut bytes.Buffer
		if data != nil {
			stdout = &hookOut
		}
		if err := runComponentCommandTo(dir, c.Doctor, stdout); err != nil {
			fmt.Fprintf(os.Stderr, "%s doctor: %v\n", id, err)
			data.add(id, "failed", c.Doctor+": "+err.Error())
			bad = true
		} else {
			data.add(id, "ok", c.Doctor)
		}
		data.output(id, hookOut.String())
		if probesEckoAdapters(gate, id, c) {
			if err := recordEckoAdapters(home, id, dir, lk); err != nil {
				return err
			}
		}
	}
	work.end()
	if len(rows) > 0 {
		out.doctorTable(rows)
	}
	var harnesses [][]string
	for _, harness := range []string{"claude", "omp", "pi", "codex", "cursor", "empryo", "jcode", "grok"} {
		path, err := exec.LookPath(harness)
		if err == nil {
			harnesses = append(harnesses, []string{harness, "present (" + path + ")"})
		} else {
			harnesses = append(harnesses, []string{harness, "absent; install this harness separately if needed"})
		}
		if data != nil {
			data.Harnesses = append(data.Harnesses, doctorHarness{Name: harness, Present: err == nil, Path: path})
		}
	}
	setResult(data)
	out.doctorTable(harnesses)
	if crewBad {
		raise(crewIssue("package stores need repair, and this is a crew project"))
	}
	if len(missing) > 0 {
		out.next(syncStep(missing, "fetch each missing source checkout, then rerun gap doctor"))
	}
	if bad {
		return errSkipped
	}
	return nil
}
