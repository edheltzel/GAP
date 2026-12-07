//go:build unix

package find

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSharedLockDoesNotCreate(t *testing.T) {
	dir := t.TempDir()
	if _, err := RLock(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("RLock created a lock: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "lock")); !os.IsNotExist(err) {
		t.Fatalf("shared lock left a file: %v", err)
	}
	idx, notes := Load(dir, []string{HomeScope})
	if idx != nil || len(notes) != 0 {
		t.Fatalf("missing index: idx %+v notes %v", idx, notes)
	}
	if _, err := os.Lstat(filepath.Join(dir, "lock")); !os.IsNotExist(err) {
		t.Fatalf("Load left a lock: %v", err)
	}
}

func TestLockRejectsFIFO(t *testing.T) {
	for _, tc := range []struct {
		name string
		lock func(string) (func(), error)
	}{{"shared", RLock}, {"exclusive", Lock}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := syscall.Mkfifo(filepath.Join(dir, "lock"), 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				unlock, err := tc.lock(dir)
				if err == nil {
					unlock()
				}
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("locked a FIFO")
				}
			case <-time.After(5 * time.Second):
				w, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_WRONLY|syscall.O_NONBLOCK, 0)
				if err == nil {
					w.Close()
				}
				t.Fatal("lock blocked on a FIFO")
			}
		})
	}
}

func TestTightenLeavesHeldLock(t *testing.T) {
	dir := t.TempDir()
	unlock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	lock := filepath.Join(dir, "lock")
	before, err := os.Stat(lock)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(lock, filepath.Join(t.TempDir(), "snapshot")); err != nil {
		t.Fatal(err)
	}
	if err := tighten(dir); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(lock)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("permission sweep replaced the held lock file")
	}
}

func TestLoadHoldsSharedLock(t *testing.T) {
	dir := t.TempDir()
	writeIndex(t, dir, map[string]Segment{
		"held": {Chunks: []Chunk{{Pkg: "held", Skill: "h", Text: "kept"}}},
	}, map[string]string{"held": NoVectors})
	var held bool
	loadProbe = func(dir string) {
		f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0)
		if err != nil {
			t.Errorf("open lock: %v", err)
			return
		}
		defer f.Close()
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		held = err == syscall.EWOULDBLOCK || err == syscall.EAGAIN
	}
	t.Cleanup(func() { loadProbe = nil })
	idx, notes := Load(dir, []string{HomeScope})
	if idx == nil || len(idx.Chunks) != 1 || len(notes) != 0 || !held {
		t.Fatalf("idx %+v notes %v held %v", idx, notes, held)
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lock still held after Load: %v", err)
	}
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

func TestLoadRejectsNonregularSegment(t *testing.T) {
	dir := t.TempDir()
	keys := writeIndex(t, dir, map[string]Segment{
		"fifo": {Chunks: []Chunk{{Pkg: "fifo", Skill: "f", Text: "blocked"}}},
	}, map[string]string{"fifo": NoVectors})
	path := segmentPath(dir, keys["fifo"])
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	idx, notes := Load(dir, []string{HomeScope})
	if idx == nil || len(idx.Chunks) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "not a regular file") {
		t.Fatalf("idx %+v notes %v", idx, notes)
	}
	if HasSegment(dir, keys["fifo"]) {
		t.Fatal("a fifo counted as a reusable segment")
	}
}

func TestLoadRejectsNonregularManifest(t *testing.T) {
	dir := t.TempDir()
	keys := writeIndex(t, dir, map[string]Segment{
		"kept": {Chunks: []Chunk{{Pkg: "kept", Skill: "k", Text: "kept"}}},
	}, map[string]string{"kept": NoVectors})
	path := manifestPath(dir)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		idx, notes := Load(dir, []string{HomeScope})
		if idx != nil || len(notes) != 1 || !strings.Contains(notes[0], "not a regular file") {
			t.Errorf("idx %+v notes %v", idx, notes)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Load blocked on a non-regular manifest")
	}
	if _, err := ReadManifest(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("ReadManifest served the fifo: %v", err)
	}
	_ = keys
}

func TestReadRejectsReplacementBetweenCheckAndOpen(t *testing.T) {
	dir := t.TempDir()
	keys := writeIndex(t, dir, map[string]Segment{
		"kept": {Chunks: []Chunk{{Pkg: "kept", Skill: "k", Text: "kept"}}},
	}, map[string]string{"kept": NoVectors})
	for _, path := range []string{manifestPath(dir), segmentPath(dir, keys["kept"])} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/etc/passwd", path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); err == nil || strings.Contains(err.Error(), "root:") {
		t.Fatalf("ReadManifest followed the replacement: %v", err)
	}
	if _, err := readSegment(dir, keys["kept"]); err == nil || strings.Contains(err.Error(), "root:") {
		t.Fatalf("readSegment followed the replacement: %v", err)
	}
	idx, notes := Load(dir, []string{HomeScope})
	if idx != nil || len(notes) != 1 || strings.Contains(notes[0], "root:") {
		t.Fatalf("Load followed the replacement: idx %+v notes %v", idx, notes)
	}
}

func TestLockCopiesHardLinks(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "index")
	if err := os.MkdirAll(segmentsDir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(root, "snapshot.gob")
	if err := os.WriteFile(shared, []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o644); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(segmentsDir(dir), "old.gob")
	if err := os.Link(shared, linked); err != nil {
		t.Fatal(err)
	}
	lockShared := filepath.Join(root, "lock-copy")
	if err := os.WriteFile(lockShared, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockShared, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(lockShared, filepath.Join(dir, "lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); err == nil {
		t.Fatal("Lock changed a hard-linked lock file")
	}
	info, err := os.Stat(lockShared)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("linked lock mode %o, want 0644", info.Mode().Perm())
	}
	if err := os.Remove(filepath.Join(dir, "lock")); err != nil {
		t.Fatal(err)
	}
	unlock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	got, err := os.ReadFile(linked)
	if err != nil || string(got) != "cached" {
		t.Fatalf("copied segment = %q, %v", got, err)
	}
	var st syscall.Stat_t
	if err := syscall.Lstat(linked, &st); err != nil {
		t.Fatal(err)
	}
	if st.Nlink != 1 {
		t.Fatalf("segment nlink = %d, want 1", st.Nlink)
	}
	if info, err := os.Stat(linked); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("copied segment mode %v", info)
	}
	snap, err := os.Stat(shared)
	if err != nil || snap.Mode().Perm() != 0o644 {
		t.Fatalf("snapshot mode %v, want 0644", snap)
	}
}
