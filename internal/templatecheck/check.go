// Package templatecheck validates the starter personal config in templates/personal-config: its manifest,
// its payload digests, and a scan for private data. The starter holds no URLs and no markup a renderer would
// decode, so what a reader sees is the plain text that was scanned.
package templatecheck

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/edheltzel/gap/internal/tomlsubset"
)

//go:embed words.txt
var wordList string

// vocabulary is every word the starter may use, lowercased. A word outside it fails, so a name, host or value
// that no pattern recognises still cannot pass unless a reviewer approved it into words.txt.
var vocabulary = strings.Fields(wordList)

var wordToken = regexp.MustCompile(`[A-Za-z0-9]+`)

// Dir is the starter folder, relative to the repo root.
const Dir = "templates/personal-config"

// metadata files are checked but are not payload.
var metadata = []string{"MANIFEST.tsv", "README.md"}

var columns = map[string][]string{
	"file":   {"path", "sha256", "ledger_id", "provenance", "reviewed_by"},
	"review": {"reviewer", "family", "tree_sha256", "commits", "date"},
}

// Row is one manifest line: its kind and its named fields.
type Row struct {
	Kind   string
	Fields map[string]string
	Line   int
}

// Manifest is a parsed MANIFEST.tsv.
type Manifest struct {
	Files   map[string]Row
	Reviews []Row
	Rows    []Row
}

var (
	hex64       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	ledgerID    = regexp.MustCompile(`^tpl\.[A-Za-z0-9._-]+$`)
	nameToken   = regexp.MustCompile(`^[a-z0-9]+(?:[.-][a-z0-9]+)*$`)
	commitRange = regexp.MustCompile(`^[0-9a-f]{7,40}\.\.[0-9a-f]{7,40}$`)
	isoDate     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	provenanceV = regexp.MustCompile(`^[0-9a-f]{7,40}:([^:]+):[0-9]+(?:-[0-9]+)?$`)
)

// ParseManifest reads MANIFEST.tsv. Its first line is the header `kind<TAB>fields`; each kind has fixed columns.
func ParseManifest(text string) (*Manifest, error) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) == 0 || lines[0] != "kind\tfields" {
		return nil, errors.New("MANIFEST.tsv: the first line must be the header kind<TAB>fields")
	}
	m := &Manifest{Files: map[string]Row{}}
	for i, line := range lines[1:] {
		n := i + 2
		cells := strings.Split(line, "\t")
		cols, ok := columns[cells[0]]
		if !ok {
			return nil, fmt.Errorf("MANIFEST.tsv:%d: unknown kind %q", n, cells[0])
		}
		if len(cells)-1 != len(cols) {
			return nil, fmt.Errorf("MANIFEST.tsv:%d: %s rows have %d columns (%s), got %d", n, cells[0], len(cols), strings.Join(cols, ", "), len(cells)-1)
		}
		r := Row{Kind: cells[0], Fields: map[string]string{}, Line: n}
		for j, c := range cols {
			if strings.TrimSpace(cells[j+1]) == "" {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: empty %s", n, c)
			}
			r.Fields[c] = cells[j+1]
		}
		switch r.Kind {
		case "file":
			if !hex64.MatchString(r.Fields["sha256"]) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: sha256 must be 64 lowercase hex characters", n)
			}
			if !nameToken.MatchString(r.Fields["reviewed_by"]) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: reviewed_by must be one lowercase name such as pending", n)
			}
			if !ledgerID.MatchString(r.Fields["ledger_id"]) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: ledger_id must be tpl. followed by letters, digits, dots, dashes or underscores", n)
			}
			if _, dup := m.Files[r.Fields["path"]]; dup {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: %s is listed twice", n, r.Fields["path"])
			}
			if p := r.Fields["provenance"]; p != "new" && !provenanceV.MatchString(p) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: provenance must be rev:path:line or new", n)
			}
			m.Files[r.Fields["path"]] = r
		case "review":
			if !hex64.MatchString(r.Fields["tree_sha256"]) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: review tree_sha256 must be 64 lowercase hex characters", n)
			}
			if !nameToken.MatchString(r.Fields["reviewer"]) || !nameToken.MatchString(r.Fields["family"]) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: review reviewer and family must each be one lowercase name", n)
			}
			if !commitRange.MatchString(r.Fields["commits"]) || !isoDate.MatchString(r.Fields["date"]) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: review commits must be <rev>..<rev> in hex and date YYYY-MM-DD", n)
			}
			if from, to, _ := strings.Cut(r.Fields["commits"], ".."); strings.HasPrefix(from, to) || strings.HasPrefix(to, from) {
				return nil, fmt.Errorf("MANIFEST.tsv:%d: review commits %s is an empty range", n, r.Fields["commits"])
			}
			m.Reviews = append(m.Reviews, r)
		}
		m.Rows = append(m.Rows, r)
	}
	return m, nil
}

// Payload lists the payload files under dir as slash paths: every file except the metadata files.
// A link, a hidden file, or a payload file without the .example suffix is an error.
func Payload(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return fmt.Errorf("%s: hidden files are not allowed in the starter", rel)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s: links are not allowed in the starter", rel)
		}
		if d.IsDir() || slices.Contains(metadata, rel) {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: only regular files are allowed in the starter", rel)
		}
		if !strings.HasSuffix(rel, ".example") {
			return fmt.Errorf("%s: payload files must end in .example", rel)
		}
		out = append(out, rel)
		return nil
	})
	slices.Sort(out)
	return out, err
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TreeHash is the sha256 of the sorted payload: one "path NUL sha256 LF" line per file.
func TreeHash(dir string, payload []string) (string, error) {
	h := sha256.New()
	for _, rel := range payload {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%s\n", rel, digest(b))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Report is the result of Check.
type Report struct {
	Tree     string
	Payload  []string
	Problems []string
	Reviewed bool
	Review   Row
}

// Check validates the manifest against the payload and scans every payload file, README.md, the AGENTS.md
// beside the starter folder and every manifest value. Reviewed is true when the one review row matches the current tree hash.
func Check(dir string) (*Report, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "MANIFEST.tsv"))
	if err != nil {
		return nil, err
	}
	m, err := ParseManifest(string(raw))
	if err != nil {
		return nil, err
	}
	payload, err := Payload(dir)
	if err != nil {
		return nil, err
	}
	r := &Report{Payload: payload}
	if r.Tree, err = TreeHash(dir, payload); err != nil {
		return nil, err
	}
	for _, rel := range payload {
		row, ok := m.Files[rel]
		if !ok {
			r.Problems = append(r.Problems, rel+": no file row in MANIFEST.tsv")
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		if digest(b) != row.Fields["sha256"] {
			r.Problems = append(r.Problems, fmt.Sprintf("%s: sha256 %s does not match MANIFEST.tsv:%d", rel, digest(b), row.Line))
		}
		r.Problems = append(r.Problems, Scan(rel, string(b))...)
	}
	for rel, row := range m.Files {
		if !slices.Contains(payload, rel) {
			r.Problems = append(r.Problems, fmt.Sprintf("MANIFEST.tsv:%d: %s has no payload file", row.Line, rel))
		}
	}
	for name, path := range map[string]string{"README.md": filepath.Join(dir, "README.md"), "templates/AGENTS.md": filepath.Join(dir, "..", "AGENTS.md")} {
		if b, err := os.ReadFile(path); err == nil {
			r.Problems = append(r.Problems, Scan(name, string(b))...)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	r.Problems = append(r.Problems, ScanManifest(m)...)
	if len(m.Reviews) > 1 {
		r.Problems = append(r.Problems, "MANIFEST.tsv: more than one review row; keep only the review of the current payload")
	}
	if len(m.Reviews) == 1 && m.Reviews[0].Fields["tree_sha256"] == r.Tree {
		r.Reviewed = true
		r.Review = m.Reviews[0]
	}
	slices.Sort(r.Problems)
	return r, nil
}

// Attested reports whether two manifests differ only in attestation fields: the review row and the
// reviewed_by column. Any other change, such as a new provenance or ledger id, needs a new review.
func Attested(reviewed, current *Manifest) error {
	strip := func(m *Manifest) []string {
		var out []string
		for _, r := range m.Rows {
			if r.Kind == "review" {
				continue
			}
			cells := []string{r.Kind}
			for _, c := range columns[r.Kind] {
				if c != "reviewed_by" {
					cells = append(cells, r.Fields[c])
				}
			}
			out = append(out, strings.Join(cells, "\t"))
		}
		return out
	}
	if !slices.Equal(strip(reviewed), strip(current)) {
		return errors.New("MANIFEST.tsv changed after the review beyond the review row and reviewed_by; review the change")
	}
	return nil
}

// ScanManifest scans every manifest value except the validated 64-hex integrity fields. A rev:path:line
// provenance is scanned as its path, and a ledger_id derived exactly from its row's path repeats that path, so
// only that id skips the scan; any other id is scanned like free text.
func ScanManifest(m *Manifest) []string {
	var out []string
	for _, row := range m.Rows {
		for _, col := range columns[row.Kind] {
			value := row.Fields[col]
			if col == "sha256" || col == "tree_sha256" || col == "commits" || col == "date" || col == "ledger_id" && value == derivedLedgerID(row.Fields["path"]) {
				continue
			}
			if p := provenanceV.FindStringSubmatch(value); col == "provenance" && p != nil {
				value = p[1]
			}
			out = append(out, Scan(fmt.Sprintf("MANIFEST.tsv:%d %s", row.Line, col), value)...)
		}
	}
	return out
}

// derivedLedgerID is the ledger id of a payload path.
func derivedLedgerID(path string) string {
	return "tpl.personal-config." + strings.ReplaceAll(path, "/", ".")
}

// htmlElements and htmlAttributes are HTML element and attribute names. A placeholder's first word may not be
// an element name and its later words may not be attribute names, so even a misplaced placeholder never reads
// as a real tag with real attributes.
var htmlElements = strings.Fields(`a abbr acronym address applet area article aside audio b base basefont bdi bdo bgsound
big blink blockquote body br button canvas caption center cite code col colgroup content data datalist dd del details dfn
dialog dir div dl dt element em embed fieldset figcaption figure font footer form frame frameset h1 h2 h3 h4 h5 h6 head
header hgroup hr html i iframe image img input ins isindex kbd keygen label legend li link listing main map mark marquee
math menu menuitem meta meter multicol nav nextid nobr noembed noframes noscript object ol optgroup option output p param
picture plaintext pre progress q rb rp rt rtc ruby s samp script search section select shadow slot small source spacer
span strike strong style sub summary sup svg table tbody td template textarea tfoot th thead time title tr track tt u ul
var video wbr xmp selectedcontent selectedoption fencedframe portal permission geolocation`)

var htmlAttributes = strings.Fields(`accept action alt async autofocus autoplay charset checked class cols content
contenteditable controls defer dir disabled download draggable enctype for form formaction height hidden high href id is
itemprop lang list loop media method min multiple muted name onclick onerror onload pattern ping placeholder poster rel
required role rows src srcdoc srcset style tabindex target title type usemap value width wrap`)

var (
	placeholderTag      = regexp.MustCompile(`^<[a-z]+(?:[- ][a-z]+)*>`)
	relativeTarget      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(?:/[a-z0-9][a-z0-9._-]*)*$`)
	referenceDefinition = regexp.MustCompile(`\]:`)
	encodingPattern     = regexp.MustCompile(`&#?[A-Za-z0-9]+;|\\|%[0-9A-Fa-f]{2}`)
	urlShapes           = []*regexp.Regexp{
		regexp.MustCompile(`//`),
		regexp.MustCompile(`(?i)www\.`),
		regexp.MustCompile(`(?i)[a-z0-9-]\.[a-z]{2,}\.?[/?#]`),
		regexp.MustCompile(`[A-Za-z0-9+.-]:[^\s)\]"'` + "`" + `>.;:!?]|[A-Za-z0-9+.-]:[.;:!?]+[^\s)\]"'` + "`" + `>.;:!?]`),
		regexp.MustCompile(`<[^<>]*:[^<>]*>`),
	}
	taskTag = regexp.MustCompile("^`?[a-z]+:<[a-z]+(?:[- ][a-z]+)*>`?[.,;:]?$")
)

// placeholderProblems lists every < in text that is not a placeholder in an allowed place. A placeholder is
// <lowercase words> whose first word is not an HTML element and whose later words are not HTML attributes.
// In a Markdown file it must sit inside a backtick code span, where a renderer shows it literally; other files
// (TOML, TSV) are not rendered.
func placeholderProblems(name, text string) []string {
	markdown := isMarkdownName(name)
	var spans [][]int
	if markdown {
		spans = lineCodeSpans(text)
	}
	inSpan := func(i, j int) bool {
		return slices.ContainsFunc(spans, func(s []int) bool { return i >= s[0] && j <= s[1] })
	}
	var out []string
	for i := 0; i < len(text); i++ {
		if text[i] != '<' {
			continue
		}
		tag := placeholderTag.FindString(text[i:])
		ok := tag != "" && (!markdown || inSpan(i, i+len(tag)))
		for k, w := range strings.FieldsFunc(strings.Trim(tag, "<>"), func(r rune) bool { return r == ' ' || r == '-' }) {
			ok = ok && !(k == 0 && slices.Contains(htmlElements, w)) && !(k > 0 && slices.Contains(htmlAttributes, w))
		}
		if !ok {
			out = append(out, text[i:min(i+16, len(text))])
		}
	}
	return out
}

// tomlKeys and tomlTables are the only TOML keys and table headers the starter uses. Any other assignment,
// table or inline table could hold a value no pattern names, so it fails.
var (
	tomlKeys   = []string{"overlay", "repo", "description", "tags"}
	tomlTables = []string{"[policy]", "[utilities.<id>]"}
)

// structureProblems lists braces anywhere and any = outside a TOML file. In a TOML file each line, with a
// leading # removed so commented examples count, is parsed with the same TOML reader gap uses: an
// assignment must set one bare key from tomlKeys, a table header must be one of tomlTables, and a line that
// does not parse may not hold =, open a table or start with a quote.
func structureProblems(name, text string) []string {
	var out []string
	if strings.ContainsAny(text, "{}") {
		out = append(out, "brace (no inline tables or templating)")
	}
	toml := strings.Contains(strings.TrimPrefix(name, "history "), ".toml")
	for _, line := range strings.Split(text, "\n") {
		short := line[:min(len(line), 24)]
		if !toml {
			if strings.Contains(line, "=") {
				out = append(out, "= outside a TOML file: "+short)
			}
			continue
		}
		body := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(body, "#"); ok {
			body = strings.TrimSpace(rest)
		}
		if body == "" || slices.Contains(tomlTables, body) {
			continue
		}
		doc, err := tomlsubset.Parse(body)
		if err != nil || len(doc) == 0 {
			if strings.Contains(body, "=") || strings.HasPrefix(body, "[") || strings.HasPrefix(body, "\"") || strings.HasPrefix(body, "'") {
				out = append(out, "TOML line the starter does not use: "+short)
			}
			continue
		}
		for key, value := range doc {
			if _, table := value.(map[string]any); table || !slices.Contains(tomlKeys, key) {
				out = append(out, "TOML key or table the starter does not use: "+short)
			}
		}
	}
	return out
}

// lineCodeSpans pairs backticks in order within each line. A pair that holds a | is not a span, since a table
// cell boundary splits it. A line with an odd number of backticks pairs none,
// and Scan fails it, so a span can never open on one line and close on another.
func lineCodeSpans(text string) [][]int {
	var spans [][]int
	start := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		var ticks []int
		for i := 0; i < len(line); i++ {
			if line[i] == '`' {
				ticks = append(ticks, start+i)
			}
		}
		if len(ticks)%2 == 0 {
			for k := 0; k < len(ticks); k += 2 {
				if !strings.Contains(text[ticks[k]:ticks[k+1]], "|") {
					spans = append(spans, []int{ticks[k], ticks[k+1] + 1})
				}
			}
		}
		start += len(line)
	}
	return spans
}

// isMarkdownName reports whether a scan name names a Markdown file: a payload path, a history name such as
// "history templates/x.md@0123abcd", or README.md.
func isMarkdownName(name string) bool {
	name = strings.TrimPrefix(name, "history ")
	if at := strings.LastIndexByte(name, '@'); at >= 0 {
		name = name[:at]
	}
	return strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".md.example")
}

// linkTargetProblems judges every inline Markdown link target from the character after "](" to the first ")":
// it must be a plain lowercase relative path such as docs/replies.md, with no "..".
func linkTargetProblems(text string) []string {
	var out []string
	for at := strings.Index(text, "]("); at >= 0; {
		rest := text[at+2:]
		end := strings.IndexAny(rest, ") \t\n")
		switch {
		case end < 0 || rest[end] != ')':
			out = append(out, rest[:min(len(rest), max(end, 0)+12)])
		case !relativeTarget.MatchString(rest[:end]) || slices.Contains(strings.Split(rest[:end], "/"), ".."):
			out = append(out, rest[:end])
		}
		next := strings.Index(rest, "](")
		if next < 0 {
			break
		}
		at += 2 + next
	}
	return out
}

// urlTokens returns every whitespace-separated token that looks like a URL anywhere in it: //, www., a dotted
// host followed by / ? # or :, a word followed by a colon and more than closing markup (https:, mailto:,
// tel:, javascript:'x'), or a colon inside <...>. The starter holds no URLs, so each one is a problem. Only a
// task tag such as id:<slug> is not a URL. A known scheme with nothing after its colon, such as https:, is a URL.
func urlTokens(text string) []string {
	var out []string
	for _, token := range strings.Fields(text) {
		if taskTag.MatchString(token) {
			continue
		}
		bare := strings.ToLower(strings.Trim(token, "([<\"'`*_~)]>.,;!?"))
		if slices.ContainsFunc(urlShapes, func(re *regexp.Regexp) bool { return re.MatchString(token) }) || slices.Contains(uriSchemes, strings.TrimSuffix(bare, ":")) && strings.HasSuffix(bare, ":") {
			out = append(out, token)
		}
	}
	return out
}

// uriSchemes are schemes that make a token a URL even with nothing after the colon, as in <https:>.
var uriSchemes = strings.Fields("about blob chrome data file ftp ftps git http https irc javascript mailto news sftp sms ssh tel telnet vbscript ws wss")

// starterNames are the only dotted names the starter may hold: its own files and the files it names. Any other
// dotted name could be a hostname, so it fails.
var starterNames = strings.Fields(`AGENTS.md CHANGELOG.md MANIFEST.tsv README.md catalog.toml gap.toml todo.txt done.txt
template-privacy.sh codegraph.md comments.md dry.md language-and-stack.md naming.md plans.md pr-bodies.md replies.md
review.md tasks-todo-txt.md vcs.md codegraph-blast.md todo-txt.md vcs-project-wins.md human.md words.txt`)

// starterName reports whether a dotted name is a starter file name, alone or with .example.
func starterName(name string) bool {
	return slices.Contains(starterNames, strings.TrimSuffix(name, ".example"))
}

func isAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isDigits(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}

var dottedToken = regexp.MustCompile(`[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)+`)

var dottedNumber = regexp.MustCompile(`[0-9]\.[0-9]`)

func nextColon(s string, k int) int {
	if i := strings.IndexByte(s[k+1:], ':'); i >= 0 {
		return k + 1 + i
	}
	return -1
}

func nextSlash(s string, k int) int {
	if i := strings.IndexByte(s[k+1:], '/'); i >= 0 {
		return k + 1 + i
	}
	return -1
}

// relativeSlash reports whether the slash at k separates parts of a relative path: it follows a letter or
// digit, or a _ - or . that itself follows one, a ./ that starts a relative name, a <placeholder>, the ~ of ~/.config/gap, or the starter's own $(git rev-parse --git-common-dir).
// Any other slash would start an absolute path, which the starter never holds.
func relativeSlash(s string, k int) bool {
	if k == 0 {
		return false
	}
	switch c := s[k-1]; {
	case c == '.' && (k < 2 || s[k-2] == ' ' || s[k-2] == '`') && k+1 < len(s) && isAlnum(s[k+1]):
		return true
	case c == '_' || c == '-' || c == '.':
		return k >= 2 && isAlnum(s[k-2])
	case isAlnum(c):
		return true
	case c == '~':
		return strings.HasPrefix(s[k-1:], "~/.config/gap")
	case c == '>':
		return placeholderEnd.MatchString(s[:k])
	case c == ')':
		return strings.HasSuffix(s[:k], "`$(git rev-parse --git-common-dir)") && strings.HasPrefix(s[k:], "/info/exclude")
	}
	return false
}

// plainPath is a run of plain /name segments with an optional closing slash and closing punctuation.
var plainPath = regexp.MustCompile(`^(/[A-Za-z0-9][A-Za-z0-9._-]*)*/?[.,:]?$`)

var placeholderEnd = regexp.MustCompile("(<[a-z]+(?:[- ][a-z]+)*>|`\\$\\(git rev-parse --git-common-dir\\))$")

var homeVar = regexp.MustCompile(`\$\{?(HOME|USER|USERPROFILE|LOGNAME)\b`)

func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

var (
	tildeAt = regexp.MustCompile(`~`)
	atSign  = regexp.MustCompile(`@`)
)

var (
	emailPattern   = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+`)
	hostPattern    = regexp.MustCompile(`(?i)\b((?:[a-z0-9-]+\.)+[a-z]{2,24})\b`)
	ipv4Pattern    = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)
	ipv6Token      = regexp.MustCompile(`[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*`)
	secretPattern  = regexp.MustCompile(`(?i)\b[a-z_-]*(key|token|secret|password|passwd|credential)s?[a-z0-9_-]*["']*\s*[:=][\s\["']*([^\s"']+)`)
	accountPattern = regexp.MustCompile(`(?i)\b[a-z_-]*(user|username|account|owner|handle|login|host|hostname|server|machine|domain|email|mail|home)s?[a-z0-9_-]*["']*\s*[:=][\s\["']*([A-Za-z0-9_.-]+)`)
	accountWord    = regexp.MustCompile(`(?i)\b[a-z0-9]+[_.](account|user|username|handle|login)\b|\b(account|user|username|handle|login)[_.][a-z0-9]+\b`)
	absPath        = regexp.MustCompile(`(^|[^A-Za-z0-9.~/-])(/[A-Za-z0-9._-]+(?:/[^\s)"'` + "`" + `\]]*)?|~/[^\s)"'` + "`" + `\]]+|[A-Za-z]:\\[^\s)"'` + "`" + `\]]*)`)
	tokenSplit     = regexp.MustCompile(`[^A-Za-z0-9+=_-]+`)
	placeholder    = regexp.MustCompile(`^<[^<>]+>$`)
	hexRun         = regexp.MustCompile(`(?i)\b[0-9a-f]{32,}\b`)
)

func entropy(s string) float64 {
	counts := map[rune]float64{}
	for _, r := range s {
		counts[r]++
	}
	n := float64(len([]rune(s)))
	e := 0.0
	for _, c := range counts {
		p := c / n
		e -= p * math.Log2(p)
	}
	return e
}

// Scan returns one problem per finding in text. Every word must be in words.txt. The starter is plain printable ASCII with no URL, no raw HTML,
// no Markdown reference definition and no encoding a renderer would decode, and it holds no private value:
// email, hostname, IP address, absolute or home path, secret assignment, account or handle, long
// high-entropy string, or long hex string. Placeholders such as <owner> stand in for values.
func Scan(name, text string) []string {
	var out []string
	add := func(kind, match string) { out = append(out, fmt.Sprintf("%s: %s %q", name, kind, match)) }
	for _, w := range wordToken.FindAllString(text, -1) {
		if isDigits(w) && len(w) > 1 {
			add("number of more than one digit (an address or identifier?)", w)
		} else if !isDigits(w) && !slices.Contains(vocabulary, strings.ToLower(w)) {
			add("word not in internal/templatecheck/words.txt", w)
		}
	}
	if isMarkdownName(name) && strings.Contains(text, "``") {
		add("double backtick (only single-backtick code spans)", "``")
	}
	if !strings.HasPrefix(name, "history path") && name != "history templates entry" {
		for _, p := range structureProblems(name, text) {
			add("structure the starter does not use", p)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if isMarkdownName(name) && strings.Count(line, "`")%2 == 1 {
			add("line with an odd number of backticks (a code span must close on its line)", line[:min(len(line), 24)])
		}
	}
	for _, h := range homeVar.FindAllString(text, -1) {
		add("home variable (a home path?)", h)
	}
	if i := strings.IndexFunc(text, func(r rune) bool { return r != '\t' && r != '\n' && (r < ' ' || r > '~') }); i >= 0 {
		add("byte outside printable ASCII", text[i:min(i+8, len(text))])
	}
	for _, p := range placeholderProblems(name, text) {
		add("angle bracket that is not a <placeholder> in an allowed place (no raw HTML)", p)
	}
	for _, p := range linkTargetProblems(text) {
		add("Markdown link target that is not a plain relative path", p)
	}
	for _, d := range referenceDefinition.FindAllString(text, -1) {
		add("]: (no Markdown reference definitions)", d)
	}
	for _, e := range encodingPattern.FindAllString(text, -1) {
		add("encoding a renderer would decode (no HTML entity, backslash or %XX code)", e)
	}
	for i := strings.IndexByte(text, ':'); i >= 0; i = nextColon(text, i) {
		if rest := strings.TrimLeft(text[i+1:], "`\"')]*.,;"); rest != "" && !strings.ContainsRune(" \t\n", rune(rest[0])) && placeholderTag.FindString(text[i+1:]) == "" {
			add("colon followed by more than closing markup and a space, or a <placeholder> (a URL scheme?)", text[max(0, i-8):min(len(text), i+8)])
		}
	}
	for _, u := range urlTokens(text) {
		add("URL (the starter holds no URLs)", u)
	}
	for _, e := range emailPattern.FindAllString(text, -1) {
		add("email address", e)
	}
	rest := emailPattern.ReplaceAllString(text, " ")
	for _, h := range dottedToken.FindAllString(rest, -1) {
		if !starterName(h) {
			add("dotted name that is not one of the starter's file names (a hostname?)", h)
		}
	}
	for _, i := range tildeAt.FindAllStringIndex(rest, -1) {
		if tail := rest[i[0]:]; !strings.HasPrefix(tail, "~/.config/gap") || strings.Contains(strings.Fields(tail)[0], "..") {
			add("~ other than ~/.config/gap (a home path?)", rest[i[0]:min(i[0]+16, len(rest))])
		}
	}
	for _, i := range atSign.FindAllStringIndex(text, -1) {
		end := i[0] + len("@waiting")
		if !strings.HasPrefix(text[i[0]:], "@waiting") || i[0] > 0 && !strings.ContainsRune(" \t\n(`", rune(text[i[0]-1])) || end < len(text) && (isWordByte(text[end]) || text[end] == '-' || text[end] == '.' && end+1 < len(text) && isWordByte(text[end+1])) {
			add("@ other than the todo.txt tag @waiting (an email or handle?)", text[max(0, i[0]-8):min(i[0]+16, len(text))])
		}
	}
	for _, ip := range ipv4Pattern.FindAllString(rest, -1) {
		add("IP address", ip)
	}
	for _, d := range dottedNumber.FindAllString(rest, -1) {
		add("dotted number (a short IP address?)", d)
	}
	for _, tok := range ipv6Token.FindAllString(rest, -1) {
		if trimmed := strings.Trim(tok, "."); strings.Count(trimmed, ":") >= 2 && (net.ParseIP(trimmed) != nil || net.ParseIP(strings.TrimSuffix(trimmed, ":")) != nil) {
			add("IP address", tok)
		}
	}
	for k := strings.IndexByte(rest, '/'); k >= 0; k = nextSlash(rest, k) {
		if !relativeSlash(rest, k) {
			add("slash that starts an absolute path", rest[max(0, k-8):min(len(rest), k+16)])
		}
	}
	for _, p := range absPath.FindAllStringSubmatchIndex(rest, -1) {
		path, before := rest[p[4]:p[5]], rest[:p[4]]
		var ok bool
		switch {
		case strings.HasSuffix(before, "`$(git rev-parse --git-common-dir)"):
			ok = path == "/info/exclude"
		case placeholderEnd.MatchString(before):
			ok = plainPath.MatchString(path)
		default:
			ok = path == "~/.config/gap" || strings.HasPrefix(path, "~/.config/gap/") && plainPath.MatchString(strings.TrimPrefix(path, "~/.config/gap"))
		}
		if !ok || strings.Contains(path, "..") {
			add("absolute or home path", path)
		}
	}

	for _, s := range secretPattern.FindAllStringSubmatch(rest, -1) {
		if !placeholder.MatchString(strings.TrimRight(s[2], ",.;")) {
			add("secret assignment", s[0])
		}
	}
	for _, a := range accountPattern.FindAllStringSubmatch(rest, -1) {
		if !placeholder.MatchString(a[2]) {
			add("account", a[2])
		}
	}
	for _, a := range accountWord.FindAllString(rest, -1) {
		add("account", a)
	}
	for _, tok := range tokenSplit.Split(rest, -1) {
		if len(tok) >= 20 && entropy(tok) > 3.5 {
			add("high-entropy string", tok)
		}
	}
	for _, h := range hexRun.FindAllString(rest, -1) {
		add("long hex string", h)
	}
	return out
}
