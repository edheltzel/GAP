package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
)

type schemaMap = map[string]any

func text(max int) schemaMap    { return schemaMap{"type": "string", "maxLength": max} }
func named(max int) schemaMap   { s := text(max); s["minLength"] = 1; return s }
func integer(max int) schemaMap { return schemaMap{"type": "integer", "minimum": 0, "maximum": max} }
func array(max int, items any) schemaMap {
	return schemaMap{"type": "array", "maxItems": max, "items": items}
}
func reference(key string) schemaMap    { return schemaMap{"$ref": "#/$defs/" + key} }
func literal(v any) schemaMap           { return schemaMap{"const": v} }
func enumeration(v ...string) schemaMap { return schemaMap{"enum": v} }
func boolean() schemaMap                { return schemaMap{"type": "boolean"} }
func object(keys ...any) schemaMap {
	p := schemaMap{}
	required := []string{}
	for i := 0; i < len(keys); i += 2 {
		key := keys[i].(string)
		p[key] = keys[i+1]
		required = append(required, key)
	}
	return schemaMap{"type": "object", "properties": p, "required": required, "additionalProperties": false}
}
func optional(s schemaMap, key string, t any) schemaMap {
	s["properties"].(map[string]any)[key] = t
	return s
}
func with(s schemaMap, key string, v any) schemaMap { r := maps.Clone(s); r[key] = v; return r }

func gapDataDefs() schemaMap {
	id := with(named(64), "pattern", "^[A-Za-z0-9._-]+$")
	short := text(500)
	steps := array(gapMaxSteps, text(200))
	code := with(text(64), "pattern", "^[A-Z][A-Z0-9_]*$")
	issue := optional(object("code", code, "message", text(2000), "retry_safe", boolean(), "manual_review_required", boolean()), "hint", text(2000))
	h := optional(object("name", named(64), "state", named(64)), "path", reference("path"))
	pkg := object("id", named(64), "source", text(4096), "scope", text(64), "repo", text(512), "ref", text(256), "commit", text(128), "hooks", integer(1000), "held", boolean(), "disabled", boolean(), "store", enumeration(storeUnpinned, storeMissing, storeChanged, storeOK), "config", text(4096), "overrides", array(16, text(4096)))
	pkgs := array(1000, reference("package"))
	harnesses := array(100, reference("harness"))
	counts := object("configured", integer(10000), "installed", integer(10000), "drifted", integer(10000), "disabled", integer(10000))
	flag := optional(object("name", text(128), "type", text(64), "required", boolean()), "default", text(512))
	detail := object("name", text(128), "purpose", text(1000), "usage", text(1000), "flags", array(128, flag), "arguments", array(32, text(256)), "examples", array(32, text(1000)), "safety", object("read_only", boolean(), "mutating", boolean(), "network", boolean(), "hooks", boolean()))
	doctorCheck := object("name", text(128), "status", enumeration("ok", "warn", "error", "skipped"), "detail", text(2000))
	doctorHook := object("package_id", text(64), "name", text(128), "status", enumeration("ok", "error", "skipped"), "output", array(200, text(1000)))
	return schemaMap{"request_id": id, "path": named(4096), "short_text": short, "steps": steps, "error": issue, "next_steps": array(20, object("action", text(200), "why", text(500))), "harness": h, "package": pkg,
		"dashboard": object("version", text(64), "source", reference("path"), "project", reference("path"), "harnesses", harnesses, "package_counts", counts, "commands", array(256, object("name", text(128), "summary", text(500), "read_only", boolean())), "unknown", array(100, reference("short_text"))),
		"describe":  object("commands", array(256, object("name", text(128), "purpose", text(500), "read_only", boolean())), "command", schemaMap{"oneOf": []any{schemaMap{"type": "null"}, detail}}, "global_flags", array(64, text(256)), "error_codes", array(128, code)),
		"status":    object("profile", text(64), "packages", pkgs, "drifted_skills", array(5000, object("package_id", text(64), "name", text(128), "state", text(64))), "harnesses", harnesses, "recall_candidates", integer(100000)), "list": object("packages", pkgs), "search": object("query", text(256), "matches", array(500, object("id", text(64), "description", text(2000), "tags", array(64, text(64)), "add", text(512)))), "source": object("path", reference("path")), "doctor": object("checks", array(1000, doctorCheck), "hooks", array(100, doctorHook)), "manage": object("action", enumeration("sync", "update", "add", "restore"), "affected_packages", with(array(100, text(64)), "uniqueItems", true), "summary", text(2000))}
}

func gapInput(name string) schemaMap {
	s := schemaMap{"type": "object", "additionalProperties": false}
	id := with(with(named(64), "minLength", 16), "pattern", "^[A-Za-z0-9._-]+$")
	pkg := schemaMap{"type": "string", "pattern": "^[a-z0-9][a-z0-9._-]{0,63}$"}
	unique := func(n int, item any) schemaMap { return with(array(n, item), "uniqueItems", true) }
	rb := with(boolean(), "default", false)
	switch name {
	case "describe":
		s["properties"] = schemaMap{"command": with(text(128), "pattern", "^[a-z][a-z0-9-]*( [a-z][a-z0-9-]*)*$")}
	case "search":
		s["properties"] = schemaMap{"query": with(text(256), "default", "")}
	case "doctor":
		s = object("request_id", id, "confirm_mutation", literal(true))
		optional(s, "package_ids", unique(100, pkg))
		optional(s, "run_hooks", rb)
	case "manage":
		variants := []any{}
		for _, op := range []string{"sync", "update", "add", "restore"} {
			v := object("operation", literal(op), "request_id", reference("request_id"))
			delete(v, "type")
			p := v["properties"].(map[string]any)
			r := slices.Clone(v["required"].([]string))
			if op == "sync" {
				p["only"] = with(reference("package_ids"), "minItems", 1)
				r = append(r, "only")
			} else {
				p["package_id"] = reference("package_id")
				r = append(r, "package_id")
			}
			if op == "add" {
				p["skills"] = with(unique(100, text(128)), "minItems", 1)
				p["agents"] = with(unique(32, text(64)), "minItems", 1)
				r = append(r, "skills", "agents")
				p["copy"] = rb
			}
			if op != "restore" {
				p["run_hooks"] = rb
			}
			p["confirm_mutation"] = literal(true)
			v["required"] = append(r, "confirm_mutation")
			variants = append(variants, v)
		}
		return schemaMap{"type": "object", "oneOf": variants, "$defs": schemaMap{"request_id": id, "package_id": pkg, "package_ids": with(unique(100, reference("package_id")), "minItems", 1)}}
	}
	return s
}

func gapToolSchemas(name string) (*jsonschema.Resolved, *jsonschema.Resolved, error) {
	defs := gapDataDefs()
	if defs[name] == nil {
		return nil, nil, fmt.Errorf("unknown tool %s", name)
	}
	read := name != "doctor" && name != "manage"
	mut, state, steps := boolean(), enumeration("not_started", "partial", "unknown", "committed"), reference("steps")
	if read {
		mut, state, steps = literal(false), literal("none"), array(0, text(200))
	}
	branch := func(success bool) schemaMap {
		data := reference(name)
		if !success {
			data = schemaMap{"type": "null"}
		}
		v := object("request_id", reference("request_id"), "ok", literal(success), "operation", literal("gap_"+name), "data", data, "mutated", mut, "mutation_state", state, "completed_steps", steps, "remaining_steps", steps)
		optional(v, "next_steps", reference("next_steps"))
		if !success {
			optional(v, "error", reference("error"))
			v["required"] = append(v["required"].([]string), "error")
		}
		return v
	}
	yes, no := branch(true), branch(false)
	props := maps.Clone(yes["properties"].(map[string]any))
	props["error"] = reference("error")
	props["ok"] = boolean()
	props["data"] = schemaMap{"oneOf": []any{reference(name), schemaMap{"type": "null"}}}
	out := schemaMap{"type": "object", "additionalProperties": false, "properties": props, "oneOf": []any{yes, no}, "$defs": defs}
	resolve := func(v schemaMap) (*jsonschema.Resolved, error) {
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		var s jsonschema.Schema
		if e = json.Unmarshal(raw, &s); e != nil {
			return nil, e
		}
		return s.Resolve(nil)
	}
	in, err := resolve(gapInput(name))
	if err != nil {
		return nil, nil, err
	}
	output, err := resolve(out)
	return in, output, err
}
