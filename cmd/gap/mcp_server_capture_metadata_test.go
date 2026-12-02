package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type captureWalkContext struct {
	context.Context
	visit func()
}

func (c captureWalkContext) Err() error {
	c.visit()
	return c.Context.Err()
}

func TestMCPServerCapturePreservesIOErrors(t *testing.T) {
	for _, err := range []error{fs.ErrNotExist, captureReadError(fs.ErrPermission)} {
		if _, state, got := captureFailure(err); state != "" || !errors.Is(got, err) {
			t.Fatalf("unexpected store state %s for %v: %v", state, err, got)
		}
	}
}

func TestMCPServerCaptureFinalMetadata(t *testing.T) {
	for _, change := range []string{"mtime", "size", "identity", "ctime", "missing"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			a := filepath.Join(dir, "a")
			write(t, a, "a")
			write(t, filepath.Join(dir, "z"), "z")
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			info, err := os.Stat(a)
			if err != nil {
				t.Fatal(err)
			}
			visits := 0
			ctx := captureWalkContext{t.Context(), func() {
				visits++
				if visits != 3 {
					return
				}
				switch change {
				case "mtime":
					now := info.ModTime().Add(time.Hour)
					err = os.Chtimes(a, now, now)
				case "size":
					write(t, a, "larger")
				case "identity":
					other := filepath.Join(t.TempDir(), "a")
					write(t, other, "a")
					if err = os.Chtimes(other, info.ModTime(), info.ModTime()); err == nil {
						err = os.Rename(other, a)
					}
				case "ctime":
					if _, ok := statPrint(info); !ok {
						t.Skip("no change time")
					}
					err = os.Chmod(a, info.Mode().Perm()^0100)
					if err == nil {
						err = os.Chmod(a, info.Mode().Perm())
					}
				case "missing":
					err = os.Remove(a)
				}
				if err != nil {
					t.Fatal(err)
				}
			}}
			var entries []captureEntry
			_, err = gapCaptureEntries(t.Context(), root, nil, t.TempDir(), &entries)
			if err == nil {
				_, err = gapCaptureEntries(ctx, root, nil, t.TempDir(), nil)
			}
			if err == nil {
				err = validateCaptureEntries(ctx, root, entries)
			}
			_, state, readErr := captureFailure(err)
			want := storeChanged
			if change == "missing" {
				want = storeMissing
			}
			if readErr != nil || state != want {
				t.Fatalf("final validation of %s: state=%s error=%v", change, state, err)
			}
		})
	}
}
