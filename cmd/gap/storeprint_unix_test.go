//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestStorePrintRefusesUnplainAttributesFile(t *testing.T) {
	for name, create := range map[string]func(t *testing.T, path string){
		"fifo": func(t *testing.T, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"dir": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, tree, _ := printedStore(t)
			attrs := filepath.Join(t.TempDir(), "attrs")
			create(t, attrs)
			t.Setenv("GIT_CONFIG_GLOBAL", gitConfigFile(t, "[core]\n\tattributesFile = "+attrs+"\n"))
			local := filepath.Join(t.TempDir(), "local")
			write(t, local, "*.md text\n")
			if _, err := git(dir, "config", "core.attributesFile", local); err != nil {
				t.Fatal(err)
			}
			settle()
			done := make(chan bool, 1)
			go func() {
				_, ok := storePrint(dir)
				done <- ok
			}()
			select {
			case ok := <-done:
				if ok {
					t.Fatalf("a %s attributes file must not print", name)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("a %s attributes file hung the fingerprint", name)
			}
			if got, err := storeState(dir, tree); err != nil || got != storeOK {
				t.Fatalf("store state: got %q err %v", got, err)
			}
		})
	}
}
