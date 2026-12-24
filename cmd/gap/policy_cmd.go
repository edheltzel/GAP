package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

func policyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "policy",
		Example: "  gap policy show --sources\n  gap policy init",
		Short:   "Show the policy gap publishes, or start a personal config in ~/.config/gap",
		Long: `The published policy is core (global/AGENTS.md in the GAP checkout) plus, when you have one,
your personal policy (~/.config/gap/policy/AGENTS.md, or the folder [policy] overlay names).
gap sync writes both into one GAP block; the personal part sits between gap:personal markers.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	readOnly(cmd)
	init := policyInitCmd()
	preview := init.RunE
	guardLocalMutation(init)
	locked := init.RunE
	init.RunE = func(cmd *cobra.Command, args []string) error {
		if dry, _ := cmd.Flags().GetBool("dry-run"); dry {
			return preview(cmd, args)
		}
		return locked(cmd, args)
	}
	cmd.AddCommand(policyShowCmd(), init)
	return cmd
}

type policyShowData struct {
	Personal string         `json:"personal"`
	Sources  []policySource `json:"sources"`
	Body     string         `json:"body,omitempty"`
}

type policySource struct {
	Layer  string `json:"layer"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func policyShowCmd() *cobra.Command {
	var core, personal, sources bool
	cmd := readOnly(&cobra.Command{
		Use:     "show",
		Example: "  gap policy show\n  gap policy show --sources\n  gap policy show --personal",
		Short:   "Print the policy gap sync would publish, or one layer of it, or its sources. Writes nothing",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			repoRoot, err := sourceRoot()
			if err != nil {
				return err
			}
			p, err := resolvePersonal(home, repoRoot, false)
			if err != nil {
				return err
			}
			b, err := effectivePolicy(policyInput{read: repoReader(repoRoot), docs: filepath.Join(repoRoot, "global", "docs", "agents"), personal: p})
			if err != nil {
				return err
			}
			data := &policyShowData{Personal: p.state(), Sources: []policySource{{Layer: "core", Path: filepath.Join(repoRoot, "global", "AGENTS.md"), SHA256: b.coreSHA}}}
			if p.enabled() {
				data.Sources = append(data.Sources, policySource{Layer: "personal", Path: p.entryPath(), SHA256: digest(string(p.entry))})
			}
			out := cmd.OutOrStdout()
			switch {
			case sources:
				for _, s := range data.Sources {
					fmt.Fprintf(out, "%-8s %s sha256=%s\n", s.Layer, s.Path, s.SHA256)
				}
				fmt.Fprintf(out, "personal %s (%s)\n", p.state(), p.dir)
			case core:
				data.Body = b.core
			case personal:
				if !p.enabled() {
					fmt.Fprintf(out, "No personal policy is published (%s). Start one with gap policy init.\n", p.state())
					break
				}
				data.Body = b.personal
			default:
				data.Body = b.body
			}
			fmt.Fprint(out, data.Body)
			setResult(data)
			return nil
		},
	})
	cmd.Flags().BoolVar(&core, "core", false, "print only the core policy")
	cmd.Flags().BoolVar(&personal, "personal", false, "print only the personal fragment, markers included")
	cmd.Flags().BoolVar(&sources, "sources", false, "list the files the policy is built from, with their sha256")
	cmd.MarkFlagsMutuallyExclusive("core", "personal", "sources")
	return cmd
}

type policyInitData struct {
	Created []string `json:"created"`
	Kept    []string `json:"kept"`
	DryRun  bool     `json:"dry_run"`
}

func policyInitCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:     "init",
		Example: "  gap policy init --dry-run\n  gap policy init",
		Short:   "Copy the starter personal config into ~/.config/gap. Creates only missing files; never replaces one",
		Long: `init copies each starter file from templates/personal-config in the GAP checkout into
~/.config/gap without its .example suffix. A path that already holds anything, even a
dangling link, is kept and named. A linked ~/.config/gap, policy or policy/docs folder is
refused. ~/.config/gap/gap.toml is never written: init prints the starter keys to merge by hand.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			repoRoot, err := sourceRoot()
			if err != nil {
				return err
			}
			data, keys, err := policyInit(home, repoRoot, dryRun)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			verb := "created"
			if dryRun {
				verb = "would create"
			}
			for _, p := range data.Created {
				fmt.Fprintf(out, "%s %s\n", verb, p)
			}
			for _, p := range data.Kept {
				fmt.Fprintf(out, "kept %s (already there)\n", p)
			}
			if keys != "" {
				fmt.Fprintf(out, "\n%s is yours, so init leaves it alone. Starter keys to merge by hand:\n%s", tildePath(userConfigFile(home)), keys)
			}
			fmt.Fprintln(out, "\nNext: edit ~/.config/gap/policy/AGENTS.md, check it with gap policy show --sources, then run gap sync.")
			setResult(data)
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what init would create and write nothing")
	return cmd
}

const starterDir = "templates/personal-config"

// starterFiles lists the payload: every *.example file under templates/personal-config, as slash paths.
func starterFiles(repoRoot string) ([]string, error) {
	root := filepath.Join(repoRoot, filepath.FromSlash(starterDir))
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && strings.HasSuffix(d.Name(), ".example") {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no starter config at %s; update GAP with gap self-update", root)
	}
	slices.Sort(files)
	return files, err
}

// policyInit creates each missing starter file with an exclusive create, so nothing that exists is ever replaced.
func policyInit(home, repoRoot string, dryRun bool) (policyInitData, string, error) {
	data := policyInitData{Created: []string{}, Kept: []string{}, DryRun: dryRun}
	files, err := starterFiles(repoRoot)
	if err != nil {
		return data, "", err
	}
	root := userConfigDir(home)
	keys := ""
	for _, rel := range files {
		src := filepath.Join(repoRoot, filepath.FromSlash(starterDir), filepath.FromSlash(rel))
		b, err := os.ReadFile(src)
		if err != nil {
			return data, "", err
		}
		target := strings.TrimSuffix(rel, ".example")
		if target == "gap.toml" {
			keys = string(b)
			continue
		}
		dest := filepath.Join(root, filepath.FromSlash(target))
		if err := ensureConfigDirs(root, filepath.Dir(dest), dryRun); err != nil {
			return data, "", err
		}
		if dryRun {
			if _, err := os.Lstat(dest); err == nil {
				data.Kept = append(data.Kept, dest)
			} else {
				data.Created = append(data.Created, dest)
			}
			continue
		}
		created, err := createExclusive(dest, b)
		if err != nil {
			return data, "", err
		}
		if created {
			markMutated()
			data.Created = append(data.Created, dest)
		} else {
			data.Kept = append(data.Kept, dest)
		}
	}
	return data, keys, nil
}

// ensureConfigDirs checks each folder from root down to dir, refusing a link and creating a missing one.
func ensureConfigDirs(root, dir string, dryRun bool) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !(rel == "." || filepath.IsLocal(rel)) {
		return fmt.Errorf("%s is outside %s", dir, root)
	}
	path := root
	parts := []string{"."}
	if rel != "." {
		parts = append(parts, strings.Split(rel, string(filepath.Separator))...)
	}
	for _, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			if dryRun {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.Mkdir(path, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			if info, err = os.Lstat(path); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("refusing linked folder %s; gap policy init writes only into real folders", path)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a folder", path)
		}
	}
	return nil
}

// createExclusive writes b to a new file at dest. It reports false, writing nothing, when anything is already there.
func createExclusive(dest string, b []byte) (bool, error) {
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(dest)
		return false, err
	}
	if err := f.Close(); err != nil {
		os.Remove(dest)
		return false, err
	}
	return true, nil
}
