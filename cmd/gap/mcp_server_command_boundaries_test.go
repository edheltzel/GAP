package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerUnknownCommandDirectory(t *testing.T) {
	prevCase, prevNorm := commandDirCaseSensitive, commandDirNormalizationSensitive
	t.Cleanup(func() { commandDirCaseSensitive, commandDirNormalizationSensitive = prevCase, prevNorm })
	commandDirNormalizationSensitive = func(*os.Root) bool { return false }
	commandDirCaseSensitive = func(root *os.Root) bool {
		dir, err := root.Open(".")
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		return observedCaseSensitivity(root, dir)
	}
	key := commandNameKey(t.TempDir())
	if key("CAFÉ.md") != key("cafe\u0301.md") {
		t.Fatal("unknown directory must assume equivalent names")
	}
}

func TestMCPServerCommandDestinationEquivalence(t *testing.T) {
	for _, pair := range [][2]string{{"Guide.md", "guide.md"}, {"Σ.md", "ς.md"}, {"Café.md", "Cafe\u0301.md"}} {
		t.Run(pair[0], func(t *testing.T) {
			a, base := mcpReadFixture(t)
			home := a.Project.Home
			for _, probe := range commandDests(home, "CaséProbe") {
				write(t, probe, "probe")
			}
			dests := commandDests(home, pair[0])
			dir := filepath.Dir(dests[0])
			first := dests[0]
			second := filepath.Join(dir, pair[1])
			write(t, first, "x")
			_, err := os.Stat(second)
			aliases := err == nil
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := os.Remove(first); err != nil {
				t.Fatal(err)
			}
			key := commandNameKey(dir)
			if (key(pair[0]) == key(pair[1])) != aliases {
				t.Errorf("%q and %q alias = %t", pair[0], pair[1], aliases)
			}
			plan := gapMutationPlan{}
			c := gapChanges{plan: &plan, scratch: base, targets: map[string]bool{}}
			ledger := map[string]string{}
			if err := c.publish(t.Context(), a.Project, ledger, first, "one", "policy:command:0:0"); err != nil {
				t.Fatal(err)
			}
			err = c.publish(t.Context(), a.Project, ledger, second, "two", "demo:command:0:0")
			if (err != nil) != aliases {
				t.Fatalf("alias=%t, publication error=%v", aliases, err)
			}
			if !aliases {
				for _, step := range plan.Steps {
					if _, err := step.Apply(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				if readString(t, first) != "one" || readString(t, second) != "two" {
					t.Fatal("distinct names did not publish")
				}
			}
		})
	}
}
