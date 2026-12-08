package find

import (
	"math"
	"strings"
	"unicode/utf8"
)

const IndexFormat = 1

const (
	minTokens = 60
	maxTokens = 500
)

type Chunk struct {
	Pkg, Skill, Path, Heading, Description, Text string
	Stale                                        bool
}

func (c Chunk) Doc() string {
	parts := make([]string, 0, 4)
	for _, s := range []string{c.Skill, c.Description, c.Heading, c.Text} {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

type section struct {
	heading string
	text    string
	paras   []string
	split   bool
}

func Chunks(pkg, skill, relPath, description, body string) []Chunk {
	var pieces []section
	for _, s := range sections(body) {
		pieces = append(pieces, s.pieces()...)
	}
	var out []Chunk
	for _, piece := range mergeSmall(pieces) {
		out = append(out, Chunk{Pkg: pkg, Skill: skill, Path: relPath, Heading: piece.heading, Description: description, Text: piece.text})
	}
	if len(out) == 0 {
		out = append(out, Chunk{Pkg: pkg, Skill: skill, Path: relPath, Description: description})
	}
	return out
}

func (s section) pieces() []section {
	if s.text == "" {
		if s.heading == "" {
			return nil
		}
		parts := splitWords(s.heading, maxWords())
		out := make([]section, len(parts))
		for i, part := range parts {
			out[i] = section{heading: part, split: len(parts) > 1}
		}
		return out
	}
	words := strings.Fields(s.heading)
	var out []section
	for len(words) >= maxWords() {
		n := min(maxWords(), len(words)-1)
		out = append(out, section{heading: strings.Join(words[:n], " "), split: true})
		words = words[n:]
	}
	if len(out) == 0 {
		return splitSection(s.heading, s.paras)
	}
	for _, piece := range splitSection(strings.Join(words, " "), s.paras) {
		piece.split = true
		out = append(out, piece)
	}
	return out
}

func tokens(s string) int {
	return int(math.Ceil(float64(len(strings.Fields(s))) / 0.75))
}

func maxWords() int {
	return int(math.Floor(maxTokens * 0.75))
}

func sectionTokens(s section) int {
	return tokens(s.heading) + tokens(s.text)
}

func joinChunk(heading, text string) string {
	if heading == "" {
		return text
	}
	if text == "" {
		return heading
	}
	return heading + "\n" + text
}

type listItem struct {
	column int
	empty  bool
}

type lineState struct {
	fence  fence
	html   htmlBlock
	items  []listItem
	para   bool
	quotes int
	opened bool
}

func (st *lineState) column() int {
	if len(st.items) == 0 {
		return 0
	}
	return st.items[len(st.items)-1].column
}

func (st *lineState) lazy(line string) bool {
	if !st.para {
		return false
	}
	n := len(st.items)
	for n > 0 && !continues(line, st.items[n-1].column) {
		n--
	}
	if n == len(st.items) {
		return false
	}
	base := 0
	if n > 0 {
		base = st.items[n-1].column
	}
	content, ok := afterColumn(line, base)
	if !ok {
		return false
	}
	if open, _, _, _ := listOpen(content, 0); open {
		return false
	}
	if openFence(content, false, 0).open() {
		return false
	}
	if _, ok := atxHeading(content); ok {
		return false
	}
	width, rest := measure(content)
	return width > 3 || !(thematicBreak(rest) || strings.HasPrefix(rest, ">") || htmlBlockEnd(rest) != "")
}

var htmlBlockTags = strings.Fields("address article aside base basefont blockquote body caption center col colgroup dd details dialog dir div dl dt fieldset figcaption figure footer form frame frameset h1 h2 h3 h4 h5 h6 head header hr html iframe legend li link main menu menuitem nav noframes ol optgroup option p param search section summary table tbody td tfoot th thead title tr track ul")

const (
	htmlBlank = "\n"
	htmlRaw   = "</"
)

var htmlRawTags = [...]string{"script", "pre", "style", "textarea"}

type htmlBlock struct {
	end            string
	column, quotes int
}

func (b htmlBlock) contains(line string) bool {
	if blankLine(line) {
		return b.end != htmlBlank && b.quotes == 0
	}
	if b.column > 0 && !continues(line, b.column) {
		return false
	}
	if b.quotes == 0 {
		return true
	}
	content, _ := afterColumn(line, b.column)
	width, rest := measure(content)
	depth, _, inner := quoteStrip(rest, b.column+width, width)
	return width <= 3 && depth >= b.quotes && !(b.end == htmlBlank && depth == b.quotes && inner == "")
}

func (b htmlBlock) closes(line string) bool {
	switch b.end {
	case htmlBlank:
		return false
	case htmlRaw:
		line = strings.ToLower(line)
		for _, tag := range htmlRawTags {
			if strings.Contains(line, "</"+tag+">") {
				return true
			}
		}
		return false
	default:
		return strings.Contains(line, b.end)
	}
}

func htmlBlockEnd(s string) string {
	if !strings.HasPrefix(s, "<") {
		return ""
	}
	switch {
	case strings.HasPrefix(s, "<!--"):
		return "-->"
	case strings.HasPrefix(s, "<?"):
		return "?>"
	case strings.HasPrefix(s, "<![CDATA["):
		return "]]>"
	}
	rest := strings.ToLower(s[1:])
	if len(rest) > 1 && rest[0] == '!' && rest[1] >= 'a' && rest[1] <= 'z' {
		return ">"
	}
	ends := func(name, tail string, close bool) bool {
		if !strings.HasPrefix(tail, name) {
			return false
		}
		after := tail[len(name):]
		return after == "" || after[0] == ' ' || after[0] == '\t' || after[0] == '>' || (close && strings.HasPrefix(after, "/>"))
	}
	for _, name := range htmlRawTags {
		if ends(name, rest, false) {
			return htmlRaw
		}
	}
	tail := strings.TrimPrefix(rest, "/")
	for _, name := range htmlBlockTags {
		if ends(name, tail, true) {
			return htmlBlank
		}
	}
	return ""
}

func (st *lineState) next(line string) (inBlock bool, heading string, isHeading bool) {
	st.opened = false
	if st.fence.open() && st.fence.item && !blankLine(line) && !continues(line, st.fence.column) {
		st.fence = fence{}
	}
	if st.fence.open() {
		if closes(line, st.fence) {
			st.fence = fence{}
		}
		return true, "", false
	}
	if st.html.end != "" {
		if st.html.contains(line) {
			if st.html.closes(line) {
				st.html = htmlBlock{}
			}
			return true, "", false
		}
		st.html = htmlBlock{}
	}
	blank := blankLine(line)
	if !blank && st.lazy(line) {
		return false, "", false
	}
	popped := false
	for !blank && len(st.items) > 0 && !continues(line, st.column()) {
		st.items, popped = st.items[:len(st.items)-1], true
	}
	opened, empty := false, false
	breaks := newBreakTail(line)
	content, _ := afterColumn(line, st.column())
	if open, column, e, interrupts, rest := itemStart(content, st.column(), breaks); open && (popped || !st.para || interrupts) {
		for open {
			st.items = append(st.items, listItem{column: column, empty: e})
			opened, empty = true, e
			open, column, e, _, rest = itemStart(rest, column, breaks)
		}
	} else if n := len(st.items); n > 0 && blank && st.items[n-1].empty {
		st.items = st.items[:n-1]
	} else if n := len(st.items); n > 0 && !blank {
		st.items[n-1].empty = false
	}
	para := st.para && !opened && !popped
	st.para = false
	if found := openFence(line, len(st.items) > 0, st.column()); found.open() {
		st.fence, st.opened = found, true
		return true, "", false
	}
	if h, ok := atxHeading(line); ok {
		return false, h, true
	}
	if content, ok := afterColumn(line, st.column()); ok && !blank && !(opened && empty) {
		width, rest := measure(content)
		depth, indent, inner := quoteStrip(rest, st.column()+width, width)
		if width <= 3 && indent <= 3 {
			if end := htmlBlockEnd(inner); end != "" {
				st.opened = true
				block := htmlBlock{end: end, column: st.column(), quotes: depth}
				if !block.closes(inner) {
					st.html = block
				}
				return true, "", false
			}
		}
		interrupts := indent <= 3 && inner != "" && thematicBreak(inner)
		switch {
		case width > 3:
			st.para = para
		case depth > 0 && inner == "":
		case para && depth < st.quotes:
			st.para = !interrupts
		case para && depth == st.quotes:
			st.para = indent > 3 || !(interrupts || setextUnderline(inner))
		default:
			st.para = indent <= 3 && inner != "" && !interrupts
			st.quotes = depth
		}
	}
	return false, "", false
}

func sections(body string) []section {
	var out []section
	cur := section{}
	var lines, para []string
	started := false
	endPara := func() {
		if len(para) > 0 {
			cur.paras = append(cur.paras, strings.Join(para, "\n"))
			para = nil
		}
	}
	flush := func() {
		endPara()
		cur.text = strings.TrimSpace(strings.Join(lines, "\n"))
		if n := len(cur.paras); n > 0 {
			cur.paras[0] = strings.TrimSpace(cur.paras[0])
			cur.paras[n-1] = strings.TrimSpace(cur.paras[n-1])
		}
		if started || cur.text != "" {
			out = append(out, cur)
		}
	}
	var st lineState
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		wasBlock := st.fence.open() || st.html.end != ""
		inBlock, heading, isHeading := st.next(line)
		if isHeading {
			flush()
			cur, lines, started = section{heading: heading}, nil, true
			continue
		}
		lines = append(lines, line)
		if !inBlock && blankLine(line) {
			endPara()
			continue
		}
		if (wasBlock && !inBlock) || st.opened {
			endPara()
		}
		para = append(para, line)
		if inBlock && !st.fence.open() && st.html.end == "" {
			endPara()
		}
	}
	flush()
	return out
}

func mergeSmall(in []section) []section {
	var out []section
	var pending *section
	for i, s := range in {
		if pending != nil {
			if merged, ok := merge(*pending, s); ok {
				s = merged
			} else {
				out = append(out, *pending)
			}
			pending = nil
		}
		if i < len(in)-1 && !s.split && sectionTokens(s) < minTokens {
			copy := s
			pending = &copy
			continue
		}
		out = append(out, s)
	}
	if pending != nil {
		out = append(out, *pending)
	}
	if n := len(out); n > 1 && !out[n-1].split && sectionTokens(out[n-1]) < minTokens {
		if merged, ok := merge(out[n-2], out[n-1]); ok {
			out[n-2] = merged
			out = out[:n-1]
		}
	}
	return out
}

func merge(a, b section) (section, bool) {
	if a.split || b.split {
		return section{}, false
	}
	heading := a.heading
	if heading == "" {
		heading = b.heading
	}
	parts := []string{}
	if a.text != "" {
		parts = append(parts, a.text)
	}
	if b.heading != "" && b.heading != heading {
		parts = append(parts, b.heading)
	}
	if b.text != "" {
		parts = append(parts, b.text)
	}
	text := strings.Join(parts, "\n\n")
	if tokens(joinChunk(heading, text)) > maxTokens {
		return section{}, false
	}
	return section{heading: heading, text: text}, true
}

func splitSection(heading string, paras []string) []section {
	var out []section
	var parts []string
	emit := func() {
		if len(parts) == 0 {
			return
		}
		out = append(out, section{heading: heading, text: strings.Join(parts, "\n\n")})
		parts = nil
	}
	for _, p := range paras {
		joined := strings.Join(append(append([]string{}, parts...), p), "\n\n")
		if len(parts) > 0 && tokens(joinChunk(heading, joined)) > maxTokens {
			emit()
		}
		if tokens(joinChunk(heading, p)) > maxTokens {
			emit()
			for _, piece := range splitWords(p, wordsFor(heading)) {
				out = append(out, section{heading: heading, text: piece})
			}
			continue
		}
		parts = append(parts, p)
	}
	emit()
	if len(out) > 1 {
		for i := range out {
			out[i].split = true
		}
	}
	return out
}

func wordsFor(heading string) int {
	n := maxWords() - len(strings.Fields(heading))
	if n < 1 {
		return 1
	}
	return n
}

func splitWords(p string, limit int) []string {
	words := strings.Fields(p)
	if limit < 1 {
		limit = 1
	}
	if limit > maxWords() {
		limit = maxWords()
	}
	var out []string
	for len(words) > 0 {
		n := min(limit, len(words))
		for n > 1 && tokens(strings.Join(words[:n], " ")) > maxTokens {
			n--
		}
		out = append(out, strings.Join(words[:n], " "))
		words = words[n:]
	}
	return out
}

type fence struct {
	char   byte
	size   int
	item   bool
	column int
}

func (f fence) open() bool { return f.size > 0 }

func openFence(line string, item bool, column int) fence {
	if item {
		if content, ok := afterColumn(line, column); ok {
			if f := openFence(content, false, 0); f.open() {
				return fence{char: f.char, size: f.size, item: true, column: column}
			}
		}
	}
	trimmed, ok := indentUpTo3(line)
	if !ok {
		return fence{}
	}
	for _, c := range []byte{'`', '~'} {
		n := fenceRun(trimmed, c)
		if n < 3 || (c == '`' && strings.ContainsRune(trimmed[n:], '`')) {
			continue
		}
		return fence{char: c, size: n}
	}
	return fence{}
}

func closes(line string, f fence) bool {
	if f.item {
		content, ok := afterColumn(line, f.column)
		return ok && closes(content, fence{char: f.char, size: f.size})
	}
	trimmed, ok := indentUpTo3(line)
	return ok && fenceRun(trimmed, f.char) >= f.size && strings.TrimSpace(strings.TrimLeft(trimmed, string(f.char))) == ""
}

func listOpen(line string, base int) (open bool, column int, empty bool, interrupts bool) {
	content, ok := afterColumn(line, base)
	if !ok {
		return false, 0, false, false
	}
	open, column, empty, interrupts, _ = itemStart(content, base, newBreakTail(content))
	return open, column, empty, interrupts
}

type breakTail struct {
	size  int
	char  byte
	start int
	count []int
}

func newBreakTail(line string) breakTail {
	t := breakTail{size: len(line), start: len(line)}
	for t.start > 0 {
		c := line[t.start-1]
		if c == ' ' || c == '\t' {
			t.start--
			continue
		}
		if t.char == 0 && (c == '-' || c == '*' || c == '_') {
			t.char = c
		}
		if t.char == 0 || c != t.char {
			break
		}
		t.start--
	}
	t.count = make([]int, len(line)-t.start+1)
	for i := len(line) - 1; i >= t.start; i-- {
		t.count[i-t.start] = t.count[i-t.start+1]
		if line[i] == t.char {
			t.count[i-t.start]++
		}
	}
	return t
}

func (t breakTail) is(rest string) bool {
	at := t.size - len(rest)
	return rest != "" && at >= t.start && rest[0] == t.char && t.count[at-t.start] >= 3
}

func itemStart(content string, base int, breaks breakTail) (open bool, column int, empty bool, interrupts bool, next string) {
	width, rest := measure(content)
	if width > 3 || rest == "" || breaks.is(rest) {
		return false, 0, false, false, ""
	}
	marker := 0
	first := true
	if rest[0] == '-' || rest[0] == '+' || rest[0] == '*' {
		marker = 1
	} else {
		for marker < len(rest) && marker < 9 && rest[marker] >= '0' && rest[marker] <= '9' {
			marker++
		}
		if marker == 0 || marker >= len(rest) || (rest[marker] != '.' && rest[marker] != ')') {
			return false, 0, false, false, ""
		}
		first = strings.TrimLeft(rest[:marker], "0") == "1"
		marker++
	}
	if marker >= len(rest) {
		return false, 0, false, false, ""
	}
	if rest[marker] != ' ' && rest[marker] != '\t' {
		return false, 0, false, false, ""
	}
	marked := base + width + marker
	column = marked
	pad := marker
	for pad < len(rest) && (rest[pad] == ' ' || rest[pad] == '\t') {
		column += runeWidth(rune(rest[pad]), column)
		pad++
	}
	empty = pad == len(rest)
	next = rest[pad:]
	if empty || column-marked > 4 {
		column = marked + 1
		next = expandIndent(rest[marker:], marked)[1:]
	}
	return true, column, empty, first && !empty, next
}

func thematicBreak(s string) bool {
	c, n := s[0], 0
	if c != '-' && c != '*' && c != '_' {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case c:
			n++
		case ' ', '\t':
		default:
			return false
		}
	}
	return n >= 3
}

func setextUnderline(rest string) bool {
	rest = strings.TrimRight(rest, " \t")
	if rest == "" || (rest[0] != '=' && rest[0] != '-') {
		return false
	}
	return strings.TrimLeft(rest, rest[:1]) == ""
}

func quoteStrip(rest string, column, indent int) (depth, width int, inner string) {
	width = indent
	for strings.HasPrefix(rest, ">") {
		column++
		i, spaces := 1, 0
		for ; i < len(rest) && (rest[i] == ' ' || rest[i] == '\t'); i++ {
			spaces += runeWidth(rune(rest[i]), column+spaces)
		}
		if spaces > 0 {
			spaces, column = spaces-1, column+1
		}
		depth, width, rest = depth+1, spaces, rest[i:]
		if width > 3 {
			return depth, width, rest
		}
		column += width
	}
	return depth, width, rest
}

func blankLine(line string) bool {
	return strings.Trim(line, " \t") == ""
}

func continues(line string, column int) bool {
	if blankLine(line) {
		return false
	}
	width, _ := measure(line)
	return width >= column
}

func afterColumn(line string, column int) (string, bool) {
	if column == 0 {
		return line, true
	}
	width := 0
	for i := 0; i < len(line); {
		r, n := utf8.DecodeRuneInString(line[i:])
		next := width + runeWidth(r, width)
		if next > column {
			if r != '\t' {
				return "", false
			}
			return strings.Repeat(" ", next-column) + expandIndent(line[i+n:], next), true
		}
		i += n
		width = next
		if width == column {
			return expandIndent(line[i:], column), true
		}
	}
	return "", false
}

func expandIndent(s string, column int) string {
	var b strings.Builder
	i := 0
	for ; i < len(s) && (s[i] == ' ' || s[i] == '\t'); i++ {
		w := runeWidth(rune(s[i]), column)
		b.WriteString(strings.Repeat(" ", w))
		column += w
	}
	return b.String() + s[i:]
}

func measure(line string) (int, string) {
	width := 0
	for i, r := range line {
		if r != ' ' && r != '\t' {
			return width, line[i:]
		}
		width += runeWidth(r, width)
	}
	return width, ""
}

func runeWidth(r rune, column int) int {
	if r == '\t' {
		return 4 - column%4
	}
	return 1
}

func fenceRun(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

func indentUpTo3(line string) (string, bool) {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	if n > 3 {
		return "", false
	}
	return line[n:], true
}

func atxHeading(line string) (string, bool) {
	s, ok := indentUpTo3(line)
	if !ok {
		return "", false
	}
	level := fenceRun(s, '#')
	if level < 1 || level > 6 {
		return "", false
	}
	rest := s[level:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	if closing := strings.TrimRight(rest, "#"); closing != rest {
		if closing == "" {
			rest = ""
		} else if c := closing[len(closing)-1]; c == ' ' || c == '\t' {
			rest = strings.TrimSpace(closing)
		}
	}
	return rest, true
}
