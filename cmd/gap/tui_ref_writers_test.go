package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestTUIRefRollbackInvalidColorAndUnreadableLock(t *testing.T) {
	for _, which := range []string{"invalid color", "unreadable lock"} {
		t.Run(which, func(t *testing.T) {
			home := refWriterFixture(t)
			cfg := userConfigFile(home)
			lock := filepath.Join(userConfigDir(home), "gap.lock")
			pin, next := refWriterPins()
			want := refWriterConfig
			err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
				if which == "invalid color" {
					color := "color = \"blue\"\n"
					want += color
					write(t, cfg, readString(t, cfg)+color)
				} else {
					if err := os.Chmod(lock, 0); err != nil {
						t.Fatal(err)
					}
					if _, err := os.ReadFile(lock); err == nil {
						t.Skip("test requires enforced read permission")
					}
				}
				return nil
			})
			if err == nil || readString(t, cfg) != want {
				t.Fatalf("rollback: config=%q err=%v", readString(t, cfg), err)
			}
		})
	}
}

func TestTUIRefRecoveryRestagesRollback(t *testing.T) {
	home := refWriterFixture(t)
	cfg := userConfigFile(home)
	dir := refSavePath(home)
	pin, next := refWriterPins()
	j := refSave{ID: "demo", Ref: "next", Config: []byte(refWriterConfig), Previous: pin}
	if err := j.prepare(home, strings.Replace(refWriterConfig, "master", "next", 1), writeLockTOML(map[string]lockEntryM1{"demo": next})); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "gap.toml"), cfg); err != nil {
		t.Fatal(err)
	}
	outside := fmt.Sprintf("%s.%d.tmp", cfg, os.Getpid())
	write(t, outside, "unrelated")
	write(t, filepath.Join(dir, "rollback.toml"), "incomplete")
	concurrent := "\n# new setting\n"
	write(t, cfg, readString(t, cfg)+concurrent)
	for range 2 {
		if err := recoverRefSave(home); err != nil {
			t.Fatal(err)
		}
	}
	lk, err := readLock(userConfigDir(home))
	if err != nil || lk.Components["demo"] != pin || readString(t, cfg) != refWriterConfig+concurrent || readString(t, outside) != "unrelated" {
		t.Fatal("recovery changed unrelated data", err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatal("rollback stage was not cleaned up", err)
	}
}

func TestTUIRefPublishesCurrentLockMode(t *testing.T) {
	home := refWriterFixture(t)
	path := filepath.Join(userConfigDir(home), "gap.lock")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	pin, next := refWriterPins()
	if err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error { return os.Chmod(path, 0600) }); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("lock publication reversed a chmod", info, err)
	}
}

const refWriterConfig = "[components.demo]\nrepo = \"example/demo\"\nref = \"master\"\n"

func refWriterPins() (lockEntryM1, lockEntryM1) {
	pin := lockEntryM1{Ref: "master", Commit: strings.Repeat("a", 40), Tree: strings.Repeat("b", 40)}
	next := pin
	next.Ref = "next"
	return pin, next
}

func refWriterFixture(t *testing.T) string {
	t.Helper()
	a, _ := mcpReadFixture(t)
	home := a.Project.Home
	pin, _ := refWriterPins()
	write(t, userConfigFile(home), refWriterConfig)
	if err := writeLock(userConfigDir(home), lockFile{Components: map[string]lockEntryM1{"demo": pin}}); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestTUIRefWaitsForTransaction(t *testing.T) {
	const helper = "GAP_TEST_WAITING_REF_WRITER"
	pin, next := refWriterPins()
	replacement := strings.Replace(refWriterConfig, "example/demo", "replacement/demo", 1)
	if want := os.Getenv(helper); want != "" {
		home := os.Getenv("HOME")
		fmt.Println("ready")
		release, err := lockLocalMutation(home)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		lk, err := readLock(userConfigDir(home))
		if err != nil || lk.Components["demo"].Ref != want || readString(t, userConfigFile(home)) != strings.Replace(refWriterConfig, "master", want, 1) {
			t.Fatalf("writer saw partial transaction: lock=%v err=%v", lk, err)
		}
		lk.Components["other"] = pin
		if err := writeLock(userConfigDir(home), lk); err != nil {
			t.Fatal(err)
		}
		write(t, userConfigFile(home), strings.Replace(replacement, "master", want, 1))
		return
	}
	for _, want := range []string{"next", "master"} {
		t.Run(want, func(t *testing.T) {
			home := refWriterFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTUIRefWaitsForTransaction$")
			child.Env = append(os.Environ(), helper+"="+want)
			var stderr bytes.Buffer
			child.Stderr = &stderr
			out, err := child.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(out)
			done := make(chan error, 1)
			reject := errors.New("reject and roll back")
			commit := updateCmd()
			if err := commit.ParseFlags([]string{"--tui-from-ref=master", "--tui-to-ref=next"}); err != nil {
				t.Fatal(err)
			}
			commit.RunE = func(*cobra.Command, []string) error {
				return saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
					if err := child.Start(); err != nil {
						t.Fatal(err)
					}
					if line, err := reader.ReadString('\n'); err != nil || line != "ready\n" {
						t.Fatalf("writer handshake: %q, %v", line, err)
					}
					go func() {
						var tail bytes.Buffer
						_, _ = tail.ReadFrom(reader)
						err := child.Wait()
						if err != nil {
							err = fmt.Errorf("%w: %s%s", err, tail.String(), &stderr)
						}
						done <- err
					}()
					select {
					case err := <-done:
						t.Fatalf("writer did not wait for the transaction: %v", err)
					case <-time.After(100 * time.Millisecond):
					}
					if want == "master" {
						return reject
					}
					return nil
				})
			}
			guardLocalMutation(commit)
			err = commit.RunE(commit, nil)
			if errors.Is(err, errGapLockUnavailable) {
				t.Skip("no process mutation lock on this platform")
			}
			if want == "master" && !errors.Is(err, reject) || want == "next" && err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			lk, err := readLock(userConfigDir(home))
			if err != nil || lk.Components["other"] != pin || lk.Components["demo"].Ref != want || readString(t, userConfigFile(home)) != strings.Replace(replacement, "master", want, 1) {
				t.Fatalf("waiting writer's pin or registration lost: lock=%v err=%v", lk, err)
			}
		})
	}
}

func TestTUIRefValidatesPeerAfterLockRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gap.lock")
	write(t, path, "external lock")
	called := false
	err := writeRefFile(path, []byte("previous lock"), "new lock", nil, func() error {
		called = true
		return nil
	})
	if err == nil || called || readString(t, path) != "external lock" {
		t.Fatalf("peer validated before lock comparison: called=%t err=%v", called, err)
	}
	err = writeRefFile(path, []byte("external lock"), "new lock", nil, func() error {
		write(t, path+".other", "another lock!")
		return os.Rename(path+".other", path)
	})
	if err == nil || readString(t, path) != "another lock!" {
		t.Fatalf("lost lock replacement during peer read: %v", err)
	}
}

func TestTUIRefRefusesRawEdits(t *testing.T) {
	for _, changed := range []string{"gap.lock", "gap.toml", "malformed lock"} {
		t.Run(changed, func(t *testing.T) {
			home := refWriterFixture(t)
			pin, next := refWriterPins()
			cfg, lock := userConfigFile(home), filepath.Join(userConfigDir(home), "gap.lock")
			priorLock := readString(t, lock)
			wantConfig, wantLock := refWriterConfig, priorLock
			err := saveSelectedPin(home, "demo", "example/demo", "master", "next", pin, next, func() error {
				switch changed {
				case "gap.lock":
					wantLock += "\n# saved by the editor\n"
					return os.WriteFile(lock, []byte(wantLock), 0600)
				case "gap.toml":
					color := "color = \"#AA00CC\"\n"
					wantConfig += color
					return os.WriteFile(cfg, []byte(readString(t, cfg)+color), 0600)
				default:
					wantLock = "[components.demo\n"
					return os.WriteFile(lock, []byte(wantLock), 0600)
				}
			})
			if err == nil || readString(t, cfg) != wantConfig || readString(t, lock) != wantLock {
				t.Fatalf("did not refuse or preserve bytes: config=%q lock=%q err=%v", readString(t, cfg), readString(t, lock), err)
			}
		})
	}
}
