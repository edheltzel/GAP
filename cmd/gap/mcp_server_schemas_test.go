package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestMCPServerSchemasMatchReviewedSpec(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b, err := os.ReadFile("../../docs/plans/2026-12-01-gap-mcp-spec.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllSubmatch(b, -1)
	if len(blocks) != 6 {
		t.Fatalf("spec blocks %d", len(blocks))
	}
	schemas := make([]gapFields, len(blocks))
	for i, m := range blocks {
		if err := json.Unmarshal(m[1], &schemas[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dashboard", "describe", "status", "list", "search", "source", "doctor", "manage"} {
		t.Run(name, func(t *testing.T) {
			in, out, err := gapToolSchemas(name)
			if err != nil {
				t.Fatal(err)
			}
			expected := gapFields{"type": "object", "additionalProperties": false}
			if i, ok := map[string]int{"describe": 2, "search": 3, "doctor": 4, "manage": 5}[name]; ok {
				expected = schemas[i]
			}
			equal := func(a, b any) {
				t.Helper()
				left, _ := json.Marshal(a)
				right, _ := json.Marshal(b)
				var canon any
				if err := json.Unmarshal(left, &canon); err != nil {
					t.Fatal(err)
				}
				left, _ = json.Marshal(canon)
				if string(left) != string(right) {
					t.Fatalf("schema mismatch:\n%s\n%s", left, right)
				}
			}
			equal(in.Schema(), expected)
			var snap gapFields
			raw, _ := json.Marshal(out.Schema())
			json.Unmarshal(raw, &snap)
			defs := snap["$defs"].(map[string]any)
			for _, section := range schemas[:2] {
				for key, val := range section["$defs"].(map[string]any) {
					raw, _ := json.Marshal(val)
					raw = []byte(strings.ReplaceAll(string(raw), "gap://schemas/common.json#", "#"))
					var want any
					json.Unmarshal(raw, &want)
					equal(defs[key], want)
				}
			}
			read := name != "doctor" && name != "manage"
			state := "none"
			if !read {
				state = "not_started"
			}
			r := gapFields{"ok": false, "operation": "gap_" + name, "request_id": "fixture", "mutated": false, "mutation_state": state, "data": nil, "completed_steps": []any{}, "remaining_steps": []any{}, "error": gapFields{"code": "IO_ERROR", "message": "error", "retry_safe": true, "manual_review_required": false}}
			if err := out.Validate(r); err != nil {
				t.Fatal(err)
			}
			r["data"] = gapFields{"secret": "rejected"}
			if err := out.Validate(r); err == nil {
				t.Fatal("open error schema")
			}
			if read {
				r["data"] = nil
				r["mutated"] = true
				if err := out.Validate(r); err == nil {
					t.Fatal("read mutation accepted")
				}
			}
		})
	}
}

func TestMCPServerManageSchema(t *testing.T) {
	in, _, err := gapToolSchemas("manage")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		extra string
		ok    bool
	}{{`,"only":["demo"]`, true}, {``, false}, {`,"only":[]`, false}, {`,"only":["demo"],"profile":"crew"`, false}, {`,"only":["demo"],"skip":["x"]`, false}, {`,"only":["../demo"]`, false}, {`,"only":["a","a"]`, false}} {
		var v any
		json.Unmarshal([]byte(fmt.Sprintf(`{"operation":"sync","request_id":"fixture-1234567890","confirm_mutation":true%s}`, tc.extra)), &v)
		if err := in.Validate(v); (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}
