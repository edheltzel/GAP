package templatecheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// gateClone clones this repo, copies in the working-tree gate (script and checker), and attests the current
// starter payload with a review row whose range ends at the clone's HEAD.
func gateClone(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the privacy gate end to end")
	}
	for _, tool := range []string{"git", "go", "gitleaks"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "gap")
	gitRun(t, "", "clone", "-q", root, clone)
	sources, err := filepath.Glob(filepath.Join(root, "internal", "templatecheck", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	rels := []string{"scripts/template-privacy.sh", "internal/templatecheck/cmd/main.go"}
	for _, s := range sources {
		if !strings.HasSuffix(s, "_test.go") {
			rels = append(rels, "internal/templatecheck/"+filepath.Base(s))
		}
	}
	for _, rel := range rels {
		writeFile(t, filepath.Join(clone, rel), readFile(t, filepath.Join(root, rel)))
	}
	gitRun(t, clone, "update-ref", "refs/tags/"+gateBase, "HEAD")
	readme := filepath.Join(clone, Dir, "README.md")
	note := readFile(t, readme)
	note += strings.SplitAfter(strings.TrimSpace(note), "\n")[0] + "\n"
	writeFile(t, readme, note)
	syncLedgerDigest(t, clone, "tpl.personal-config.README.md", note)
	commitAll(t, clone, "a template change after the base")
	commitAll(t, clone, "gate under test")
	tree := strings.TrimSpace(runChecker(t, clone, "tree", Dir))
	head := strings.TrimSpace(gitRun(t, clone, "rev-parse", "--short", "HEAD"))
	manifest := filepath.Join(clone, Dir, "MANIFEST.tsv")
	who := "model\tfamily"
	if m := regexp.MustCompile(`(?m)^review\t([^\t]+\t[^\t]+)\t`).FindStringSubmatch(readFile(t, manifest)); m != nil {
		who = m[1]
	}
	text := regexp.MustCompile(`(?m)^review\t.*\n`).ReplaceAllString(readFile(t, manifest), "")
	writeFile(t, manifest, text+"review\t"+who+"\t"+tree+"\t0297479c.."+head+"\t2026-12-23\n")
	syncLedgerDigest(t, clone, "tpl.personal-config.MANIFEST.tsv", readFile(t, manifest))
	commitAll(t, clone, "attest")
	return clone
}

// syncLedgerDigest sets the split ledger's digest for one template row, as an attestation commit does.
func syncLedgerDigest(t *testing.T, clone, id, text string) {
	t.Helper()
	path := filepath.Join(clone, "docs", "plans", "2026-12-23-gap-core-personal-split-ledger.tsv")
	lines := strings.Split(readFile(t, path), "\n")
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		switch {
		case len(cells) > 4 && cells[0] == "row" && cells[1] == id:
			cells[4] = digest([]byte(text))
		case len(cells) > 6 && cells[0] == "instance" && cells[1] == id:
			cells[6] = digest([]byte(text))
		default:
			continue
		}
		lines[i] = strings.Join(cells, "\t")
	}
	writeFile(t, path, strings.Join(lines, "\n"))
}

// setReviewRange rewrites the review row's commit range, as a forged attestation commit would.
func setReviewRange(t *testing.T, dir string, change func(start, end string) string) {
	t.Helper()
	path := filepath.Join(dir, Dir, "MANIFEST.tsv")
	lines := strings.Split(readFile(t, path), "\n")
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		if cells[0] == "review" {
			start, end, _ := strings.Cut(cells[4], "..")
			cells[4] = change(start, end)
			lines[i] = strings.Join(cells, "\t")
		}
	}
	writeFile(t, path, strings.Join(lines, "\n"))
	syncLedgerDigest(t, dir, "tpl.personal-config.MANIFEST.tsv", readFile(t, path))
	commitAll(t, dir, "forge the review range")
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "--allow-empty", "-m", msg)
}

var (
	checkerOnce sync.Once
	checkerBin  string
	checkerErr  error
)

// checker builds the templatecheck command once per test run, from this working tree.
func checker(t *testing.T) string {
	t.Helper()
	checkerOnce.Do(func() {
		dir, err := os.MkdirTemp("", "templatecheck-")
		if err != nil {
			checkerErr = err
			return
		}
		checkerBin = filepath.Join(dir, "templatecheck")
		out, err := exec.Command("go", "build", "-o", checkerBin, "./cmd").CombinedOutput()
		if err != nil {
			checkerErr = fmt.Errorf("%v: %s", err, out)
		}
	})
	if checkerErr != nil {
		t.Fatal(checkerErr)
	}
	return checkerBin
}

func TestMain(m *testing.M) {
	code := m.Run()
	if checkerBin != "" {
		os.RemoveAll(filepath.Dir(checkerBin))
	}
	os.Exit(code)
}

func runChecker(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(checker(t), args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("templatecheck %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// historyCmd runs only the history scan, the part of the gate most cases exercise, without the full script.
func historyCmd(t *testing.T, dir string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(checker(t), "history", gateBase)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	return cmd
}

func finalGate(t *testing.T, dir string) (string, bool) {
	t.Helper()
	cmd := exec.Command("sh", "scripts/template-privacy.sh", "--final")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEMPLATE_PRIVACY_BASE="+gateBase)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// CI runs --record: the review binding and range coverage with git alone, without the scans a reviewer's
// machine already ran.
func TestRecordGateChecksTheReviewRange(t *testing.T) {
	dir := gateClone(t)
	record := func() (string, bool) {
		cmd := exec.Command("sh", "scripts/template-privacy.sh", "--record")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TEMPLATE_PRIVACY_BASE="+gateBase)
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	if out, ok := record(); !ok {
		t.Fatalf("an attested candidate failed --record:\n%s", out)
	}
	first := strings.Fields(gitRun(t, dir, "rev-list", "--reverse", gateBase+"..HEAD", "--", "templates/"))[0]
	setReviewRange(t, dir, func(start, end string) string { return first[:8] + ".." + end })
	if out, ok := record(); ok || !strings.Contains(out, "does not cover every template commit") {
		t.Fatalf("--record passed a review range that leaves out a template commit:\n%s", out)
	}
}

func TestFinalGateBindsReviewToCandidate(t *testing.T) {
	base := gateClone(t)
	if out, ok := finalGate(t, base); !ok {
		t.Fatalf("an attested candidate failed:\n%s", out)
	}
	cases := map[string]struct {
		want   string
		mutate func(t *testing.T, dir string)
	}{
		"manifest-only provenance change after review": {"changed after the review", func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			writeFile(t, path, strings.Replace(readFile(t, path), "\t0297479c:global/docs/agents/dry.md:1-12\t", "\tnew\t", 1))
			commitAll(t, dir, "change a provenance")
		}},
		"payload changed and reverted after review": {"template commits after the reviewed range", func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
			old := readFile(t, path)
			writeFile(t, path, old+"one more rule\n")
			commitAll(t, dir, "change")
			writeFile(t, path, old)
			commitAll(t, dir, "revert")
		}},
		"uncommitted README change": {"uncommitted changes", func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "README.md")
			writeFile(t, path, readFile(t, path)+"\nmore\n")
		}},
		"an empty review range": {"is an empty range", func(t *testing.T, dir string) {
			setReviewRange(t, dir, func(start, end string) string { return end + ".." + end })
		}},
		"a review range that leaves out the first template commit": {"does not cover every template commit", func(t *testing.T, dir string) {
			first := strings.Fields(gitRun(t, dir, "rev-list", "--reverse", gateBase+"..HEAD", "--", "templates/"))[0]
			setReviewRange(t, dir, func(start, end string) string { return first[:8] + ".." + end })
		}},
		"a manifest change committed and reverted after review": {"changed after the review", func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			old := readFile(t, path)
			writeFile(t, path, strings.Replace(old, "\t0297479c:global/docs/agents/dry.md:1-12\t", "\tnew\t", 1))
			commitAll(t, dir, "change a provenance")
			writeFile(t, path, old)
			commitAll(t, dir, "revert it")
		}},
		"a second review row": {"more than one review row", func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			text := readFile(t, path)
			review := regexp.MustCompile(`(?m)^review\t.*\n`).FindString(text)
			writeFile(t, path, text+strings.Replace(review, "gate-test", "older", 1))
			commitAll(t, dir, "two reviews")
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "gap")
			gitRun(t, "", "clone", "-q", base, dir)
			c.mutate(t, dir)
			if out, ok := finalGate(t, dir); ok || !strings.Contains(out, c.want) {
				t.Fatalf("the gate passed or failed for another reason (want %q):\n%s", c.want, out)
			}
		})
	}
}

func TestHistoryScanSeesAddedLinesStartingWithPlus(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	writeFile(t, path, old+"+ssh 10.1.2.3\n")
	commitAll(t, dir, "add a line that starts with a plus")
	writeFile(t, path, old)
	commitAll(t, dir, "remove it")
	cmd := historyCmd(t, dir)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "10.1.2.3") {
		t.Fatalf("an added line starting with + escaped the history scan:\n%s", out)
	}
}

func TestHistoryScanSeesTemplateCommitsHiddenByAMerge(t *testing.T) {
	dir := gateClone(t)
	main := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
	gitRun(t, dir, "checkout", "-q", "-b", "side")
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	writeFile(t, path, readFile(t, path)+"ssh 10.1.2.3\n")
	commitAll(t, dir, "side change")
	gitRun(t, dir, "checkout", "-q", main)
	gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "merge", "-q", "-s", "ours", "--no-edit", "side")
	cmd := historyCmd(t, dir)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "10.1.2.3") {
		t.Fatalf("a template commit on a merged side branch escaped the history scan:\n%s", out)
	}
}

func TestHistoryScanSeesMergeResolutionOnlyLines(t *testing.T) {
	dir := gateClone(t)
	main := strings.TrimSpace(gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD"))
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	gitRun(t, dir, "checkout", "-q", "-b", "side")
	writeFile(t, filepath.Join(dir, Dir, "policy", "docs", "naming.md.example"), readFile(t, filepath.Join(dir, Dir, "policy", "docs", "naming.md.example"))+"side line\n")
	commitAll(t, dir, "side")
	gitRun(t, dir, "checkout", "-q", main)
	gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "merge", "-q", "--no-commit", "--no-ff", "side")
	writeFile(t, path, old+"ssh 10.1.2.3 token ghp_"+strings.Repeat("A1b2C3d4E5", 3)+"abcdef\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "--no-edit")
	writeFile(t, path, old)
	commitAll(t, dir, "remove it")
	cmd := exec.Command("sh", "scripts/template-privacy.sh")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEMPLATE_PRIVACY_BASE="+gateBase)
	out, err := cmd.CombinedOutput()
	if err == nil || !regexp.MustCompile(`FAIL history \S+@\w+: IP address "10\.1\.2\.3"`).Match(out) {
		t.Fatalf("a line added only while resolving a merge escaped the history scan:\n%s", out)
	}
	if !regexp.MustCompile(`leaks found: [1-9]`).Match(out) {
		t.Fatalf("the secret scan missed the merge-only line:\n%s", out)
	}
}

func TestHistoricalManifestValuesAreScanned(t *testing.T) {
	for _, id := range []string{"tpl.10.1.2.3", "tpl.fixture_account", "tpl.buildbox.example-corp.net"} {
		t.Run(id, func(t *testing.T) {
			dir := gateClone(t)
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			old := readFile(t, path)
			writeFile(t, path, strings.Replace(old, "\ttpl.personal-config.catalog.toml.example\t", "\t"+id+"\t", 1))
			commitAll(t, dir, "superseded manifest")
			writeFile(t, path, old)
			commitAll(t, dir, "corrected manifest")
			cmd := historyCmd(t, dir)
			if out, err := cmd.CombinedOutput(); err == nil {
				t.Fatalf("a superseded manifest with ledger_id %s passed:\n%s", id, out)
			}
		})
	}
	t.Run("a url row in a superseded manifest", func(t *testing.T) {
		dir := gateClone(t)
		path := filepath.Join(dir, Dir, "MANIFEST.tsv")
		old := readFile(t, path)
		writeFile(t, path, old+"url\thttps://github.com/cursor/Users/fixtureperson/notes\tr\n")
		commitAll(t, dir, "list a url")
		writeFile(t, path, old)
		commitAll(t, dir, "unlist it")
		cmd := historyCmd(t, dir)
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("a superseded manifest with a url row passed:\n%s", out)
		}
	})
}

func TestHistoricalReviewRangeMustResolve(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "MANIFEST.tsv")
	old := readFile(t, path)
	tree := strings.TrimSpace(strings.Fields(strings.SplitAfter(runChecker(t, dir, "check", Dir), "tree ")[1])[0])
	tree = strings.TrimSuffix(tree, ",")
	writeFile(t, path, regexp.MustCompile(`review\t.*\n`).ReplaceAllString(old, "")+"review\tmodel\tfamily\t"+tree+"\tdeadbeef1234..cafe5678abcd\t2026-12-24\n")
	commitAll(t, dir, "a review row with made-up ends")
	writeFile(t, path, old)
	commitAll(t, dir, "drop it")
	out, err := historyCmd(t, dir).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "deadbeef1234") {
		t.Fatalf("a superseded review range with made-up ends passed:\n%s", out)
	}
}

func TestHistoryScanKeepsLinesThatLookLikeDiffHeaders(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	writeFile(t, path, old+"++ b/10.1.2.3\n")
	commitAll(t, dir, "a line that looks like a header")
	writeFile(t, path, old)
	commitAll(t, dir, "remove it")
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "10.1.2.3") {
		t.Fatalf("an added line that looks like a diff header escaped the history scan:\n%s", out)
	}
}

func TestHistoryScanReadsBinaryLookingFiles(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	writeFile(t, path, old+"\x00ssh 10.1.2.3\n")
	commitAll(t, dir, "a file git calls binary")
	writeFile(t, path, old)
	commitAll(t, dir, "remove it")
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "10.1.2.3") {
		t.Fatalf("a file git treats as binary escaped the history scan:\n%s", out)
	}
}

func TestHistoryScanIgnoresGitColorAndTextconv(t *testing.T) {
	dir := gateClone(t)
	gitRun(t, dir, "config", "color.diff", "always")
	gitRun(t, dir, "config", "color.ui", "always")
	gitRun(t, dir, "config", "diff.hide.textconv", "true")
	writeFile(t, filepath.Join(dir, ".gitattributes"), "*.example diff=hide\n")
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	writeFile(t, path, old+"ssh 10.1.2.3\n")
	commitAll(t, dir, "add")
	writeFile(t, path, old)
	commitAll(t, dir, "remove")
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "10.1.2.3") {
		t.Fatalf("git color or textconv hid a history line:\n%s", out)
	}
}

func TestOlderManifestDigestsMustMatchTheirCommit(t *testing.T) {
	for _, col := range []string{"sha256", "tree_sha256"} {
		t.Run(col, func(t *testing.T) {
			dir := gateClone(t)
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			old := readFile(t, path)
			secret := strings.Repeat("0123456789abcdef", 4)
			var changed string
			if col == "sha256" {
				changed = regexp.MustCompile(`(?m)^(file\t[^\t]+\t)[0-9a-f]{64}`).ReplaceAllString(old, "${1}"+secret)
			} else {
				changed = regexp.MustCompile(`(?m)^(review\t[^\t]+\t[^\t]+\t)[0-9a-f]{64}`).ReplaceAllString(old, "${1}"+secret)
			}
			writeFile(t, path, changed)
			commitAll(t, dir, "hide a value in a digest column")
			writeFile(t, path, old)
			commitAll(t, dir, "restore")
			cmd := historyCmd(t, dir)
			if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "does not match") {
				t.Fatalf("an older manifest with a wrong %s passed:\n%s", col, out)
			}
		})
	}
}

func TestOlderManifestProvenanceAndOtherManifests(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"a provenance revision that is not a public commit": func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			old := readFile(t, path)
			writeFile(t, path, strings.Replace(old, "\t0297479c:global/docs/agents/dry.md:", "\t7f3c9a1e5b2d8c4f6a0e9b1d3c5a7e9f2b4d6c8a:global/docs/agents/dry.md:", 1))
			commitAll(t, dir, "hide a value in provenance")
			writeFile(t, path, old)
			commitAll(t, dir, "restore")
		},
		"provenance lines past the end of the file": func(t *testing.T, dir string) {
			path := filepath.Join(dir, Dir, "MANIFEST.tsv")
			old := readFile(t, path)
			writeFile(t, path, regexp.MustCompile(`0297479c:global/docs/agents/dry\.md:[0-9-]+`).ReplaceAllString(old, "0297479c:global/docs/agents/dry.md:1-99999999"))
			commitAll(t, dir, "hide digits in provenance lines")
			writeFile(t, path, old)
			commitAll(t, dir, "restore")
		},
		"another MANIFEST.tsv under templates": func(t *testing.T, dir string) {
			path := filepath.Join(dir, "templates", "archive", "MANIFEST.tsv")
			writeFile(t, path, "kind\tfields\nfile\ta.example\t"+strings.Repeat("7f3c9a1e", 8)+"\ttpl.x\tnew\tr\n")
			commitAll(t, dir, "an archive manifest")
			writeFile(t, path, "")
			commitAll(t, dir, "empty it")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			dir := gateClone(t)
			mutate(t, dir)
			cmd := historyCmd(t, dir)
			if out, err := cmd.CombinedOutput(); err == nil {
				t.Fatalf("passed:\n%s", out)
			}
		})
	}
}

func TestHistoryScanSeesGitlinkPaths(t *testing.T) {
	dir := gateClone(t)
	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	gitRun(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+head+",templates/fixture@example.org")
	gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "-m", "a gitlink")
	gitRun(t, dir, "rm", "-q", "--cached", "templates/fixture@example.org")
	gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit", "-q", "-m", "remove it")
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "fixture@example.org") {
		t.Fatalf("a gitlink path escaped the history scan:\n%s", out)
	}
}

func TestHistoryScanSeesEmptyDirectoryNames(t *testing.T) {
	dir := gateClone(t)
	empty := strings.TrimSpace(gitRunIn(t, dir, "", "mktree"))
	templates := gitRun(t, dir, "ls-tree", "HEAD:templates")
	sub := strings.TrimSpace(gitRunIn(t, dir, templates+"040000 tree "+empty+"\tfixture_account\n", "mktree"))
	root := gitRun(t, dir, "ls-tree", "HEAD")
	root = regexp.MustCompile(`(?m)^040000 tree [0-9a-f]+\ttemplates$`).ReplaceAllString(root, "040000 tree "+sub+"\ttemplates")
	tree := strings.TrimSpace(gitRunIn(t, dir, root, "mktree"))
	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	headTree := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD^{tree}"))
	with := strings.TrimSpace(gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit-tree", tree, "-p", head, "-m", "an empty folder"))
	back := strings.TrimSpace(gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit-tree", headTree, "-p", with, "-m", "remove it"))
	gitRun(t, dir, "update-ref", "HEAD", back)
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "fixture_account") {
		t.Fatalf("an empty folder's name escaped the history scan:\n%s", out)
	}
}

func TestGateRefusesShallowHistory(t *testing.T) {
	full := gateClone(t)
	gitRun(t, full, "config", "uploadpack.allowAnySHA1InWant", "true")
	base := strings.TrimSpace(gitRun(t, full, "rev-parse", "0297479c"))
	dir := filepath.Join(t.TempDir(), "shallow")
	gitRun(t, "", "clone", "-q", "--depth", "3", "file://"+full, dir)
	gitRun(t, dir, "fetch", "-q", "--depth", "1", "origin", base)
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "shallow") {
		t.Fatalf("the gate ran on shallow history:\n%s", out)
	}
}

func gitRunIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestGateIgnoresReplaceRefs(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	writeFile(t, path, old+"ssh 10.1.2.3\n")
	commitAll(t, dir, "add")
	bad := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	parentTree := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD~1^{tree}"))
	parent := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD~1"))
	clean := strings.TrimSpace(gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit-tree", parentTree, "-p", parent, "-m", "add"))
	writeFile(t, path, old)
	commitAll(t, dir, "remove")
	gitRun(t, dir, "replace", bad, clean)
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "10.1.2.3") {
		t.Fatalf("a replace ref hid a committed line:\n%s", out)
	}
}

func TestGateIgnoresGrafts(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "policy", "docs", "dry.md.example")
	old := readFile(t, path)
	writeFile(t, path, old+"ssh 10.1.2.3\n")
	commitAll(t, dir, "add")
	writeFile(t, path, old)
	commitAll(t, dir, "remove")
	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	grafts := filepath.Join(t.TempDir(), "grafts")
	writeFile(t, grafts, head+"\n")
	gate := func(env ...string) (string, error) {
		cmd := historyCmd(t, dir)
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := gate("GIT_GRAFT_FILE=" + grafts); err == nil || !strings.Contains(out, "10.1.2.3") {
		t.Fatalf("GIT_GRAFT_FILE hid committed history:\n%s", out)
	}
	writeFile(t, filepath.Join(dir, ".git", "info", "grafts"), head+"\n")
	if out, err := gate(); err == nil || !strings.Contains(out, "grafts file") {
		t.Fatalf("a grafts file was not refused:\n%s", out)
	}
}

func TestSecretScanReadsHistory(t *testing.T) {
	dir := gateClone(t)
	cmd := exec.Command("sh", "scripts/template-privacy.sh")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEMPLATE_PRIVACY_BASE="+gateBase)
	out, _ := cmd.CombinedOutput()
	if regexp.MustCompile(`\b0 commits scanned|ERR`).Match(out) || !regexp.MustCompile(`[1-9][0-9]* commits scanned`).Match(out) {
		t.Fatalf("the secret scan did not read the template history:\n%s", out)
	}
}

func TestHistoryScanSeesANonFolderTemplatesEntry(t *testing.T) {
	dir := gateClone(t)
	link := strings.TrimSpace(gitRunIn(t, dir, "/srv/private-fixture/config", "hash-object", "-w", "--stdin"))
	root := gitRun(t, dir, "ls-tree", "HEAD")
	root = regexp.MustCompile(`(?m)^040000 tree [0-9a-f]+\ttemplates$`).ReplaceAllString(root, "120000 blob "+link+"\ttemplates")
	tree := strings.TrimSpace(gitRunIn(t, dir, root, "mktree"))
	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	headTree := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD^{tree}"))
	with := strings.TrimSpace(gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit-tree", tree, "-p", head, "-m", "templates as a link"))
	back := strings.TrimSpace(gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit-tree", headTree, "-p", with, "-m", "restore"))
	gitRun(t, dir, "update-ref", "HEAD", back)
	cmd := historyCmd(t, dir)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "templates at") {
		t.Fatalf("a templates entry that is not a folder escaped the history scan:\n%s", out)
	}
}

func TestAttestedAllowsOnlyAttestationFields(t *testing.T) {
	reviewed := "kind\tfields\nfile\ta.example\t" + strings.Repeat("a", 64) + "\ttpl.t1\tnew\tpending\n"
	ok := "kind\tfields\nfile\ta.example\t" + strings.Repeat("a", 64) + "\ttpl.t1\tnew\tmodel-x\nreview\tmodel\tfamily\t" + strings.Repeat("b", 64) + "\tabc1234..def5678\t2026-12-23\n"
	bad := strings.Replace(ok, "\ttpl.t1\t", "\ttpl.t2\t", 1)
	parse := func(s string) *Manifest {
		m, err := ParseManifest(s)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	if err := Attested(parse(reviewed), parse(ok)); err != nil {
		t.Fatalf("attestation-only change refused: %v", err)
	}
	if err := Attested(parse(reviewed), parse(bad)); err == nil {
		t.Fatal("a ledger_id change passed as attestation")
	}
}

// gateAt runs the full gate in dir with the given mode and base.
// gateBase is the base the gate tests scan from: a tag gateClone puts on the checkout's own tip, so history holds
// only the commits a test adds, as on a pull request, whatever squash merges the checkout already has.
const gateBase = "gate-base"

func gateAt(t *testing.T, dir, mode, base string) (string, bool) {
	t.Helper()
	cmd := exec.Command("sh", "scripts/template-privacy.sh", mode)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEMPLATE_PRIVACY_BASE="+base)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// A squash merge leaves the reviewed branch commits off master. On master, with no template commit since the
// base, the review row's tree hash alone binds the payload, so both gate modes pass. A candidate that does add
// template commits must still name a reviewed range on its own history.
func TestGateAfterSquashMerge(t *testing.T) {
	dir := gateClone(t)
	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	tree := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD^{tree}"))
	squash := strings.TrimSpace(gitRun(t, dir, "-c", "user.name=gap", "-c", "user.email=gap@example.com", "commit-tree", tree, "-p", gateBase, "-m", "squash"))
	gitRun(t, dir, "checkout", "-q", "--detach", squash)
	if cmd := exec.Command("git", "-C", dir, "merge-base", "--is-ancestor", head, squash); cmd.Run() == nil {
		t.Fatal("the squash commit still has the reviewed head in its history")
	}
	for _, mode := range []string{"--final", "--record"} {
		if out, ok := gateAt(t, dir, mode, squash); !ok {
			t.Errorf("%s on the squash-merged master failed:\n%s", mode, out)
		}
		if out, ok := gateAt(t, dir, mode, gateBase); ok || !strings.Contains(out, "not part of this branch's history") {
			t.Errorf("%s passed a candidate whose template commits are not in the reviewed range:\n%s", mode, out)
		}
	}
}

// A base that names no commit fails the gate in every mode instead of reading as "no template commits".
func TestGateRefusesMissingBase(t *testing.T) {
	dir := gateClone(t)
	for _, mode := range []string{"--final", "--record"} {
		if out, ok := gateAt(t, dir, mode, "origin/does-not-exist"); ok || !strings.Contains(out, "does not name a commit") {
			t.Errorf("%s passed with a missing base:\n%s", mode, out)
		}
	}
}

// A squash merge leaves the base's review row naming branch commits off its history. A candidate that inherits
// that row unchanged passes the history scan; a candidate that writes such a row itself does not.
func TestHistoryTrustsOnlyTheBaseReviewRow(t *testing.T) {
	dir := gateClone(t)
	path := filepath.Join(dir, Dir, "MANIFEST.tsv")
	old := readFile(t, path)
	orphan := regexp.MustCompile(`(?m)(^review\t[^\t]+\t[^\t]+\t[0-9a-f]{64}\t)[^\t]+`).ReplaceAllString(old, "${1}0297479c..deadbeef")
	writeFile(t, path, orphan)
	syncLedgerDigest(t, dir, "tpl.personal-config.MANIFEST.tsv", orphan)
	commitAll(t, dir, "a base whose review row a squash orphaned")
	base := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	writeFile(t, filepath.Join(dir, "notes.txt"), "an unrelated change\n")
	commitAll(t, dir, "inherit the row")
	cmd := exec.Command(checker(t), "history", base)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("an inherited base review row failed history:\n%s", out)
	}
	cmd = exec.Command(checker(t), "history", gateBase)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "deadbeef") {
		t.Fatalf("a review row the candidate wrote with an unreachable end passed:\n%s", out)
	}
}
