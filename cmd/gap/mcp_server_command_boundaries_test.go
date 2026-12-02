package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerCommandProbeCleanupRefusal(t *testing.T) {
	home := t.TempDir()
	probe := openCommandProbe(home, ".")
	if probe == nil {
		t.Fatal("probe unavailable")
	}
	probe.key("guide.md")
	write(t, filepath.Join(home, probe.name, "unrelated"), "keep")
	changes := gapChanges{commandProbes: map[string]*commandProbe{home: probe}}
	if err := changes.closeCommandProbes(); err == nil {
		t.Fatal("cleanup failure must stop planning")
	}
	if readString(t, filepath.Join(home, probe.name, "unrelated")) != "keep" {
		t.Fatal("cleanup removed an unrelated file")
	}
}

func TestMCPServerUnknownCommandDirectory(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "blocked"), "not a directory")
	probe := openCommandProbe(home, "blocked")
	defer probe.close()
	for _, name := range []string{"CAFÉ.md", "cafe\u0301.md"} {
		if probe.key(name) != name {
			t.Fatalf("unavailable probe must preserve %q", name)
		}
	}
}

func TestMCPServerCommandDestinationEquivalence(t *testing.T) {
	for _, pair := range [][2]string{{"Guide.md", "guide.md"}, {"Σ.md", "ς.md"}, {"Café.md", "Cafe\u0301.md"}, {"K.md", "K.md"}, {"I.md", "ı.md"}, {"I.md", "i.md"}, {"ᲀ.md", "В.md"}} {
		t.Run(pair[0], func(t *testing.T) {
			a, base := mcpReadFixture(t)
			home := a.Project.Home
			for _, probe := range commandDests(home, "sentinel") {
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
			probe := openCommandProbe(dir, ".")
			if (probe.key(pair[0]) == probe.key(pair[1])) != aliases {
				t.Errorf("%q and %q alias = %t", pair[0], pair[1], aliases)
			}
			probe.close()
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "sentinel" {
				t.Fatalf("probe changed destination contents: %v %v", entries, err)
			}
			plan := gapMutationPlan{}
			c := gapChanges{plan: &plan, scratch: base, targets: map[string]bool{}}
			defer c.closeCommandProbes()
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
