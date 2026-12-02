package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerCommandSpellingByDestination(t *testing.T) {
	a, scratch := mcpReadFixture(t)
	home := a.Project.Home
	dests := commandDests(home, "test.md")
	for _, path := range dests {
		write(t, path, "command")
	}
	originalCase, originalNorm := commandDirCaseSensitive, commandDirNormalizationSensitive
	originalExFAT := commandDirExFAT
	t.Cleanup(func() {
		commandDirCaseSensitive, commandDirNormalizationSensitive, commandDirExFAT = originalCase, originalNorm, originalExFAT
	})
	commandDirExFAT = func(*os.Root) bool { return true }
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
			for i, dest := range dests {
				caseFold := tc.caseFolds && i == 0
				normFold := tc.normFolds && i == len(dests)-1
				for _, pair := range []struct {
					a, b  string
					alias bool
				}{
					{"Café.md", "café.md", caseFold},
					{"Café.md", "Cafe\u0301.md", normFold},
					{"Café.md", "cafe\u0301.md", caseFold && normFold},
					{"K.md", "K.md", normFold},
				} {
					c := gapChanges{plan: &gapMutationPlan{}, scratch: scratch, targets: map[string]bool{}}
					ledger := map[string]string{}
					publish := func(name string) error {
						return c.publish(t.Context(), a.Project, ledger, filepath.Join(filepath.Dir(dest), name), name, name)
					}
					if err := publish(pair.a); err != nil {
						t.Fatal(err)
					}
					if err := publish(pair.b); (err != nil) != pair.alias {
						t.Errorf("%s: %q and %q, want alias=%v: %v", dest, pair.a, pair.b, pair.alias, err)
					}
				}
			}
		})
	}
}
