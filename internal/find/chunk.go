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
}

func Chunks(pkg, skill, relPath, description, body string) []Chunk {
	var out []Chunk
	for _, s := range mergeSmall(sections(body)) {
		pieces := splitLarge(s.text)
		if len(pieces) == 0 && s.heading != "" {
			pieces = []string{""}
		}
		for _, piece := range pieces {
			out = append(out, Chunk{Pkg: pkg, Skill: skill, Path: relPath, Heading: s.heading, Description: description, Text: piece})
		}
	}
	if len(out) == 0 {
		out = append(out, Chunk{Pkg: pkg, Skill: skill, Path: relPath, Description: description})
	}
	return out
}

func tokens(s string) int {
	return int(math.Ceil(float64(len(strings.Fields(s))) / 0.75))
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
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if !f.step(line) {
			if h, ok := atxHeading(line); ok {
				flush()
				cur, lines, started = section{heading: h}, nil, true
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
			s = merge(*pending, s)
			pending = nil
		}
		if i < len(in)-1 && tokens(s.heading+" "+s.text) < minTokens {
			pending = &s
			continue
		}
		out = append(out, s)
	}
	if n := len(out); n > 1 && tokens(out[n-1].heading+" "+out[n-1].text) < minTokens {
		out[n-2] = merge(out[n-2], out[n-1])
		out = out[:n-1]
	}
	return out
}

func merge(a, b section) section {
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
	return section{heading: heading, text: strings.Join(parts, "\n\n")}
}

func splitLarge(text string) []string {
	if text == "" {
		return nil
	}
	if tokens(text) <= maxTokens {
		return []string{text}
	}
	var out, cur []string
	curTokens := 0
	emit := func() {
		if len(cur) > 0 {
			out = append(out, strings.Join(cur, "\n\n"))
			cur, curTokens = nil, 0
		}
	}
	for _, p := range paragraphs(text) {
		t := tokens(p)
		if t > maxTokens {
			emit()
			out = append(out, splitWords(p)...)
			continue
		}
		if curTokens+t > maxTokens {
			emit()
		}
		cur = append(cur, p)
		curTokens += t
	}
	emit()
	return out
}

func paragraphs(text string) []string {
	var out, cur []string
	var f fence
	for _, line := range strings.Split(text, "\n") {
		inFence := f.step(line)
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

func splitWords(p string) []string {
	words := strings.Fields(p)
	size := int(math.Floor(maxTokens * 0.75))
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
}

func (f *fence) step(line string) bool {
	trimmed, ok := indentUpTo3(line)
	if f.size > 0 {
		if ok && fenceRun(trimmed, f.char) >= f.size && strings.TrimSpace(strings.TrimLeft(trimmed, string(f.char))) == "" {
			f.size = 0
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
		f.char, f.size = c, n
		return true
	}
	return false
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
