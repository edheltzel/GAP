package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerCommandSpellingByDestination(t *testing.T) {
	home := t.TempDir()
	dests := commandDests(home, "test.md")
	for _, path := range dests {
		write(t, path, "command")
	}
	originalCase, originalNorm := commandDirCaseSensitive, commandDirNormalizationSensitive
	t.Cleanup(func() { commandDirCaseSensitive, commandDirNormalizationSensitive = originalCase, originalNorm })
	for _, tc := range []struct {
		name                 string
		caseFolds, normFolds bool
	}{
		{"exact", false, false},
		{"case only", true, false},
		{"normalization only", false, true},
		{"different destinations fold different properties", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandDirCaseSensitive = func(root *os.Root) bool { return !tc.caseFolds || root.Name() != filepath.Dir(dests[0]) }
			commandDirNormalizationSensitive = func(root *os.Root) bool { return !tc.normFolds || root.Name() != filepath.Dir(dests[len(dests)-1]) }
			key := commandNameKey(home)
			if (key("Café.md") == key("café.md")) != tc.caseFolds || (key("Café.md") == key("Cafe\u0301.md")) != tc.normFolds {
				t.Fatalf("unexpected command keys: %q, %q, %q", key("Café.md"), key("café.md"), key("Cafe\u0301.md"))
			}
		})
	}
}
