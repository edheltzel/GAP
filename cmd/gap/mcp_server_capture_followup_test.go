package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServerManifestReadStaysOnVerifiedCheckout(t *testing.T) {
	a, scratch := mcpReadFixture(t)
	dir := filepath.Join(a.Project.Home, ".gap", "store", "demo", "checkout")
	write(t, filepath.Join(dir, utilityManifestName), "schema = \"1\"\nname = \"demo\"\nskills = [\"kept\"]\nhooks.uninstall = \"kept-hook\"\n")
	write(t, filepath.Join(dir, "kept", "SKILL.md"), "---\nname: kept\ndescription: kept\n---\nkept\n")
	commit, tree := commitAll(t, dir)
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n\trepositoryformatversion = 0\n\tfilemode = true\n\tbare = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, state, root, err := gapCaptureCheckout(t.Context(), a.Project.Home, dir, scratch, commit, tree)
	if err != nil || state != storeOK || root == nil {
		t.Fatal(state, err)
	}
	defer root.Close()
	aside := dir + ".replaced"
	if err := os.Rename(dir, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, utilityManifestName), "schema = \"1\"\nname = \"forged\"\nskills = [\"forged\"]\nhooks.uninstall = \"forged-hook\"\n")
	write(t, filepath.Join(dir, "forged", "SKILL.md"), "---\nname: forged\ndescription: forged\n---\nforged\n")
	t.Cleanup(func() { os.RemoveAll(aside) })
	m, err := readUtilityManifestRoot(root)
	if err != nil || m.Name != "demo" || len(m.Skills) != 1 || m.Skills[0] != "kept" || m.Hooks.Uninstall != "kept-hook" {
		t.Fatalf("manifest read reopened the path: %+v %v", m, err)
	}
	hooks, err := storeHooksRoot(root)
	if err != nil || hooks.Uninstall != "kept-hook" {
		t.Fatalf("hook read reopened the path: %+v %v", hooks, err)
	}
	c, err := applyManifestRoot(component{ID: "demo"}, root)
	if err != nil || !c.Manifest || len(c.Skills) != 1 || c.Skills[0] != "kept" {
		t.Fatalf("manifest apply reopened the path: %+v %v", c, err)
	}
}
