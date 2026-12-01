package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPServerSDKDiscoveryAndCalls(t *testing.T) {
	a, _ := mcpReadFixture(t)
	for _, mutate := range []bool{false, true} {
		s, e := newGapMCPService(a.Project, gapMCPServerOptions{AllowMutations: mutate})
		if e != nil {
			t.Fatal(e)
		}
		server, e := newGapMCPServer(s)
		if e != nil {
			t.Fatal(e)
		}
		l, r := mcp.NewInMemoryTransports()
		ss, e := server.Connect(t.Context(), l, nil)
		if e != nil {
			t.Fatal(e)
		}
		cl := mcp.NewClient(&mcp.Implementation{Name: "proof", Version: "1"}, nil)
		cs, e := cl.Connect(t.Context(), r, nil)
		if e != nil {
			t.Fatal(e)
		}
		dis, e := cs.Discover(t.Context(), nil)
		if e != nil {
			t.Fatal(e)
		}
		raw, _ := json.Marshal(dis.Capabilities)
		var caps map[string]any
		json.Unmarshal(raw, &caps)
		if len(caps) != 1 || dis.Capabilities.Tools == nil || dis.Capabilities.Tools.ListChanged || !slices.Equal(dis.SupportedVersions, []string{gapMCPProtocol}) {
			t.Fatal(string(raw), dis.SupportedVersions)
		}
		listed, e := cs.ListTools(t.Context(), nil)
		if e != nil {
			t.Fatal(e)
		}
		names := []string{}
		for _, tool := range listed.Tools {
			if tool.InputSchema == nil || tool.OutputSchema == nil {
				t.Fatal(tool.Name)
			}
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, s.toolNames()) {
			t.Fatal(names)
		}
		for _, tc := range []struct {
			name   string
			args   gapFields
			domain bool
		}{{"gap_source", gapFields{}, false}, {"gap_describe", gapFields{"command": "not-a-command"}, true}, {"gap_status", gapFields{}, false}} {
			result, e := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
			if e != nil || result.IsError != tc.domain || result.StructuredContent == nil {
				t.Fatal(tc, e, result)
			}
			_, schema, _ := gapToolSchemas(tc.name[4:])
			wire, e := json.Marshal(result.StructuredContent)
			if e != nil {
				t.Fatal(e)
			}
			var decoded any
			if e = json.Unmarshal(wire, &decoded); e != nil {
				t.Fatal(e)
			}
			if err := schema.Validate(decoded); err != nil {
				t.Fatal(tc.name, err, string(wire))
			}
		}
		if _, e := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "gap_source", Arguments: gapFields{"cwd": "/"}}); e == nil {
			t.Fatal("unknown argument succeeded")
		}
		if mutate {
			result, e := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "gap_doctor", Arguments: gapFields{"request_id": "fixture-1234567890", "confirm_mutation": true}})
			if e != nil || result.IsError {
				t.Fatal(e, result)
			}
		}
		cs.Close()
		ss.Close()
	}
}
