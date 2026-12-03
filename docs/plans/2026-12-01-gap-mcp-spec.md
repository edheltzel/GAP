# GAP MCP M1 Design and Safety Specification

Date: 2026-12-01
Status: M1 independently passed; the operator approved M2. The M2 amendment below supersedes the original hook execution and wiring gates wherever they appear.
Base reviewed: local `gap-axi` commit `a072f76f`.
Owner task: existing coordinator-managed `id:gap-mcp`.

## M2 amendment: no hook execution

On merged AXI `01413d25`, repository and owner grants authorize sources, not specific hook content. A locked tree proves integrity, not operator approval. M2 therefore executes **no package hooks or installers**, even with both `--allow-hooks` and `run_hooks: true`. Preflight every selected package before any managed write. If the requested operation would run a hook, return `UNTRUSTED_HOOK`, name the package, say `hook approval not available in M2`, and report `not_started`, `mutated: false`, with no partial run. Doctor's no-hook checks may run. Hook-free actions and all six read tools remain available. No API creates or widens trust.

This supersedes the hook opt-in and exact-approval execution cases in the original M1 decision table, schemas' explanatory text, prerequisites, threat controls and verification list. Test denial even with both opt-ins and existing repository or distro trust, with a clean fixture unchanged. Transport wiring requires this tested refusal, not an approval authority. Future work would require a separately reviewed local CLI approval receipt binding the operation, package, verified tree and hook command. Do not implement that authority in M2. The AXI merge otherwise changed output-flag binding and retry formatting only.

## Outcome

Define a future `gap mcp` server for local and remote agents that:

- uses stdio locally and authenticated Streamable HTTP on loopback or a verified tailnet address;
- exposes six read tools by default and exactly two additional guarded mutation tools only after an operator starts the server with mutation permission;
- never accepts arbitrary shell commands, argument vectors, environment variables, working directories, or unrestricted filesystem paths from a client;
- preserves GAP's structured AXI errors, including `mutated`, and adds explicit partial-mutation receipts;
- treats hooks, package content, remote callers, and browser origins as separate trust boundaries;
- cannot enter M2 until this design has an independent review and explicit user approval.

This document authorizes no implementation, dependency change, merge, deployment, or real `gap sync`.

## Scope and non-goals

M1 covers architecture, schemas, transport policy, threats, lifecycle, refactor prerequisites, and verification. M2 would implement the approved design.

Out of scope:

- public Internet listeners, wildcard listeners, public tunnels, or unauthenticated HTTP;
- arbitrary command execution, raw Cobra passthrough, raw `argv`, client-selected `cwd`, or client-supplied environment variables;
- remote approval of hooks, packages, trust records, bind addresses, tokens, or server permissions;
- MCP prompts, resources, sampling, elicitation, roots, or a replacement for the local AXI CLI;
- mutation tools other than the four approved operations `sync`, `update`, `add`, and `restore`;
- `pin`, `remove`, `uninstall`, `self-update`, or `remove-codex-legacy` over MCP;
- M2 implementation before the approval gate at the end of this spec.

## Evidence from the AXI base

The design must not assume a shared typed core that does not exist.

- `cmd/gap/axi.go:72` defines the structured AXI envelope, and `cmd/gap/axi.go:441` onward defines useful package-private result structs for status, list, doctor, check, search, and source.
- Results currently reach the envelope through process-global `axiRun` state and `setResult` at `cmd/gap/axi.go:83` and `cmd/gap/axi.go:242`.
- `runAgent` at `cmd/gap/axi.go:743` swaps `os.Stdin` and `os.Stdout`, uses a temporary capture file, and resets other globals. It is CLI plumbing, not a concurrent server API, and must not be called by MCP handlers.
- `cmd/gap/axi_describe.go:180` can produce live command descriptions, while `cmd/gap/axi_describe.go:208` joins Cobra annotations with a manual safety table.
- The current live AXI schema marks `status`, `list`, `search`, and `source` read-only. It marks `doctor` non-read-only because doctor hooks may run and write. Doctor also updates state ledger data, so the MCP design never labels it read-only even when hook execution is disabled.
- `cmd/gap/mcp.go:13` already implements package-declared MCP server registration into agent harnesses. It is not the future GAP server and its filename, types, tests, and behavior remain owned by registration.
- `cmd/gap/cli.go:177` has no `gap mcp` server command today.

Assumption: M2 starts from the eventual AXI merge containing these capabilities. If AXI changes after `a072f76f`, M2 must re-run the schema and concurrency audit before coding.

## Decisions

| Area | M1 decision |
| --- | --- |
| Protocol | MCP protocol `2026-07-28` only for the first release; reject every legacy or unknown version |
| SDK | Pin module `github.com/modelcontextprotocol/go-sdk` at stable `v1.9.0`; import `github.com/modelcontextprotocol/go-sdk/mcp` |
| Server construction | Set `ServerOptions.Capabilities` explicitly to tools only, with `ToolCapabilities{}` to disable SDK-inferred list-change subscriptions and `SupportedProtocolVersions` to exactly `[]string{"2026-07-28"}`; never rely on SDK defaults |
| Server features | Tools only; tool registration may advertise the tools capability, but `server/discover` must not advertise logging, prompts, resources, sampling, elicitation, or roots |
| Local transport | stdio, read-only by default, protocol output only on stdout, diagnostics only on stderr |
| HTTP transport | Stateless Streamable HTTP at `/mcp`; POST only; GET and DELETE return 405 |
| Bind policy | Loopback by default; verified local tailnet address only when explicitly selected; never wildcard, LAN, public, or hostname bind |
| HTTP authentication | Required 256-bit bearer token on every request, including discovery; never query-string or cookie auth |
| Browser policy | All present `Origin` values require an exact operator allowlist match; no wildcard or `null` origin |
| Tool count | Six default read tools; mutation mode adds `gap_doctor` and `gap_manage`, for eight total |
| Mutation policy | Disabled by default, server-start permission plus per-call confirmation, preflight, lock, idempotency key, and receipt |
| Hooks | Disabled unless server starts with hook permission and the call opts in; only already-trusted hooks may run |
| Project | Fixed by the local operator at server startup; clients cannot select a path or working directory |
| Shell | No shell tool and no user-controlled executable, arguments, environment, or command interpolation |

The official SDK version and license were checked against upstream on 2026-12-01. The latest stable release is `v1.9.0`, published 2026-11-30. Its license file is transitional: Apache-2.0 for new and relicensed code, MIT for older contributions not relicensed, and CC-BY-4.0 for documentation other than specifications. M2 must preserve applicable notices and re-check the latest stable release before adding the dependency.

## Required adapter and refactor work before server wiring

M2 must complete and test these prerequisites before adding transport handlers:

1. **Request-scoped execution.** Replace MCP access to global `axiRun`, `exitCode`, `mutatedMark`, and swapped process stdio with request-scoped state. CLI behavior may remain an adapter, but MCP handlers cannot serialize all work around global process mutation as a workaround.
2. **Typed application methods.** Extract typed, context-aware methods for dashboard, describe, status, list, search, source, doctor, sync, update, add, and restore. Existing AXI structs are starting material, not proof that these methods exist.
3. **Context and project object.** Each method receives `context.Context` and an operator-created project context containing canonical GAP source, home, fixed project root, a fixed profile selected at server startup, and allowed network policy. Client inputs cannot select or replace any part of this context.
4. **Read/write classification.** Preserve live Cobra safety metadata for `gap_describe`, but enforce MCP permissions from a separately tested server policy. Descriptive annotations are not authorization.
5. **Hook preflight.** Add a preflight that identifies every hook or installer before the first write, verifies existing trust state, and either produces an approved execution plan or refuses with no mutation. MCP has no trust-grant operation.
6. **Doctor modes.** Introduce a typed doctor path that can skip hooks. The MCP doctor remains mutation-class because ledger updates and approved hooks can write.
7. **Mutation receipts.** Add step-level mutation reporting and durable idempotency receipts. A single `bool mutated` cannot distinguish not-started, committed, partial, and unknown outcomes.
8. **Mutation locking.** Reuse or extend GAP's process-safe project/config lock so only one mutation can run across CLI, TUI, and MCP. An in-memory mutex alone is insufficient.
9. **Output control.** Return allowlisted typed fields, bounded hook output, and structured errors. Do not return environment values, bearer tokens, auth headers, arbitrary file contents, or unbounded subprocess output.
10. **No raw CLI adapter.** Do not implement tools by constructing Cobra argument strings and calling `runAgent`. That path is global, CLI-shaped, and unsafe under concurrent HTTP requests.

M2 cannot begin server wiring until prerequisites 1 through 8 have focused tests.

## Server shape and lifecycle

### Command contract

The future command is `gap mcp`, implemented outside the existing registration file.

Proposed operator-only flags:

- `--transport stdio|http`, default `stdio`;
- `--project <absolute-path>`, resolved and canonicalized once at startup, defaulting to the invoking project;
- `--allow-mutations`, default false;
- `--allow-hooks`, default false and invalid without `--allow-mutations`;
- `--listen <numeric-host:port>`, HTTP only, default `127.0.0.1:0`;
- `--network loopback|tailnet`, HTTP only, default `loopback`;
- `--token-file <path>` or `GAP_MCP_TOKEN`, HTTP only, exactly one required;
- repeatable `--allow-origin <absolute-origin>` and `--allow-host <host:port>`, HTTP only. After bind, the server always adds the listener's canonical numeric address and assigned port to the immutable Host allowlist, so the default ephemeral port works without operator guesswork. Explicit Host entries are additions, not replacements.

There is intentionally no token value flag because command-line values leak through process listings. There are no flags that expose public binding, proxy trust, arbitrary TLS files, raw commands, or remote trust grants in M2.

### Startup

1. Parse flags without prompting.
2. Resolve home, GAP source, and fixed project root; reject symlink or ownership ambiguity that existing GAP safety checks cannot resolve.
3. For HTTP, validate the requested listener address before bind:
   - loopback mode accepts only numeric loopback addresses;
   - tailnet mode accepts only an exact numeric local address returned as this machine's address by the Tailscale LocalAPI;
   - reject `0.0.0.0`, `::`, hostnames, ordinary private/LAN ranges, nonlocal addresses, and public addresses.
4. Load the bearer token once. Token files must be regular, owned by the current user, and no broader than mode `0600`. Require at least 256 bits of random material after decoding.
5. Bind without serving, obtain the actual `net.Addr`, canonicalize it as numeric `host:port` with IPv6 brackets and no alternate textual form, and seed the immutable Host allowlist with that exact value plus validated operator entries. For `127.0.0.1:0`, this produces `127.0.0.1:<assigned-port>`.
6. Build the immutable tool registry from startup permissions: six tools normally, eight only with `--allow-mutations`.
7. Start serving only after every validation succeeds. Any failure after bind closes the listener. Print readiness and the canonical selected address to stderr, never stdout in stdio mode.

Tailnet transport encryption does not replace application authentication. The bearer token remains mandatory. M2 does not trust `X-Forwarded-*` headers and does not support a reverse-proxy mode.

### Runtime

- Use one request-scoped application object per call.
- Permit concurrent read calls only after the global AXI state has been removed from their path.
- Serialize all mutations through the process-safe GAP lock.
- Bound JSON bodies to 1 MiB, tool text fields to their schema limits, structured output to 2 MiB, reads to 32 concurrent calls, and mutations to one active call.
- Give read calls a 60-second deadline and mutation calls a 15-minute deadline. Operators may lower these values in a later reviewed design, but clients cannot raise them.
- Honor cancellation before mutation. After the first write, stop only at a recorded safe boundary, update the receipt, and classify the result as committed, partial, or unknown.
- Never log request bodies, Authorization headers, tokens, hook environment, or secret-looking config values.

### Shutdown

- stdio: EOF or parent context cancellation stops new calls, checkpoints an active mutation, waits up to 10 seconds, then exits nonzero if the final state is unknown.
- HTTP: SIGINT or SIGTERM closes the listener, returns 503 to new calls, gives active reads 10 seconds, and gives the single active mutation time to reach its next recorded safe boundary.
- Server shutdown never deletes a receipt. The next operator or client can inspect a duplicate request through `gap_manage` without re-executing it.

## Tool catalog

Tool annotations are discovery hints only. Server policy remains authoritative.

| Tool | Present by default | Side effects | MCP annotations |
| --- | --- | --- | --- |
| `gap_dashboard` | yes | local reads | read-only, idempotent, closed-world |
| `gap_describe` | yes | command metadata reads | read-only, idempotent, closed-world |
| `gap_status` | yes | local reads | read-only, idempotent, closed-world |
| `gap_list` | yes | local reads | read-only, idempotent, closed-world |
| `gap_search` | yes | network catalog read | read-only, idempotent, open-world |
| `gap_source` | yes | local path read | read-only, idempotent, closed-world |
| `gap_doctor` | mutation mode only | ledger writes; optional trusted hooks | not read-only, destructive, not idempotent, open-world |
| `gap_manage` | mutation mode only | approved sync/update/add/restore writes | not read-only, destructive, not idempotent, open-world |

This resolves the Track 3 contradiction between “6-8 tools” and ten named tools. The default surface has six focused read tools. Four mutation operations share one strict discriminated tool instead of four extra schemas. Doctor is separately guarded because its output and hook behavior differ from package management.

## Closed per-tool output contract

Every successful or domain-error tool call returns one `structuredContent` object and validates against that tool's own registered `outputSchema`. There is no shared output schema with an unconstrained `data` object. M2 uses a schema builder only to materialize eight standalone schemas; each emitted schema has `type: object`, `additionalProperties: false`, and two fully closed branches:

- success requires `request_id`, `ok: true`, the tool's constant `operation`, the tool-specific closed `data` schema, `mutated`, `mutation_state`, `completed_steps`, and `remaining_steps`, and forbids `error`;
- domain error requires the same receipt fields, `ok: false`, `data: null`, and the closed `error` object, and forbids any tool-success data;
- both branches allow only those fields plus bounded `next_steps`; every nested object is closed and every string, array, integer, and output document is bounded;
- read-tool schemas fix `mutated: false`, `mutation_state: "none"`, and both step arrays to zero items; mutation schemas retain the receipt states defined below.

The builder must copy the properties into each final schema rather than register a permissive base schema. Go SDK v1.9.0's generic typed `AddTool` path skips output serialization and validation when `IsError` is true, so M2 must use a low-level handler or reviewed wrapper that explicitly validates the closed domain-error payload before setting both `StructuredContent` and `IsError`. Snapshot tests inspect all eight emitted schemas and validate both branches. Schema-validation failures remain MCP invalid-params errors. HTTP authentication and origin failures occur before MCP parsing.

Common bounded definitions used while materializing those standalone schemas are:

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "gap://schemas/common.json",
  "$defs": {
    "request_id": {"type": "string", "minLength": 1, "maxLength": 64, "pattern": "^[A-Za-z0-9._-]+$"},
    "path": {"type": "string", "minLength": 1, "maxLength": 4096},
    "short_text": {"type": "string", "maxLength": 500},
    "steps": {"type": "array", "maxItems": 512, "items": {"type": "string", "maxLength": 200}},
    "error": {
      "type": "object",
      "additionalProperties": false,
      "required": ["code", "message", "retry_safe", "manual_review_required"],
      "properties": {
        "code": {"type": "string", "maxLength": 64, "pattern": "^[A-Z][A-Z0-9_]*$"},
        "message": {"type": "string", "maxLength": 2000},
        "hint": {"type": "string", "maxLength": 2000},
        "retry_safe": {"type": "boolean"},
        "manual_review_required": {"type": "boolean"}
      }
    },
    "next_steps": {
      "type": "array",
      "maxItems": 20,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["action", "why"],
        "properties": {
          "action": {"type": "string", "maxLength": 200},
          "why": {"type": "string", "maxLength": 500}
        }
      }
    }
  }
}
```

The exact closed `data` definitions are:

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "gap://schemas/tool-data.json",
  "$defs": {
    "harness": {
      "type": "object",
      "additionalProperties": false,
      "required": ["name", "state"],
      "properties": {
        "name": {"type": "string", "minLength": 1, "maxLength": 64},
        "state": {"type": "string", "minLength": 1, "maxLength": 64},
        "path": {"$ref": "gap://schemas/common.json#/$defs/path"}
      }
    },
    "package": {
      "type": "object",
      "additionalProperties": false,
      "required": ["id", "source", "scope", "repo", "ref", "commit", "hooks", "held", "disabled", "store", "config", "overrides"],
      "properties": {
        "id": {"type": "string", "minLength": 1, "maxLength": 64},
        "source": {"type": "string", "maxLength": 4096},
        "scope": {"type": "string", "maxLength": 64},
        "repo": {"type": "string", "maxLength": 512},
        "ref": {"type": "string", "maxLength": 256},
        "commit": {"type": "string", "maxLength": 128},
        "hooks": {"type": "integer", "minimum": 0, "maximum": 1000},
        "held": {"type": "boolean"},
        "disabled": {"type": "boolean"},
                  "store": {"enum": ["unpinned", "missing", "changed", "ok"]},
      "config": {"type": "string", "maxLength": 4096},
      "overrides": {"type": "array", "maxItems": 16, "items": {"type": "string", "maxLength": 4096}}
      }
    },
    "dashboard": {
      "type": "object",
      "additionalProperties": false,
      "required": ["version", "source", "project", "harnesses", "package_counts", "commands", "unknown"],
      "properties": {
        "version": {"type": "string", "maxLength": 64},
        "source": {"$ref": "gap://schemas/common.json#/$defs/path"},
        "project": {"$ref": "gap://schemas/common.json#/$defs/path"},
        "harnesses": {"type": "array", "maxItems": 100, "items": {"$ref": "#/$defs/harness"}},
        "package_counts": {
          "type": "object",
          "additionalProperties": false,
          "required": ["configured", "installed", "drifted", "disabled"],
          "properties": {
            "configured": {"type": "integer", "minimum": 0, "maximum": 10000},
            "installed": {"type": "integer", "minimum": 0, "maximum": 10000},
            "drifted": {"type": "integer", "minimum": 0, "maximum": 10000},
            "disabled": {"type": "integer", "minimum": 0, "maximum": 10000}
          }
        },
        "commands": {
          "type": "array",
          "maxItems": 256,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["name", "summary", "read_only"],
            "properties": {
              "name": {"type": "string", "maxLength": 128},
              "summary": {"type": "string", "maxLength": 500},
              "read_only": {"type": "boolean"}
            }
          }
        },
        "unknown": {"type": "array", "maxItems": 100, "items": {"$ref": "gap://schemas/common.json#/$defs/short_text"}}
      }
    },
    "describe": {
      "type": "object",
      "additionalProperties": false,
      "required": ["commands", "command", "global_flags", "error_codes"],
      "properties": {
        "commands": {
          "type": "array",
          "maxItems": 256,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["name", "purpose", "read_only"],
            "properties": {
              "name": {"type": "string", "maxLength": 128},
              "purpose": {"type": "string", "maxLength": 500},
              "read_only": {"type": "boolean"}
            }
          }
        },
        "command": {
          "oneOf": [
            {"type": "null"},
            {
              "type": "object",
              "additionalProperties": false,
              "required": ["name", "purpose", "usage", "flags", "arguments", "examples", "safety"],
              "properties": {
                "name": {"type": "string", "maxLength": 128},
                "purpose": {"type": "string", "maxLength": 1000},
                "usage": {"type": "string", "maxLength": 1000},
                "flags": {
                  "type": "array",
                  "maxItems": 128,
                  "items": {
                    "type": "object",
                    "additionalProperties": false,
                    "required": ["name", "type", "required"],
                    "properties": {
                      "name": {"type": "string", "maxLength": 128},
                      "type": {"type": "string", "maxLength": 64},
                      "required": {"type": "boolean"},
                      "default": {"type": "string", "maxLength": 512}
                    }
                  }
                },
                "arguments": {"type": "array", "maxItems": 32, "items": {"type": "string", "maxLength": 256}},
                "examples": {"type": "array", "maxItems": 32, "items": {"type": "string", "maxLength": 1000}},
                "safety": {
                  "type": "object",
                  "additionalProperties": false,
                  "required": ["read_only", "mutating", "network", "hooks"],
                  "properties": {
                    "read_only": {"type": "boolean"},
                    "mutating": {"type": "boolean"},
                    "network": {"type": "boolean"},
                    "hooks": {"type": "boolean"}
                  }
                }
              }
            }
          ]
        },
        "global_flags": {"type": "array", "maxItems": 64, "items": {"type": "string", "maxLength": 256}},
        "error_codes": {"type": "array", "maxItems": 128, "items": {"type": "string", "maxLength": 64, "pattern": "^[A-Z][A-Z0-9_]*$"}}
      }
    },
    "status": {
      "type": "object",
      "additionalProperties": false,
      "required": ["profile", "packages", "drifted_skills", "harnesses", "recall_candidates"],
      "properties": {
        "profile": {"type": "string", "maxLength": 64},
        "packages": {"type": "array", "maxItems": 1000, "items": {"$ref": "#/$defs/package"}},
        "drifted_skills": {
          "type": "array",
          "maxItems": 5000,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["package_id", "name", "state"],
            "properties": {
              "package_id": {"type": "string", "maxLength": 64},
              "name": {"type": "string", "maxLength": 128},
              "state": {"type": "string", "maxLength": 64}
            }
          }
        },
        "harnesses": {"type": "array", "maxItems": 100, "items": {"$ref": "#/$defs/harness"}},
        "recall_candidates": {"type": "integer", "minimum": 0, "maximum": 100000}
      }
    },
    "list": {
      "type": "object",
      "additionalProperties": false,
      "required": ["packages"],
      "properties": {"packages": {"type": "array", "maxItems": 1000, "items": {"$ref": "#/$defs/package"}}}
    },
    "search": {
      "type": "object",
      "additionalProperties": false,
      "required": ["query", "matches"],
      "properties": {
        "query": {"type": "string", "maxLength": 256},
        "matches": {
          "type": "array",
          "maxItems": 500,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["id", "description", "tags", "add"],
            "properties": {
              "id": {"type": "string", "maxLength": 64},
              "description": {"type": "string", "maxLength": 2000},
              "tags": {"type": "array", "maxItems": 64, "items": {"type": "string", "maxLength": 64}},
              "add": {"type": "string", "maxLength": 512}
            }
          }
        }
      }
    },
    "source": {
      "type": "object",
      "additionalProperties": false,
      "required": ["path"],
      "properties": {"path": {"$ref": "gap://schemas/common.json#/$defs/path"}}
    },
    "doctor": {
      "type": "object",
      "additionalProperties": false,
      "required": ["checks", "hooks"],
      "properties": {
        "checks": {
          "type": "array",
          "maxItems": 1000,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["name", "status", "detail"],
            "properties": {
              "name": {"type": "string", "maxLength": 128},
              "status": {"enum": ["ok", "warn", "error", "skipped"]},
              "detail": {"type": "string", "maxLength": 2000}
            }
          }
        },
        "hooks": {
          "type": "array",
          "maxItems": 100,
          "items": {
            "type": "object",
            "additionalProperties": false,
            "required": ["package_id", "name", "status", "output"],
            "properties": {
              "package_id": {"type": "string", "maxLength": 64},
              "name": {"type": "string", "maxLength": 128},
              "status": {"enum": ["ok", "error", "skipped"]},
              "output": {"type": "array", "maxItems": 200, "items": {"type": "string", "maxLength": 1000}}
            }
          }
        }
      }
    },
    "manage": {
      "type": "object",
      "additionalProperties": false,
      "required": ["action", "affected_packages", "summary"],
      "properties": {
        "action": {"enum": ["sync", "update", "add", "restore"]},
        "affected_packages": {"type": "array", "maxItems": 100, "uniqueItems": true, "items": {"type": "string", "maxLength": 64}},
        "summary": {"type": "string", "maxLength": 2000}
      }
    }
  }
}
```

The eight emitted output schemas bind `gap_dashboard` through `gap_manage` to `#/$defs/dashboard` through `#/$defs/manage`, respectively. Structured output remains capped at 2 MiB after encoding. For compatibility with AXI, `mutated` is true only after a side effect is known to have landed, and `hint` keeps its current meaning. MCP does not return a shell `retry_cmd`; it returns a safe semantic next action. A tool-domain failure sets MCP `isError: true`, carries `data: null`, and still validates against that tool's domain-error branch.

## Read tool input schemas

All input schemas set `additionalProperties: false`. Empty schemas are exactly `{"type":"object","additionalProperties":false}`. `gap_dashboard`, `gap_status`, `gap_list`, and `gap_source` take that empty object.

### `gap_describe`

```json
{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "command": {
      "type": "string",
      "maxLength": 128,
      "pattern": "^[a-z][a-z0-9-]*( [a-z][a-z0-9-]*)*$"
    }
  }
}
```

No command returns the live command index, global flags, and AXI error codes. A command returns the closed command detail defined above and cannot invoke the described command.

### `gap_search`

```json
{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "query": {"type": "string", "maxLength": 256, "default": ""}
  }
}
```

The `add` result field is advisory text only and is never executed by the server. Network failures return the closed domain-error branch with `IO_ERROR` and `mutation_state: none`. `gap_source` returns only the canonical GAP source path; it accepts no path and reads no file contents.

## Guarded mutation tool schemas

Both tools are absent from `tools/list` unless the local operator starts the server with `--allow-mutations`. Calls also require the exact per-call confirmation and an idempotency key. Permission checks happen again inside the handler.

### `gap_doctor`

```json
{
  "type": "object",
  "additionalProperties": false,
  "required": ["request_id", "confirm_mutation"],
  "properties": {
    "request_id": {"type": "string", "minLength": 16, "maxLength": 64, "pattern": "^[A-Za-z0-9._-]+$"},
    "package_ids": {
      "type": "array",
      "maxItems": 100,
      "uniqueItems": true,
      "items": {"type": "string", "pattern": "^[a-z0-9][a-z0-9._-]{0,63}$"}
    },
    "run_hooks": {"type": "boolean", "default": false},
    "confirm_mutation": {"const": true}
  }
}
```

`run_hooks: false` performs typed built-in checks and may update the GAP ledger, so the tool remains mutation-class. `run_hooks: true` additionally requires server `--allow-hooks`; every selected hook must already be trusted. An untrusted, changed, or newly discovered hook returns `UNTRUSTED_HOOK` before any step runs. The client cannot approve it.

### `gap_manage`

The input is a strict `oneOf` discriminated by `operation`. No variant accepts raw flags.

```json
{
  "type": "object",
  "oneOf": [
    {
      "additionalProperties": false,
      "required": ["operation", "request_id", "only", "confirm_mutation"],
      "properties": {
        "operation": {"const": "sync"},
        "request_id": {"$ref": "#/$defs/request_id"},
        "only": {"$ref": "#/$defs/package_ids", "minItems": 1},
        "run_hooks": {"type": "boolean", "default": false},
        "confirm_mutation": {"const": true}
        }
      },
    {
      "additionalProperties": false,
      "required": ["operation", "request_id", "package_id", "confirm_mutation"],
      "properties": {
        "operation": {"const": "update"},
        "request_id": {"$ref": "#/$defs/request_id"},
        "package_id": {"$ref": "#/$defs/package_id"},
        "run_hooks": {"type": "boolean", "default": false},
        "confirm_mutation": {"const": true}
      }
    },
    {
      "additionalProperties": false,
      "required": ["operation", "request_id", "package_id", "skills", "agents", "confirm_mutation"],
      "properties": {
        "operation": {"const": "add"},
        "request_id": {"$ref": "#/$defs/request_id"},
        "package_id": {"$ref": "#/$defs/package_id"},
        "skills": {"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": {"type": "string", "maxLength": 128}},
        "agents": {"type": "array", "minItems": 1, "maxItems": 32, "uniqueItems": true, "items": {"type": "string", "maxLength": 64}},
        "copy": {"type": "boolean", "default": false},
        "run_hooks": {"type": "boolean", "default": false},
        "confirm_mutation": {"const": true}
        }
      },
    {
      "additionalProperties": false,
      "required": ["operation", "request_id", "package_id", "confirm_mutation"],
      "properties": {
        "operation": {"const": "restore"},
        "request_id": {"$ref": "#/$defs/request_id"},
        "package_id": {"$ref": "#/$defs/package_id"},
        "confirm_mutation": {"const": true}
      }
    }
  ],
  "$defs": {
    "request_id": {"type": "string", "minLength": 16, "maxLength": 64, "pattern": "^[A-Za-z0-9._-]+$"},
    "package_id": {"type": "string", "pattern": "^[a-z0-9][a-z0-9._-]{0,63}$"},
    "package_ids": {"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": {"$ref": "#/$defs/package_id"}}
  }
}
```

Additional semantic validation:

- `sync.only` and `sync.skip` are mutually exclusive. `policy` is the only non-package group name admitted. `remove-codex-legacy` is not exposed.
- `update` and `restore` require one explicit package ID. There is no update-all or restore-all remote shortcut.
- Initial M2 `add` accepts only `package_id` values returned by `gap_search` from the configured catalog and always installs into the operator-fixed project. Its schema contains no source URL, source kind, scope, path, or global option, so `https_git`, local sources, and global installation fail as unknown fields before handler execution.
- Any future HTTPS Git or global-scope support requires a separately reviewed amendment that adds new schema variants and threat tests; initial M2 does not advertise or silently reject dormant options.
- `run_hooks: true` requires startup `--allow-hooks` and existing trust for every hook. If a required installer or hook cannot be skipped, `run_hooks: false` returns `HOOK_APPROVAL_REQUIRED` before mutation.

## Mutation and partial-failure contract

Mutation permission has four independent gates:

1. local operator starts with `--allow-mutations`;
2. the tool exists and its strict schema validates;
3. the call sends `confirm_mutation: true` with a unique `request_id`;
4. preflight proves the fixed project, current config/lock digests, hook policy, source policy, and complete step plan are still valid.

Before the first write, GAP creates `~/.gap/mcp/operations/v2~<hex of exact request_id bytes>.json` atomically with mode `0600`. It records a hash of canonical arguments, before-state digests, planned steps, and `not_started`. It contains no token, auth header, environment value, or secret config content.

- Reusing a `request_id` with identical canonical arguments returns the existing receipt and never repeats completed steps.
- Reusing it with different arguments returns `IDEMPOTENCY_CONFLICT`.
- Each durable step updates the receipt atomically with completed and remaining steps plus after-state digests.
- `committed` means all approved steps landed and postconditions passed.
- `partial` means at least one known step landed and another did not. It always sets `mutated: true`, `retry_safe: false`, and `manual_review_required: true`.
- `unknown` means GAP cannot prove whether an in-flight external action landed. It uses the same no-retry and manual-review rules.
- `not_started` means no managed state changed. A retry is safe only when the returned error explicitly says so.
- No automatic rollback is promised across files, harnesses, git fetches, hooks, or external installers. A rollback action would need its own reviewed design.

A client disconnect does not erase or silently retry work. The receipt is the recovery source of truth. Hook stdout and stderr are bounded and attached only as redacted diagnostic lines, never as the authority for mutation state.

## Security and trust model

### Principals and boundaries

- **Local operator:** chooses project, transport, bind, token source, mutation permission, hook permission, and origin/host allowlists. MCP clients cannot alter these decisions.
- **stdio client:** has the spawning OS user's process access. Stdio narrows network exposure but does not bypass read-only or hook policy.
- **HTTP client:** is untrusted until bearer authentication passes. Tailnet membership is transport reachability, not application authorization.
- **Browser origin:** is independently untrusted even with loopback reachability. Origin validation protects against DNS rebinding and cross-site requests; it is not authentication.
- **Package and hook:** remain untrusted until GAP's existing trust mechanism approves the exact content. Remote callers cannot create or widen trust.
- **GAP process:** has the OS user's file and network privileges. A compromised authorized client can use only the bounded MCP capabilities, not arbitrary OS capabilities.

### HTTP request order

Every request is checked in this order before MCP dispatch:

1. listener accepted only on the validated loopback or tailnet address;
2. exact `Host` allowlist match, including port, with no trust in forwarding headers;
3. if `Origin` is present, strict parse and exact normalized scheme/host/effective-port match against the startup allowlist; missing Origin is allowed for non-browser clients, but `null`, wildcard, credentials, fragments, and malformed origins are rejected;
4. `Authorization: Bearer` is the only credential location; reject query and cookie tokens;
5. constant-time comparison against the loaded token, with generic 401 and `WWW-Authenticate: Bearer` on failure;
6. POST method plus standalone `Accept`, `Content-Type`, `MCP-Protocol-Version`, `Mcp-Method`, and when required `Mcp-Name` header validation;
7. read the body through a hard 1 MiB-enforcing bounded reader and reject an oversized body before any parsing or header/body comparison;
8. parse the JSON-RPC body, decode permitted sentinel encoding, require every request metadata header to match the body and `_meta`, then apply the MCP schema and tool policy.

Invalid present Origin returns 403 as required by the current Streamable HTTP specification. The default origin allowlist is empty, so browser-originated calls fail unless a local operator explicitly allows one. CORS is disabled by default.

### Threat controls

| Threat | Required control |
| --- | --- |
| Public exposure | Startup rejects wildcard, LAN, public, hostname, and unverified tailnet binds |
| DNS rebinding | Loopback/tailnet bind plus exact Host and Origin checks before auth or MCP parsing |
| CSRF or hostile browser | Empty-by-default exact Origin allowlist, no cookie auth, bearer still required |
| Token theft | 256-bit token, header only, `0600` file or environment, constant-time compare, no logs |
| Token passthrough | Token is accepted only for this GAP server and never forwarded to package hosts or hooks |
| Brute force or resource exhaustion | Body/output caps, deadlines, concurrency caps, generic auth errors, bounded schemas |
| Arbitrary shell | No shell tool, no raw args/env/cwd fields, fixed typed operation mapping |
| Path traversal | Operator-fixed canonical project; no client paths; catalog-only add in initial M2 |
| Supply-chain hooks | Preflight, exact existing trust, separate operator and call opt-in, no remote trust grant |
| Confused-deputy broad mutation | Read-only default, mutation tools absent, sync requires a non-empty explicit `only` package-ID selection, project-only initial scope |
| Concurrent corruption | Request-scoped reads and one process-safe cross-surface mutation lock |
| Lost response or duplicate retry | Durable idempotency receipt keyed by canonical request hash |
| Partial or ambiguous writes | Step journal, explicit partial/unknown states, no automatic retry or rollback |
| Secret disclosure | Allowlists for result fields, bounded/redacted hook output, no environment or config secret output |
| Protocol downgrade | Advertise only MCP `2026-07-28` initially; no legacy stateful HTTP endpoint |

The initial static bearer design is a deliberate narrow deployment choice for one operator-controlled loopback or tailnet server. The MCP authorization specification recommends its OAuth 2.1 profile when authorization is implemented. Multi-user service, delegated authorization, public HTTPS, proxy deployment, or token audience delegation requires a new design using that profile and is not covered by M2.

## Error mapping

Preserve existing AXI codes where applicable: `INTERACTION_REQUIRED`, `VALIDATION_ERROR`, `UNTRUSTED_HOOK`, `DRIFT_DETECTED`, `STORE_CHANGED`, `CREW_PROJECT`, `PACKAGE_DISABLED`, `NOT_FOUND`, `IO_ERROR`, `INCOMPLETE`, and `FAILED`.

Add server-specific codes:

- `READ_ONLY_SERVER`
- `HOOKS_DISABLED`
- `HOOK_APPROVAL_REQUIRED`
- `SOURCE_NOT_ALLOWED`
- `PROJECT_BOUNDARY`
- `MUTATION_CONFLICT`
- `IDEMPOTENCY_CONFLICT`
- `PARTIAL_MUTATION`
- `UNKNOWN_MUTATION_STATE`
- `DEADLINE_EXCEEDED`

Authentication failures do not become tool errors because they are rejected at HTTP. Error messages never echo bearer tokens, auth headers, complete source URLs containing credentials, or untrusted hook environment.

## Nonconflicting M2 file and identifier map

The existing package-registration files and their package identifier `mcpServer` remain unchanged in purpose:

- keep `cmd/gap/mcp.go`, `cmd/gap/mcp_test.go`, and the existing `mcpServer` registration type for package MCP registration;
- add `cmd/gap/mcp_server_cmd.go` for the Cobra command, using `newGapMCPCommand`;
- add `cmd/gap/mcp_server.go` for SDK construction and lifecycle, using `gapMCPService`, `gapMCPServerOptions`, and `newGapMCPServer`;
- add `cmd/gap/mcp_server_tools.go` for schemas and typed adapters;
- add `cmd/gap/mcp_server_http.go` for bind, Host, Origin, and bearer middleware, using `gapMCPHTTPServer`;
- add `cmd/gap/mcp_server_mutation.go` for policy, locking, and receipts;
- add focused `cmd/gap/mcp_server_*_test.go` files;
- update `cmd/gap/cli.go` only to register the new command;
- update `go.mod` and `go.sum` only after re-checking the SDK release and license;
- add or refactor AXI service files as required by the prerequisite list, with CLI and MCP sharing typed application methods rather than one calling the other.

M2 must not declare another `mcpServer` identifier or repurpose the registration files. A compile test in package `main` instantiates both the existing registration type and `gapMCPService`; normal `go test ./cmd/gap` and `go build ./cmd/gap` must compile both surfaces together.

## Reproducible M2 verification plan

All tests use temporary HOME/project/config directories, fake package remotes, fixed test hooks, ephemeral ports, and no real `gap sync` or user harness files.

1. **Schema and discovery contract:** instantiate the real server and assert exactly six default tools and eight mutation-mode tools. Snapshot every standalone input and output schema, including nested closure and bounds; prove sync accepts a non-empty `only` package-ID selection but rejects an absent or empty `only`, `skip`, and caller-supplied `profile`; validate representative success and domain-error `structuredContent` through the actual low-level SDK path; prove domain errors set `isError: true`. `server/discover` must advertise tools but no logging, prompts, resources, sampling, elicitation, or roots.
2. **Typed adapter parity:** for each read method, compare CLI JSON and MCP structured data produced from the same fixture without copying expected business logic into the test.
3. **stdio end to end:** use the official Go SDK client over a subprocess; prove stdout contains protocol frames only, stderr holds diagnostics, EOF shuts down, mutation tools are absent by default, `2026-07-28` requests succeed, and every legacy Initialize, newer-unknown, or malformed protocol version is rejected.
4. **HTTP end to end:** use the official SDK Streamable HTTP client against `127.0.0.1:0`; prove stateless POST operation and 405 on GET/DELETE. On every POST, independently omit, malform, and mismatch `MCP-Protocol-Version` against body `_meta`, `Mcp-Method` against `method`, and required `Mcp-Name` against `params.name`; expect 400 with `HeaderMismatch` and no tool dispatch. Send an oversized body containing malformed JSON and mismatched metadata candidates; prove the hard 1 MiB limit rejects it before JSON parsing or header/body comparison and without tool dispatch. Also reject legacy Initialize requests and unsupported versions, missing or incompatible `Accept`, and missing or wrong `Content-Type`.
5. **Bind and Host matrix:** table-test loopback success and rejection of wildcard, hostname, LAN, public, nonlocal, and tailnet addresses not confirmed by Tailscale LocalAPI. Start the default `127.0.0.1:0`, prove its canonical assigned `host:port` is accepted automatically, and prove a wrong port, alternate textual host, or spoofed Host is rejected before auth.
6. **Authentication matrix:** missing, malformed, query, cookie, wrong, short, expired-by-rotation, and correct tokens; assert no token appears in logs or errors.
7. **Origin and DNS rebinding:** hostile Origin, `null`, wildcard, mixed case, default ports, encoded host, trailing dot, userinfo, forwarded headers, Host mismatch, and an attacker hostname resolving to loopback; invalid present Origin must return 403.
8. **Read-only behavior:** snapshot the whole fixture tree before and after every default tool. Permit no diff. Verify search uses only the fake catalog network.
9. **Doctor classification:** prove doctor is absent by default; in mutation mode prove ledger writes set `mutated`; prove hooks remain skipped unless both gates pass; prove changed or untrusted hooks fail before writes.
10. **No shell/path escape:** fuzz every input string for separators, URL schemes, shell metacharacters, NUL, traversal, overlong Unicode, local URLs, redirect-to-local, and unknown fields. Assert the initial add schema rejects source and scope fields, no unexpected process starts, and no file outside fixtures changes.
11. **Mutation gates:** independently remove each of startup permission, tool registration, confirmation, idempotency key, preflight digest, hook permission, and trust. Every case must refuse before mutation.
12. **Fault injection:** fail before and after every sync/update/add/restore durable step. Verify receipt state, completed steps, `mutated`, retry safety, and manual-review requirement.
13. **Idempotency:** replay identical and conflicting request IDs across process restart. Identical calls return the receipt without work; different args return `IDEMPOTENCY_CONFLICT`.
14. **Concurrency and cancellation:** run reads concurrently under `go test -race`; contend CLI-style and MCP mutations on the shared lock; cancel before and after first write; terminate the server mid-step and recover from the receipt.
15. **Resource bounds:** exceed body, query, every string and array bound, structured output, hook output, concurrency, and deadline limits. Verify bounded memory, no goroutine leak, and deterministic errors.
16. **Identifier and regression coverage:** compile a package-main test that references existing `mcpServer` and new `gapMCPService`, then run `go test ./...`, `go test -race ./cmd/gap -run MCPServer`, and `go build ./cmd/gap`.
17. **Protocol conformance:** run the official MCP server conformance suite version paired with the pinned SDK, preserving its report as a review artifact.
18. **Manual operator check:** from a disposable account and tailnet fixture, verify startup diagnostics, client configuration, token rotation by restart, graceful shutdown, and no public listener with `lsof` or the platform equivalent.

M2 acceptance requires all checks, an independent security review of the diff, and no skipped security case.

## M1 review and approval gate

Before any M2 code:

1. An independent reviewer using a different model verifies this document against base `a072f76f`, the current AXI merge result, and the cited official sources.
2. The reviewer returns pass or fail for tool count, doctor classification, missing typed core prerequisites, auth, bind restrictions, Origin/Host handling, hook trust, partial mutation, lifecycle, file collision avoidance, and test reproducibility.
3. Every failure is resolved in both this file and the human overview, then reviewed again.
4. The user explicitly approves M2 in writing after seeing the final M1 spec and review result.
5. The coordinator confirms `id:gap-mcp` state. This spec never edits a task list.

Absent all five conditions, M2 remains blocked. Approval of M1 does not authorize merge, push, deployment, a real `gap sync`, or broader mutations.

## Official sources checked 2026-12-01

- [Official Go SDK latest stable release API](https://api.github.com/repos/modelcontextprotocol/go-sdk/releases/latest): `v1.9.0`, published 2026-11-30.
- [Official Go SDK v1.9.0 release](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.0): current protocol support and transport hardening.
- [Official Go SDK README at v1.9.0](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.0/README.md): official status, module/import path, stdio server pattern, compatibility, and license summary.
- [Official Go SDK LICENSE at v1.9.0](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.0/LICENSE): Apache-2.0/MIT transition and CC-BY-4.0 documentation terms.
- [MCP Streamable HTTP specification 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http): stateless POST transport, Origin validation, loopback guidance, and authentication guidance.
- [MCP authorization specification 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization): bearer transport and OAuth 2.1 profile.
- [MCP security best practices 2026-07-28](https://modelcontextprotocol.io/docs/2026-07-28/tutorials/security/security_best_practices): DNS rebinding, local-server authentication, token handling, and confused-deputy risks.
- [Official Go SDK server feature documentation at v1.9.0](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.0/docs/server.md): tool registration, capabilities, and current deprecations.

## Todo

(C) 2026-11-27 M1-M2: Design and build future gap mcp server (stdio + authenticated Streamable HTTP) over GAP AXI core for cloud agents (Grokbot, Dot, Muse, Hermes) +gap id:gap-mcp dep:gap-axi note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-27-gap-tui-vim-axi-mcp-plan.md coord:Bingo M1-spec:revising-review-fail M2:requires-user-approval
