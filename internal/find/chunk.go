package find

import (
	"math"
	"strings"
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
	head := s.heading
	var heads []section
	if tokens(head) > maxTokens {
		for _, piece := range splitWords(head, maxTokens) {
			heads = append(heads, section{heading: piece, split: true})
		}
		head = heads[len(heads)-1].heading
		heads = heads[:len(heads)-1]
	}
	if s.text == "" {
		if head == "" {
			return nil
		}
		return append(heads, section{heading: head})
	}
	return append(heads, splitSection(head, s.text)...)
}

func tokens(s string) int {
	return int(math.Ceil(float64(len(strings.Fields(s))) / 0.75))
}

func sectionTokens(s section) int {
	if s.heading == "" {
		return tokens(s.text)
	}
	if s.text == "" {
		return tokens(s.heading)
	}
	return tokens(s.heading + "\n" + s.text)
}

func sections(body string) []section {
	var out []section
	cur := section{}
	var lines []string
	started := false
	flush := func() {
		cur.text = strings.TrimSpace(strings.Join(lines, "\n"))
		if started || cur.text != "" {
			out = append(out, cur)
		}
	}
	var f fence
	item, mark := false, ""
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if !f.step(line, item, mark) {
			if open, marker := listItemOpen(line); open {
				item, mark = true, marker
			} else if item && !listItemContinues(line, mark) {
				item, mark = false, ""
			}
			if item {
				if content, ok := itemContent(line, mark); ok && f.step(content, false, "") {
					lines = append(lines, line)
					continue
				}
			}
			if h, ok := atxHeading(line); ok {
				flush()
				cur, lines, started = section{heading: h}, nil, true
				item, mark = false, ""
				continue
			}
		}
		lines = append(lines, line)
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
			pending = &s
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
	if a.split || b.split || sectionTokens(a)+sectionTokens(b) > maxTokens {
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
	return section{heading: heading, text: strings.Join(parts, "\n\n")}, true
}

func splitSection(heading, text string) []section {
	room := maxTokens - tokens(heading)
	if room < 1 {
		room = 1
	}
	paras := splitParagraphs(text, room)
	var out []section
	var parts []string
	cur := 0
	emit := func() {
		if len(parts) == 0 {
			return
		}
		out = append(out, section{heading: heading, text: strings.Join(parts, "\n\n"), split: len(paras) > 1})
		parts = nil
		cur = 0
	}
	for _, p := range paras {
		cost := tokens(p)
		extra := 0
		if len(parts) > 0 {
			extra = tokens("\n\n")
		}
		if len(parts) > 0 && cur+extra+cost > room {
			emit()
		}
		if len(parts) > 0 {
			cur += tokens("\n\n")
		}
		parts = append(parts, p)
		cur += cost
	}
	emit()
	return out
}

func splitParagraphs(text string, limit int) []string {
	if limit < 1 {
		limit = 1
	}
	if text == "" {
		return nil
	}
	var out []string
	for _, p := range paragraphs(text) {
		if tokens(p) > limit {
			out = append(out, splitWords(p, limit)...)
			continue
		}
		out = append(out, p)
	}
	return out
}

func paragraphs(text string) []string {
	var out, cur []string
	var f fence
	item, mark := false, ""
	for _, line := range strings.Split(text, "\n") {
		inFence := f.step(line, item, mark)
		if !inFence {
			if open, marker := listItemOpen(line); open {
				item, mark = true, marker
			} else if item && !listItemContinues(line, mark) {
				item, mark = false, ""
			}
			if item {
				if content, ok := itemContent(line, mark); ok && f.step(content, false, "") {
					inFence = true
				}
			}
		}
		if !inFence && strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				out = append(out, strings.Join(cur, "\n"))
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		out = append(out, strings.Join(cur, "\n"))
	}
	return out
}

func splitWords(p string, limit int) []string {
	words := strings.Fields(p)
	if limit > maxTokens {
		limit = maxTokens
	}
	size := int(math.Floor(float64(limit) * 0.75))
	if size < 1 {
		size = 1
	}
	var out []string
	for len(words) > 0 {
		n := min(size, len(words))
		out = append(out, strings.Join(words[:n], " "))
		words = words[n:]
	}
	return out
}

type fence struct {
	char byte
	size int
	item bool
	mark string
}

func (f *fence) step(line string, item bool, mark string) bool {
	if f.size > 0 && f.item && !listItemContinues(line, f.mark) {
		*f = fence{}
	}
	trimmed, ok := indentUpTo3(line)
	if f.size > 0 {
		if ok && fenceRun(trimmed, f.char) >= f.size && strings.TrimSpace(strings.TrimLeft(trimmed, string(f.char))) == "" {
			*f = fence{}
		}
		return true
	}
	if !ok {
		return false
	}
	for _, c := range []byte{'`', '~'} {
		n := fenceRun(trimmed, c)
		if n < 3 {
			continue
		}
		if c == '`' && strings.ContainsRune(trimmed[n:], '`') {
			return false
		}
		owned := item && listItemContinues(line, mark)
		f.char, f.size, f.item, f.mark = c, n, owned, mark
		return true
	}
	if item {
		if content, ok := itemContent(line, mark); ok {
			return f.step(content, false, "")
		}
	}
	return false
}

func itemContent(line, mark string) (string, bool) {
	if !strings.HasPrefix(line, mark) {
		return "", false
	}
	rest := line[len(mark):]
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	return rest[1:], true
}

func listItemOpen(line string) (bool, string) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	if i > 3 {
		return false, ""
	}
	rest := line[i:]
	if rest == "" {
		return false, ""
	}
	if rest[0] == '-' || rest[0] == '+' || rest[0] == '*' {
		if len(rest) > 1 && (rest[1] == ' ' || rest[1] == '\t') {
			return true, line[:i+1]
		}
		return false, ""
	}
	j := 0
	for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
		j++
	}
	if j == 0 || j > 9 || j+1 >= len(rest) {
		return false, ""
	}
	if (rest[j] == '.' || rest[j] == ')') && (rest[j+1] == ' ' || rest[j+1] == '\t') {
		return true, line[:i+j+1]
	}
	return false, ""
}

func listItemContinues(line, mark string) bool {
	if strings.TrimSpace(line) == "" {
		return true
	}
	width := 0
	for _, r := range line {
		if r == ' ' {
			width++
			continue
		}
		if r == '\t' {
			width += 4 - width%4
			continue
		}
		break
	}
	return width >= len(mark)+1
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
