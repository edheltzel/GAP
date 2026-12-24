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

// The starter catalog example points at the repo value gap.toml stores, which the catalog accepts, not the
// owner and name shorthand gap add also takes, which it refuses.
func TestStarterCatalogPointsAtTheStoredRepoForm(t *testing.T) {
	text := readString(t, filepath.Join("..", "..", "templates", "personal-config", "catalog.toml.example"))
	if strings.Contains(text, "gap add") || !strings.Contains(text, "gap.toml") {
		t.Fatalf("the repo hint must name the value gap.toml stores:\n%s", text)
	}
	if err := validCatalogRepo("owner/repo"); err == nil {
		t.Fatal("the catalog now accepts owner/repo; the starter hint can say so")
	}
}
