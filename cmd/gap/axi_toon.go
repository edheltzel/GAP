package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	toonMaxRows   = 50
	toonMaxOutput = 40
	toonMaxString = 200
)

type toonField struct {
	key string
	val any
}

type toonObject []toonField

func encodeTOON(v any, full bool) (string, error) {
	tree, err := toonTree(v)
	if err != nil {
		return "", err
	}
	obj, ok := tree.(toonObject)
	if !ok {
		return "", fmt.Errorf("toon: top level must be an object")
	}
	if !full {
		obj = truncateTOON(obj)
	}
	var b strings.Builder
	writeTOONObject(&b, obj, 0)
	return b.String(), nil
}

func toonTree(v any) (any, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(&buf)
	dec.UseNumber()
	return readTOONValue(dec)
}

func readTOONValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch delim {
	case '{':
		obj := toonObject{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			val, err := readTOONValue(dec)
			if err != nil {
				return nil, err
			}
			obj = append(obj, toonField{key: key.(string), val: val})
		}
		_, err = dec.Token()
		return obj, err
	default:
		arr := []any{}
		for dec.More() {
			val, err := readTOONValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, val)
		}
		_, err = dec.Token()
		return arr, err
	}
}

type toonCuts struct {
	rows, strings int
	output        string
}

func truncateTOON(obj toonObject) toonObject {
	var cuts toonCuts
	out := make(toonObject, 0, len(obj)+1)
	for _, f := range obj {
		f.val = cuts.tail(f.key, f.val)
		if inner, ok := f.val.(toonObject); ok && f.key == "data" {
			inner = slices.Clone(inner)
			for i := range inner {
				inner[i].val = cuts.tail(inner[i].key, inner[i].val)
			}
			f.val = inner
		}
		f.val = cuts.cut(f.key, f.val)
		out = append(out, f)
	}
	var notes []string
	if cuts.output != "" {
		notes = append(notes, cuts.output)
	}
	if cuts.rows > 0 {
		notes = append(notes, fmt.Sprintf("%d lists keep their first %d rows", cuts.rows, toonMaxRows))
	}
	if cuts.strings > 0 {
		notes = append(notes, fmt.Sprintf("%d values cut to %d characters", cuts.strings, toonMaxString))
	}
	if len(notes) > 0 {
		out = append(out, toonField{key: "truncated", val: strings.Join(notes, "; ") + "; rerun with --full for everything"})
	}
	return out
}

func (c *toonCuts) tail(key string, v any) any {
	lines, ok := v.([]any)
	if !ok || key != "output" || len(lines) <= toonMaxOutput {
		return v
	}
	c.output = fmt.Sprintf("output keeps the last %d of %d lines", toonMaxOutput, len(lines))
	return lines[len(lines)-toonMaxOutput:]
}

func (c *toonCuts) cut(key string, v any) any {
	if key == "retry_cmd" || key == "cmd" {
		return v
	}
	switch t := v.(type) {
	case string:
		if utf8.RuneCountInString(t) > toonMaxString {
			c.strings++
			return string([]rune(t)[:toonMaxString]) + "…"
		}
	case toonObject:
		out := make(toonObject, len(t))
		for i, f := range t {
			out[i] = toonField{key: f.key, val: c.cut(f.key, f.val)}
		}
		return out
	case []any:
		if len(t) > toonMaxRows {
			c.rows++
			t = t[:toonMaxRows]
		}
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = c.cut("", item)
		}
		return out
	}
	return v
}

func writeTOONObject(b *strings.Builder, obj toonObject, depth int) {
	for _, f := range obj {
		writeTOONField(b, f.key, f.val, depth)
	}
}

func writeTOONField(b *strings.Builder, key string, val any, depth int) {
	pad := strings.Repeat("  ", depth)
	k := toonKey(key)
	switch v := val.(type) {
	case toonObject:
		b.WriteString(pad + k + ":\n")
		writeTOONObject(b, v, depth+1)
	case []any:
		writeTOONArray(b, pad+k, v, depth)
	default:
		b.WriteString(pad + k + ": " + toonScalar(v) + "\n")
	}
}

func writeTOONArray(b *strings.Builder, head string, arr []any, depth int) {
	n := strconv.Itoa(len(arr))
	if scalars, ok := toonScalars(arr); ok {
		line := head + "[" + n + "]:"
		if len(scalars) > 0 {
			line += " " + strings.Join(scalars, ",")
		}
		b.WriteString(line + "\n")
		return
	}
	if keys, ok := toonTabular(arr); ok {
		quoted := make([]string, len(keys))
		for i, k := range keys {
			quoted[i] = toonKey(k)
		}
		b.WriteString(head + "[" + n + "]{" + strings.Join(quoted, ",") + "}:\n")
		pad := strings.Repeat("  ", depth+1)
		for _, item := range arr {
			obj := item.(toonObject)
			cells := make([]string, len(obj))
			for i, f := range obj {
				cells[i] = toonScalar(f.val)
			}
			b.WriteString(pad + strings.Join(cells, ",") + "\n")
		}
		return
	}
	b.WriteString(head + "[" + n + "]:\n")
	pad := strings.Repeat("  ", depth+1)
	for _, item := range arr {
		switch v := item.(type) {
		case toonObject:
			if len(v) == 0 {
				b.WriteString(pad + "-\n")
				continue
			}
			var first strings.Builder
			writeTOONField(&first, v[0].key, v[0].val, depth+2)
			b.WriteString(pad + "- " + strings.TrimPrefix(first.String(), pad+"  "))
			for _, f := range v[1:] {
				writeTOONField(b, f.key, f.val, depth+2)
			}
		case []any:
			writeTOONArray(b, pad+"- ", v, depth+1)
		default:
			b.WriteString(pad + "- " + toonScalar(v) + "\n")
		}
	}
}

func toonScalars(arr []any) ([]string, bool) {
	out := make([]string, len(arr))
	for i, item := range arr {
		switch item.(type) {
		case toonObject, []any:
			return nil, false
		}
		out[i] = toonScalar(item)
	}
	return out, true
}

func toonTabular(arr []any) ([]string, bool) {
	var keys []string
	for i, item := range arr {
		obj, ok := item.(toonObject)
		if !ok || len(obj) == 0 {
			return nil, false
		}
		if i == 0 {
			for _, f := range obj {
				keys = append(keys, f.key)
			}
		}
		if len(obj) != len(keys) {
			return nil, false
		}
		for j, f := range obj {
			if f.key != keys[j] {
				return nil, false
			}
			switch f.val.(type) {
			case toonObject, []any:
				return nil, false
			}
		}
	}
	return keys, len(keys) > 0
}

var toonBareKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

func toonKey(key string) string {
	if toonBareKey.MatchString(key) {
		return key
	}
	return toonQuote(key)
}

func toonScalar(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(t)
	case json.Number:
		return t.String()
	case string:
		if toonNeedsQuote(t) {
			return toonQuote(t)
		}
		return t
	}
	return toonQuote(fmt.Sprint(v))
}

func toonNeedsQuote(s string) bool {
	if s == "" || s != strings.TrimSpace(s) || s == "true" || s == "false" || s == "null" || strings.HasPrefix(s, "-") {
		return true
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(",:\"\\[]{}#", r) {
			return true
		}
	}
	return false
}

func toonQuote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}
