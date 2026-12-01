package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMCPServerEveryPackageStepFault(t *testing.T) {
	for _, op := range []string{"sync", "update", "add", "restore"} {
		t.Run(op, func(t *testing.T) {
			count := 0
			for idx := -1; idx < count; idx++ {
				idx := idx
				cases := []bool{false, true}
				if idx < 0 {
					cases = cases[:1]
				}
				for _, after := range cases {
					t.Run(fmt.Sprintf("%d/after=%t", idx, after), func(t *testing.T) {
						a, base := mcpReadFixture(t)
						id := "demo"
						repo := filepath.Join(base, "package")
						manifest := "schema = \"1\"\nname = \"demo\"\nskills = [\"util-skill\"]\n"
						if op == "sync" || op == "update" {
							manifest += "commands = [\"commands/util-cmd.md\"]\n"
						}
						writeUtilityRepo(t, repo, manifest)
						head, tree := commitAll(t, repo)
						pin := lockEntryM1{Ref: "master", Commit: head, Tree: tree}
						if op != "add" {
							write(t, userConfigFile(a.Project.Home), "[components.demo]\nrepo = \"github.com/example/demo\"\nref = \"master\"\nload = \"project\"\n")
							write(t, projectConfigFile(a.Project.Root), "[components.demo]\nload = \"project\"\nnames = [\"util-skill\"]\nagents = [\"claude-code\"]\ncopy = true\n")
							if e := writeLock(userConfigDir(a.Project.Home), lockFile{Components: map[string]lockEntryM1{id: pin}}); e != nil {
								t.Fatal(e)
							}
							store := storePath(a.Project.Home, id, head)
							if e := os.MkdirAll(store, 0700); e != nil {
								t.Fatal(e)
							}
							if e := os.CopyFS(store, os.DirFS(repo)); e != nil {
								t.Fatal(e)
							}
						}
						if op == "update" {
							write(t, filepath.Join(repo, "skills", "util-skill", "SKILL.md"), "new content")
							head, tree = commitAll(t, repo)
						}
						a.fetch = func(ctx context.Context, dir string, c component, _ lockEntryM1, _ bool) (lockEntryM1, error) {
							return lockEntryM1{Ref: c.Ref, Commit: head, Tree: tree}, os.CopyFS(dir, os.DirFS(repo))
						}
						if op == "sync" {
							h, _ := commitAll(t, a.Project.Source)
							_, e := gapGit(t.Context(), a.Project.Source, "update-ref", "refs/remotes/origin/master", h)
							if e != nil {
								t.Fatal(e)
							}
							_, e = gapGit(t.Context(), a.Project.Source, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
							if e != nil {
								t.Fatal(e)
							}
						}
						in := gapManageInput{Operation: op, PackageID: id}
						if op == "sync" {
							in.Only = []string{id}
							in.PackageID = ""
						}
						if op == "add" {
							in.Skills = []string{"util-skill"}
							in.Agents = []string{"claude-code"}
							in.Copy = true
						}
						names := []string{}
						req := gapMutationRequest{Home: a.Project.Home, Source: a.Project.Source, Project: a.Project.Root, Profile: a.Project.Profile, Operation: op, ID: "fault-123456789012", Args: in, Confirm: true, Allowed: true}
						receipt := executeGapMutation(t.Context(), req, func(ctx context.Context) (gapMutationPlan, error) {
							p, e := a.manage(ctx, in, false)
							if e != nil {
								return p, e
							}
							for _, s := range p.Steps {
								names = append(names, s.Name)
							}
							if idx < 0 {
								count = len(names)
								return p, nil
							}
							apply := p.Steps[idx].Apply
							p.Steps[idx].Apply = func(ctx context.Context) (bool, error) {
								if after {
									changed, e := apply(ctx)
									if e != nil {
										return changed, e
									}
									return changed, errors.New("injected after write")
								}
								return false, errors.New("injected before write")
							}
							return p, nil
						})
						if idx < 0 {
							if count == 0 || receipt.State != "committed" {
								t.Fatal(receipt)
							}
							return
						}
						if !slices.Equal(names[:idx], receipt.Completed) || !slices.Equal(names[idx:], receipt.Remaining) {
							t.Fatal(names, receipt)
						}
						mut := after || idx > 0
						if receipt.Mutated != mut || receipt.Manual != mut || receipt.RetrySafe == mut {
							t.Fatal(receipt)
						}
						if mut && receipt.State != "partial" || !mut && receipt.State != "not_started" {
							t.Fatal(receipt)
						}
					})
				}
			}
		})
	}
}
