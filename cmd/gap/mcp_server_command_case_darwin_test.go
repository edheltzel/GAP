package main

import (
	"os"
	"testing"
)

func TestMCPServerCaseSensitiveDarwinCommandKeys(t *testing.T) {
	prev := commandDirCaseSensitive
	t.Cleanup(func() { commandDirCaseSensitive = prev })
	commandDirCaseSensitive = func(*os.Root) bool { return true }
	key := commandNameKey(t.TempDir())
	if key("É.md") != key("E\u0301.md") || key("É.md") == key("é.md") {
		t.Fatal("case and canonical equivalence are independent")
	}
}
