package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzMCPServerInputBoundaries(f *testing.F) {
	f.Setenv("HOME", f.TempDir())
	for _, v := range []string{"demo", "../outside", "./dir/file", "a\\b", "a;b", "x\x00y", "https://example.invalid/repo", "file:///tmp", "-x", strings.Repeat("界", 260)} {
		f.Add(v)
	}
	manage, _, err := gapToolSchemas("manage")
	if err != nil {
		f.Fatal(err)
	}
	search, _, err := gapToolSchemas("search")
	if err != nil {
		f.Fatal(err)
	}
	describe, _, err := gapToolSchemas("describe")
	if err != nil {
		f.Fatal(err)
	}
	doctor, _, err := gapToolSchemas("doctor")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, v string) {
		if !utf8.ValidString(v) {
			return
		}
		n := utf8.RuneCountInString(v)
		q := gapFields{"query": v}
		if (search.Validate(q) == nil) != (n <= 256) {
			t.Fatalf("query length %d", n)
		}
		if n > 128 && describe.Validate(gapFields{"command": v}) == nil {
			t.Fatal("overlong command")
		}
		for _, op := range []string{"sync", "add", "update", "restore"} {
			r := gapFields{"operation": op, "request_id": "fixture-1234567890", "confirm_mutation": true}
			if op == "sync" {
				r["only"] = []string{v}
			} else {
				r["package_id"] = v
			}
			if op == "add" {
				r["agents"] = []string{"claude"}
				r["skills"] = []string{"demo"}
			}
			first := byte(0)
			if len(v) > 0 {
				first = v[0]
			}
			legal := first >= 'a' && first <= 'z' || first >= '0' && first <= '9'
			legal = legal && len(v) <= 64 && strings.Trim(v, "abcdefghijklmnopqrstuvwxyz0123456789._-") == ""
			if (manage.Validate(r) == nil) != legal {
				t.Fatalf("unexpected package ID validation for %s", op)
			}
			for _, key := range []string{"source", "scope", "profile", "argv", "cwd", "environment", "skip"} {
				r[key] = v
				if manage.Validate(r) == nil {
					t.Fatal("unknown field admitted:", key)
				}
				delete(r, key)
			}
		}
		if doctor.Validate(gapFields{"request_id": v, "confirm_mutation": true}) == nil && !gapRequestID.MatchString(v) {
			t.Fatal("invalid receipt ID")
		}
	})
}

func TestMCPServerBoundedOutput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dst := gapBoundedOutput{Limit: 4096}
	batch := bytes.Repeat([]byte("x"), 4095)
	for i := 0; i < 200; i++ {
		n, err := dst.Write(batch)
		if n != len(batch) || err != nil {
			t.Fatal(n, err)
		}
	}
	if !dst.Truncated || dst.buf.Len() != 4096 {
		t.Fatal("unbounded hook capture")
	}
}
