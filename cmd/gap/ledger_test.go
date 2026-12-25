package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The split ledger (docs/plans/2026-12-23-gap-core-personal-split-ledger.tsv) lists every approved policy
// instance per migration phase. ledgerPhase is the phase this tree is in; each split PR moves it.
const ledgerPhase = "D"

const ledgerPath = "../../docs/plans/2026-12-23-gap-core-personal-split-ledger.tsv"

var (
	ledgerPhases   = []string{"base", "A", "B", "B2", "S", "C", "D", "E", "F", "G", "H"}
	ledgerRowCols  = []string{"id", "src_rev", "src_loc", "src_sha256", "kind", "eligibility", "approved_by", "pr"}
	ledgerInstCols = []string{"id", "layer", "surface", "path", "heading", "sha256", "from_phase", "to_phase", "when", "op"}
	ledgerEnums    = map[string][]string{
		"kind":        {"source", "add", "generated"},
		"eligibility": {"public", "private"},
		"layer":       {"core", "personal", "repo", "template", "skill", "generated"},
		"surface":     {"published", "file"},
		"when":        {"always", "personal=on", "personal=off", "personal=stored-off"},
		"op":          {"keep", "copy", "rewrite", "delete"},
	}
	ledgerSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type ledgerRecord map[string]string

type splitLedger struct {
	rows      map[string]ledgerRecord
	rowOrder  []string
	instances []ledgerRecord
}

func parseSplitLedger(text string) (*splitLedger, error) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) == 0 || lines[0] != "record\tfields" {
		return nil, errors.New("ledger: the first line must be record<TAB>fields")
	}
	l := &splitLedger{rows: map[string]ledgerRecord{}}
	for i, line := range lines[1:] {
		n := i + 2
		cells := strings.Split(line, "\t")
		var cols []string
		switch cells[0] {
		case "row":
			cols = ledgerRowCols
		case "instance":
			cols = ledgerInstCols
		default:
			return nil, fmt.Errorf("ledger:%d: unknown record %q", n, cells[0])
		}
		if len(cells)-1 != len(cols) {
			return nil, fmt.Errorf("ledger:%d: %s has %d columns, want %d", n, cells[0], len(cells)-1, len(cols))
		}
		r := ledgerRecord{}
		for j, c := range cols {
			v := cells[j+1]
			if c == "when" && v == "" {
				v = "always"
			}
			if allowed, ok := ledgerEnums[c]; ok && !slices.Contains(allowed, v) {
				return nil, fmt.Errorf("ledger:%d: %s %q is not one of %v", n, c, v, allowed)
			}
			if (c == "src_sha256" || c == "sha256") && !ledgerSHA.MatchString(v) {
				return nil, fmt.Errorf("ledger:%d: %s must be 64 hex characters", n, c)
			}
			if (c == "from_phase" || c == "to_phase" && v != "") && !slices.Contains(ledgerPhases, v) {
				return nil, fmt.Errorf("ledger:%d: %s %q is not a phase", n, c, v)
			}
			r[c] = v
		}
		if cells[0] == "row" {
			if _, dup := l.rows[r["id"]]; dup {
				return nil, fmt.Errorf("ledger:%d: row %s twice", n, r["id"])
			}
			l.rows[r["id"]] = r
			l.rowOrder = append(l.rowOrder, r["id"])
			continue
		}
		row, ok := l.rows[r["id"]]
		if !ok {
			return nil, fmt.Errorf("ledger:%d: instance of unknown row %s", n, r["id"])
		}
		if r["layer"] == "template" && row["eligibility"] != "public" {
			return nil, fmt.Errorf("ledger:%d: %s is private and cannot have a template instance", n, r["id"])
		}
		if r["to_phase"] != "" && slices.Index(ledgerPhases, r["to_phase"]) < slices.Index(ledgerPhases, r["from_phase"]) {
			return nil, fmt.Errorf("ledger:%d: to_phase before from_phase", n)
		}
		l.instances = append(l.instances, r)
	}
	return l, nil
}

func (l *splitLedger) format() string {
	var b strings.Builder
	b.WriteString("record\tfields\n")
	for _, id := range l.rowOrder {
		b.WriteString("row")
		for _, c := range ledgerRowCols {
			b.WriteString("\t" + l.rows[id][c])
		}
		b.WriteString("\n")
	}
	for _, r := range l.instances {
		b.WriteString("instance")
		for _, c := range ledgerInstCols {
			b.WriteString("\t" + r[c])
		}
		b.WriteString("\n")
	}
	return b.String()
}

// ledgerUnit is one instance as the checker finds it: a line, or a whole file when heading is <file>.
type ledgerUnit struct{ layer, surface, path, heading, sha string }

func (u ledgerUnit) String() string {
	return u.layer + " " + u.surface + " " + u.path + " [" + u.heading + "] " + u.sha[:12]
}

func (l *splitLedger) expected(phase, config string) []ledgerUnit {
	at := slices.Index(ledgerPhases, phase)
	var out []ledgerUnit
	for _, r := range l.instances {
		if r["op"] == "delete" || slices.Index(ledgerPhases, r["from_phase"]) > at || r["to_phase"] != "" && slices.Index(ledgerPhases, r["to_phase"]) < at {
			continue
		}
		if r["when"] != "always" && r["when"] != "personal="+config {
			continue
		}
		out = append(out, ledgerUnit{r["layer"], r["surface"], r["path"], r["heading"], r["sha256"]})
	}
	return out
}

var headingLine = regexp.MustCompile(`^(#{1,6}) (.*)$`)

func markdownUnits(layer, surface, path, text string) []ledgerUnit {
	var out []ledgerUnit
	type head struct {
		level int
		text  string
	}
	var chain []head
	fence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "```") {
			fence = !fence
		} else if m := headingLine.FindStringSubmatch(line); !fence && m != nil {
			chain = slices.DeleteFunc(chain, func(h head) bool { return h.level >= len(m[1]) })
			chain = append(chain, head{len(m[1]), m[2]})
		}
		names := make([]string, len(chain))
		for i, h := range chain {
			names[i] = h.text
		}
		out = append(out, ledgerUnit{layer, surface, path, strings.Join(names, " > "), digest(line)})
	}
	return out
}

var personalBegin = regexp.MustCompile(`^<!-- gap:personal:begin source=\S+ sha256=[0-9a-f]{64} -->$`)

// actualUnits finds every policy instance in repoRoot for one personal configuration: the published block
// that effectivePolicy builds, every file under global/, and every starter file under templates/.
func actualUnits(t *testing.T, repoRoot, config string) []ledgerUnit {
	t.Helper()
	home := t.TempDir()
	personal := filepath.Join(userConfigDir(home), "policy")
	switch config {
	case "on":
		write(t, filepath.Join(personal, "AGENTS.md"), "## Fixture personal rules\n")
	case "stored-off":
		write(t, filepath.Join(personal, "AGENTS.md"), "## Fixture personal rules\n")
		write(t, userConfigFile(home), "[policy]\noverlay = false\n")
	}
	p, err := resolvePersonal(home, repoRoot, false)
	if err != nil {
		t.Fatal(err)
	}
	docs := filepath.Join(repoRoot, "global", "docs", "agents")
	b, err := effectivePolicy(policyInput{read: repoReader(repoRoot), docs: docs, personal: p})
	if err != nil {
		t.Fatal(err)
	}
	var out []ledgerUnit
	gen := func(line string) {
		out = append(out, ledgerUnit{"generated", "published", "<block>", "", digest(line)})
	}
	core := strings.ReplaceAll(b.core, "]("+docs+"/", "](docs/agents/")
	gen(gapBegin)
	out = append(out, markdownUnits("core", "published", "global/AGENTS.md", core)...)
	if b.personal != "" {
		lines := strings.Split(strings.TrimSuffix(b.personal, "\n"), "\n")
		if !personalBegin.MatchString(lines[0]) {
			t.Fatalf("personal begin marker %q", lines[0])
		}
		gen("<!-- gap:personal:begin source=<source> sha256=<digest> -->")
		gen(lines[1])
		gen(lines[len(lines)-1])
	}
	gen(gapEnd)
	for _, dir := range []string{"global", "templates"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(repoRoot, path)
			rel = filepath.ToSlash(rel)
			if rel == "global/AGENTS.md" {
				return nil
			}
			text := readString(t, path)
			if dir == "templates" {
				out = append(out, ledgerUnit{"template", "file", rel, "<file>", digest(text)})
				return nil
			}
			out = append(out, markdownUnits("core", "file", rel, text)...)
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	return out
}

// ledgerDiff compares two unit multisets and names every unexpected and every missing instance.
func ledgerDiff(expected, actual []ledgerUnit) []string {
	count := map[ledgerUnit]int{}
	for _, u := range expected {
		count[u]++
	}
	for _, u := range actual {
		count[u]--
	}
	var out []string
	for u, n := range count {
		switch {
		case n > 0:
			out = append(out, fmt.Sprintf("missing %dx %s", n, u))
		case n < 0:
			out = append(out, fmt.Sprintf("unexpected %dx %s", -n, u))
		}
	}
	slices.Sort(out)
	return out
}

func loadSplitLedger(t *testing.T) *splitLedger {
	t.Helper()
	l, err := parseSplitLedger(readString(t, ledgerPath))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestSplitLedgerMatchesTree(t *testing.T) {
	l := loadSplitLedger(t)
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, config := range []string{"off", "on", "stored-off"} {
		t.Run(config, func(t *testing.T) {
			if diff := ledgerDiff(l.expected(ledgerPhase, config), actualUnits(t, repo, config)); len(diff) > 0 {
				t.Fatalf("phase %s, personal %s:\n%s", ledgerPhase, config, strings.Join(diff, "\n"))
			}
		})
	}
}

func TestSplitLedgerCatchesDrift(t *testing.T) {
	l := loadSplitLedger(t)
	repo, _ := filepath.Abs(filepath.Join("..", ".."))
	actual := actualUnits(t, repo, "off")
	expected := l.expected(ledgerPhase, "off")
	extra := append(slices.Clone(actual), actual[1])
	if diff := ledgerDiff(expected, extra); len(diff) != 1 || !strings.HasPrefix(diff[0], "unexpected") {
		t.Fatalf("an extra copy was not caught: %v", diff)
	}
	if diff := ledgerDiff(expected, actual[1:]); len(diff) != 1 || !strings.HasPrefix(diff[0], "missing") {
		t.Fatalf("a missing instance was not caught: %v", diff)
	}
	changed := slices.Clone(actual)
	changed[1].sha = digest("changed")
	if diff := ledgerDiff(expected, changed); len(diff) != 2 {
		t.Fatalf("a changed digest was not caught: %v", diff)
	}
	if diff := ledgerDiff(l.expected(ledgerPhase, "on"), actual); len(diff) == 0 {
		t.Fatal("personal markers missing with personal on were not caught")
	}
	if diff := ledgerDiff(l.expected("base", "off"), actual); len(diff) == 0 {
		t.Fatal("B's starter files counted as approved at base")
	}
	past := &splitLedger{rows: l.rows, instances: slices.Clone(l.instances)}
	past.instances[0] = maps0(past.instances[0], "to_phase", "A")
	if diff := ledgerDiff(past.expected(ledgerPhase, "off"), actual); len(diff) == 0 {
		t.Fatal("a core instance kept past its to_phase was not caught")
	}
}

func maps0(r ledgerRecord, key, value string) ledgerRecord {
	out := ledgerRecord{}
	for k, v := range r {
		out[k] = v
	}
	out[key] = value
	return out
}

func TestSplitLedgerFixturesRoundTrip(t *testing.T) {
	text := readString(t, filepath.Join("testdata", "ledger", "valid.tsv"))
	l, err := parseSplitLedger(text)
	if err != nil {
		t.Fatal(err)
	}
	again, err := parseSplitLedger(l.format())
	if err != nil {
		t.Fatal(err)
	}
	if len(again.instances) != len(l.instances) || len(again.rows) != len(l.rows) {
		t.Fatal("reload changed the record count")
	}
	for i := range l.instances {
		for _, c := range ledgerInstCols {
			if l.instances[i][c] != again.instances[i][c] {
				t.Fatalf("instance %d %s: %q became %q", i, c, l.instances[i][c], again.instances[i][c])
			}
		}
	}
	for id, r := range l.rows {
		for _, c := range ledgerRowCols {
			if r[c] != again.rows[id][c] {
				t.Fatalf("row %s %s: %q became %q", id, c, r[c], again.rows[id][c])
			}
		}
	}
	whens := map[string]int{}
	for _, r := range l.instances {
		whens[r["when"]]++
	}
	if whens["always"] == 0 || whens["personal=on"] == 0 || whens["personal=stored-off"] == 0 {
		t.Fatalf("fixture must cover always (from an empty cell), personal=on and personal=stored-off: %v", whens)
	}
	if l.rows["p.private"]["eligibility"] != "private" {
		t.Fatal("fixture must keep a private row")
	}
	for _, config := range []string{"on", "stored-off", "off"} {
		got := map[string]bool{}
		for _, u := range l.expected("C", config) {
			got[u.path] = true
		}
		file, fragment := got["~/.config/gap/policy/docs/vcs.md"], got["<block>"]
		switch config {
		case "on":
			if !file || !fragment {
				t.Fatalf("on: file %v fragment %v", file, fragment)
			}
		case "stored-off":
			if !file || fragment {
				t.Fatalf("stored-off: file %v fragment %v", file, fragment)
			}
		case "off":
			if file || fragment {
				t.Fatalf("off: file %v fragment %v", file, fragment)
			}
		}
	}
}

func TestSplitLedgerRejectsBadFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "ledger", "invalid-*.tsv"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no invalid fixtures: %v", err)
	}
	for _, f := range files {
		if _, err := parseSplitLedger(readString(t, f)); err == nil {
			t.Errorf("%s loaded", f)
		}
	}
}

// Every starter payload file in MANIFEST.tsv names a public ledger row whose active template instance has the same path and digest.
func TestTemplateManifestResolvesInLedger(t *testing.T) {
	l := loadSplitLedger(t)
	manifest := readString(t, filepath.Join("..", "..", "templates", "personal-config", "MANIFEST.tsv"))
	active := map[string]ledgerUnit{}
	for _, r := range l.instances {
		if r["layer"] == "template" && slices.Index(ledgerPhases, r["from_phase"]) <= slices.Index(ledgerPhases, ledgerPhase) && (r["to_phase"] == "" || slices.Index(ledgerPhases, r["to_phase"]) >= slices.Index(ledgerPhases, ledgerPhase)) {
			active[r["id"]] = ledgerUnit{r["layer"], r["surface"], r["path"], r["heading"], r["sha256"]}
		}
	}
	files := 0
	for _, line := range strings.Split(strings.TrimSpace(manifest), "\n")[1:] {
		cells := strings.Split(line, "\t")
		if cells[0] != "file" {
			continue
		}
		files++
		path, sha, id := cells[1], cells[2], cells[3]
		row, ok := l.rows[id]
		if !ok {
			t.Errorf("MANIFEST.tsv %s names ledger id %s, which the ledger does not have", path, id)
			continue
		}
		if row["eligibility"] != "public" {
			t.Errorf("%s: ledger row %s is %s; a template instance needs a public row", path, id, row["eligibility"])
		}
		u, ok := active[id]
		if !ok || u.path != "templates/personal-config/"+path || u.sha != sha {
			t.Errorf("%s: ledger %s has no active template instance at that path with sha256 %s (found %+v)", path, id, sha, u)
		}
	}
	if files == 0 {
		t.Fatal("MANIFEST.tsv lists no payload files")
	}
}
