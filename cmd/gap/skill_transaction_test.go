package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDirectoryRecovery(t *testing.T) {
	names := []string{"skill", "gap.lock", "state.json", "new"}
	if phase := os.Getenv("GAP_TEST_DIRECTORY_INTERRUPT"); phase != "" {
		home := os.Getenv("HOME")
		tx := skillTransaction{after: func(i int) {
			if strconv.Itoa(i) == phase {
				os.Exit(71)
			}
		}}
		for _, name := range names {
			dest := filepath.Join(home, name)
			before, err := (treeCheck{}).sum(dest)
			if err != nil {
				t.Fatal(err)
			}
			if err := tx.add(dest, filepath.Join(home, "payload", name), before); err != nil {
				t.Fatal(err)
			}
		}
		t.Fatal(tx.publish(home))
		return
	}
	for i := 0; i <= len(names)+1; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			home := t.TempDir()
			for _, name := range names {
				file := name
				if name == "skill" {
					file = "skill/SKILL.md"
				}
				if name != "new" {
					write(t, filepath.Join(home, file), "old")
				}
				write(t, filepath.Join(home, "payload", file), "fresh")
			}
			phase := i
			if i > len(names) {
				phase = 2
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestDirectoryRecovery$")
			cmd.Env = append(os.Environ(), "HOME="+home, fmt.Sprintf("GAP_TEST_DIRECTORY_INTERRUPT=%d", phase))
			out, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState.ExitCode() != 71 {
				t.Fatalf("%v: %s", err, out)
			}
			if err := recoverLocalChanges(home, true); err == nil || !strings.Contains(err.Error(), "normal recovery") {
				t.Fatal(err)
			}
			if i > len(names) {
				path := filepath.Join(home, "skill", "SKILL.md")
				write(t, path, "later edit")
				if err := recoverLocalChanges(home, false); err == nil || !pendingSkills(home) || readString(t, path) != "later edit" {
					t.Fatal(err)
				}
				return
			}
			for range 2 {
				release, err := lockSkillWriter(home, false)
				if err != nil {
					t.Fatal(err)
				}
				release()
			}
			for _, file := range []string{"skill/SKILL.md", "gap.lock", "state.json", "new"} {
				want := "old"
				if i == len(names) {
					want = "fresh"
				} else if file == "new" {
					if _, err := os.Stat(filepath.Join(home, file)); !os.IsNotExist(err) {
						t.Fatal(err)
					}
					continue
				}
				if got := readString(t, filepath.Join(home, file)); got != want {
					t.Fatalf("%s: %s", file, got)
				}
			}
		})
	}
}
func TestDirectoryRecoveryLock(t *testing.T) {
	home := t.TempDir()
	release, err := lockSkillWriter(home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := tryLockGapMutations(home); !errors.Is(err, errGapMutationBusy) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(refSavePath(home), 0700); err != nil {
		t.Fatal(err)
	}
	if err := recoverLocalChanges(home, true); err == nil {
		t.Fatal("pending ref not blocked")
	}
}

func TestDirectoryRecoveryPartialScratch(t *testing.T) {
	for _, cleaning := range []bool{false, true} {
		home := t.TempDir()
		dest, src := filepath.Join(home, "live"), filepath.Join(home, "replacement")
		write(t, filepath.Join(dest, "keep"), "original")
		write(t, filepath.Join(src, "candidate"), "candidate")
		before, err := (treeCheck{}).sum(dest)
		if err != nil {
			t.Fatal(err)
		}
		tx := skillTransaction{Cleaning: cleaning, Staged: cleaning}
		if err := tx.add(dest, src, before); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(skillJournal(home), 0700); err != nil {
			t.Fatal(err)
		}
		if err := tx.save(home); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(tx.Writes[0].stagePath(), "partial"), "incomplete")
		if err := recoverLocalChanges(home, false); err != nil {
			t.Fatal(err)
		}
		if pendingSkills(home) || readString(t, filepath.Join(dest, "keep")) != "original" {
			t.Fatal("scratch blocked recovery")
		}
	}
}
