package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestUserCatalogMergesAndRefusesDuplicates(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(root, "catalog.toml"), "[utilities.alpha]\nrepo = \"github.com/owner/alpha\"\ndescription = \"Alpha skills\"\n")
	write(t, filepath.Join(home, ".config", "gap", "catalog.toml"), "[utilities.beta]\nrepo = \"github.com/owner/beta\"\ndescription = \"Beta skills\"\n")
	matches, _, err := searchMatchesAt(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 || matches[0].ID != "alpha" || matches[1].ID != "beta" {
		t.Fatalf("matches = %+v", matches)
	}
	write(t, filepath.Join(home, ".config", "gap", "catalog.toml"), "[utilities.alpha]\nrepo = \"github.com/me/alpha\"\ndescription = \"Mine\"\n")
	if _, _, err := searchMatchesAt(root, ""); err == nil || !strings.Contains(err.Error(), "alpha") {
		t.Fatalf("err = %v, want a duplicate-id refusal", err)
	}
	write(t, filepath.Join(home, ".config", "gap", "catalog.toml"), "# [utilities.example]\n")
	if matches, _, err := searchMatchesAt(root, ""); err != nil || len(matches) != 1 {
		t.Fatalf("commented user catalog: %v %+v", err, matches)
	}
}
