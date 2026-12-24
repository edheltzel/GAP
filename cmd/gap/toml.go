package main

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/edheltzel/gap/internal/tomlsubset"
)

func parseTOML(text string) (map[string]any, error) { return tomlsubset.Parse(text) }

func stripComment(line string) string { return tomlsubset.StripComment(line) }

func arrayContinues(s string) bool { return tomlsubset.ArrayContinues(s) }

func splitKey(s string, line int) ([]string, error) { return tomlsubset.SplitKey(s, line) }

func tomlControl(c byte) bool { return tomlsubset.Control(c) }

func writeLockTOML(components map[string]lockEntryM1) string {
	ids := make([]string, 0, len(components))
	for id := range components {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	b.WriteString("schema = \"2\"\n")
	for _, id := range ids {
		e := components[id]
		b.WriteString("\n[components.")
		b.WriteString(tomlKey(id))
		b.WriteString("]\n")
		b.WriteString("ref = " + tomlString(e.Ref) + "\n")
		b.WriteString("commit = " + strconv.Quote(e.Commit) + "\n")
		b.WriteString("tree = " + strconv.Quote(e.Tree) + "\n")
	}
	return b.String()
}

func tomlKey(id string) string {
	if id == "" {
		return tomlString(id)
	}
	for _, r := range id {
		if r > unicode.MaxASCII || (!unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-') {
			return tomlString(id)
		}
	}
	r, _ := utf8.DecodeRuneInString(id)
	if !unicode.IsLetter(r) && r != '_' {
		return tomlString(id)
	}
	return id
}
