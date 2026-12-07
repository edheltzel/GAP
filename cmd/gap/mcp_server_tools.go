package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newGapMCPServer(s *gapMCPService) (*mcp.Server, error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "gap", Version: displayVersion()}, &mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}, SupportedProtocolVersions: []string{gapMCPProtocol}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "initialize" || req.GetParams() == nil || req.GetParams().GetMeta()[mcp.MetaKeyProtocolVersion] != gapMCPProtocol {
				return nil, &jsonrpc.Error{Code: mcp.CodeUnsupportedProtocolVersion, Message: "Only MCP 2026-07-28 is supported."}
			}
			switch method {
			case "server/discover", "tools/list", "tools/call", "ping":
				return next(ctx, method, req)
			default:
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "Method not available."}
			}
		}
	})
	for _, name := range s.toolNames() {
		kind := strings.TrimPrefix(name, "gap_")
		in, out, err := gapToolSchemas(kind)
		if err != nil {
			return nil, err
		}
		mutation := s.tools[name]
		open := mutation || kind == "search"
		tool := &mcp.Tool{Name: name, Description: gapToolHelp[kind], InputSchema: in.Schema(), OutputSchema: out.Schema(), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: !mutation, IdempotentHint: !mutation, DestructiveHint: &mutation, OpenWorldHint: &open}}
		server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.dispatch(ctx, name, req.Params.Arguments, in, out)
		})
	}
	return server, nil
}

var gapToolHelp = map[string]string{"dashboard": "Summarize this operator-selected GAP project.", "describe": "Describe GAP commands without invoking them.", "status": "Check the fixed project's package and harness state.", "list": "List registered packages.", "search": "Search the package catalog.", "source": "Return the canonical GAP source checkout.", "doctor": "Check explicitly selected packages. Package hooks never run.", "manage": "Sync, update, add or restore explicit packages with a durable receipt. Package hooks never run."}

func (s *gapMCPService) dispatch(parent context.Context, name string, raw json.RawMessage, in, out *jsonschema.Resolved) (*mcp.CallToolResult, error) {
	invalid := &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Arguments do not match the tool schema."}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if len(raw) > gapMCPBodyLimit {
		return nil, invalid
	}
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil || args == nil || in.Validate(args) != nil {
		return nil, invalid
	}
	id := rand.Text()
	mut := s.tools[name]
	r := gapMutationReceipt{State: "none", Completed: []string{}, Remaining: []string{}}
	if mut {
		r.State = "not_started"
		id, _ = args["request_id"].(string)
	}
	var data any
	kind := strings.TrimPrefix(name, "gap_")
	ctx, done, err := s.admit(parent, name)
	if err == nil {
		defer done()
		a := gapReadApp{Project: s.project}
		if !mut {
			command, _ := args["command"].(string)
			query, _ := args["query"].(string)
			data, err = a.read(ctx, kind, command, query)
		} else {
			var manage gapManageInput
			if json.Unmarshal(raw, &manage) != nil {
				return nil, invalid
			}
			var ids []string
			if v, ok := args["package_ids"]; ok {
				b, _ := json.Marshal(v)
				if json.Unmarshal(b, &ids) != nil {
					return nil, invalid
				}
			}
			operation := kind
			if kind == "manage" {
				operation = manage.Operation
			}
			req := gapMutationRequest{Home: s.project.Home, Source: s.project.Source, Project: s.project.Root, Profile: s.project.Profile, Operation: operation, ID: id, Confirm: manage.Confirm, Allowed: s.options.AllowMutations, Hooks: manage.RunHooks, Args: args}
			r = executeGapMutation(ctx, req, func(ctx context.Context) (gapMutationPlan, error) {
				if kind == "doctor" {
					return a.doctor(ctx, ids, s.options.AllowHooks, manage.RunHooks)
				}
				return a.manage(ctx, manage, s.options.AllowHooks)
			})
			if r.State == "unknown" && !r.lookup {
				s.uncertain.Store(true)
			}
			if r.Code == "" {
				err = json.Unmarshal(r.Data, &data)
			}
		}
	}
	if err != nil {
		r.Code = mutateErrorCode(err)
		var reported *axiError
		if errors.As(err, &reported) {
			r.Message = reported.Message
		}
		r.RetrySafe = !r.Mutated
	}
	return gapToolResult(name, id, data, r, out)
}

func gapToolResult(name, id string, data any, r gapMutationReceipt, schema *jsonschema.Resolved) (*mcp.CallToolResult, error) {
	encode := func() (map[string]any, bool) {
		ok := r.Code == ""
		body := gapFields{"request_id": id, "ok": ok, "operation": name, "data": data, "mutated": r.Mutated, "mutation_state": r.State, "completed_steps": r.Completed, "remaining_steps": r.Remaining}
		if !ok {
			msg := "The operation did not complete."
			if r.Message != "" {
				msg = r.Message
			}
			body["data"] = nil
			body["error"] = gapFields{"code": r.Code, "message": msg, "retry_safe": r.RetrySafe, "manual_review_required": r.Manual}
		}
		b, e := json.Marshal(body)
		if e != nil || len(b) > 2<<20 {
			return nil, false
		}
		var flat map[string]any
		if json.Unmarshal(b, &flat) != nil || schema.Validate(flat) != nil {
			return nil, false
		}
		return flat, true
	}
	flat, valid := encode()
	if !valid {
		r.Code = codeIncomplete
		r.Message = "Result exceeds the tool schema or output limit."
		r.RetrySafe = false
		flat, valid = encode()
		if !valid {
			return nil, errors.New("cannot encode bounded tool result")
		}
	}
	return &mcp.CallToolResult{StructuredContent: flat, IsError: r.Code != "", Content: []mcp.Content{&mcp.TextContent{Text: name + ": " + r.State}}}, nil
}
