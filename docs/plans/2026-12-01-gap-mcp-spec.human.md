# GAP MCP M1 Overview

```mermaid
flowchart LR
  A[AXI at a072f76f] --> B[M1 safety spec: review]
  B -->|explicit approval| C[M2 typed adapters]
  C --> D[stdio + guarded HTTP]
  D --> E[verification before merge]
```

## Goal

Give local and remote agents a small MCP surface without turning GAP into a remote shell or trusting the network by default.

| Surface | Default | Guard |
| --- | --- | --- |
| stdio | read-only | spawning OS user plus GAP policy |
| Streamable HTTP | read-only | loopback or verified tailnet, bearer token, exact Host and Origin checks |
| mutations | off | operator startup permission, per-call confirmation, preflight, lock, receipt |
| hooks | never run in M2 | refuse the whole operation before writing, even if both opt-ins are present |

## Tool surface

| Default read tools | Added only in mutation mode |
| --- | --- |
| dashboard, describe, status, list, search, source | doctor, manage |

`manage` contains only sync, update, catalog add into the fixed project, and restore. Sync requires a non-empty explicit package-ID `only` selection, so it cannot mutate the whole config. Initial M2 has no HTTPS Git source or global-scope field; either needs a reviewed amendment. It accepts typed fields, not shell commands or raw CLI flags, and the fixed server profile is never caller-controlled. Doctor is not read-only: it can update the ledger, and approved hooks can write.

Every tool has its own closed, bounded output schema. Success and domain errors both return schema-validated structured content; domain errors carry `data: null` and MCP `isError: true` rather than an arbitrary object. Because SDK v1.9.0's typed helper skips output validation for error results, M2 must explicitly validate this branch through a low-level handler or reviewed wrapper.

## Approved M2 amendment

M1 passed independent review and the operator approved M2. Master has repository trust, not hook-content approvals. A selected action that needs a hook returns `UNTRUSTED_HOOK` naming the package and `hook approval not available in M2`. It changes nothing. Hook-free actions and reads can proceed. Tested refusal unblocks transport wiring. A local CLI for exact-content approval receipts is future work, not part of this release. This supersedes the earlier review gate and hook opt-in design below.

## Original M1 snapshot

- M1 design is drafted from local `gap-axi` commit `a072f76f`.
- Current AXI has structured output but no shared concurrent typed core. M2 must build request-scoped adapters before server wiring.
- Existing `cmd/gap/mcp.go` and its `mcpServer` identifier remain package registration. Future server code uses separate files and names such as `gapMCPService`, with both surfaces compiled together.
- The official Go MCP SDK was checked on 2026-12-01: stable `v1.9.0`, with Apache-2.0/MIT transition terms and CC-BY-4.0 documentation terms.
- SDK defaults are not trusted: server options explicitly advertise static `tools: {}` with no subscriptions or extra capabilities and support only protocol `2026-07-28`. `server/discover` may advertise tools, but not logging or other MCP features; legacy Initialize requests are rejected.
- No implementation, dependency, task-list, sync, commit, push, or merge is authorized.

## Safety boundaries

- No public, wildcard, LAN, hostname, or unverified listener.
- The default `127.0.0.1:0` listener adds its canonical assigned `host:port` to the exact Host allowlist after bind; wrong or alternate Host values fail.
- HTTP token required on every request; never in a URL, cookie, or log.
- Present browser origins must exactly match an operator allowlist; Host is also checked to block DNS rebinding.
- Every Streamable HTTP POST enforces the hard 1 MiB body limit before parsing or comparing `MCP-Protocol-Version`, `Mcp-Method`, and required `Mcp-Name` headers with the JSON-RPC body, then completes schema and policy checks before tool dispatch.
- The project root and profile are fixed at startup. Clients cannot choose a path, source URL, profile, global scope, environment, or working directory.
- Remote clients cannot approve hooks or widen trust.
- Every mutation has an idempotency receipt with committed, partial, or unknown state. Partial and unknown results stop for human review. A receipt holds at most 512 steps, and request IDs are case-sensitive on every filesystem. Inventory reports the store state for each package.

## Next

1. Independent different-model re-review of the revised schemas, threats, current AXI gaps, and verification plan.
2. Prove the eventual M2 implementation rejects legacy protocol versions, missing or mismatched Streamable HTTP headers, spoofed Host values, unknown source/scope fields, and invalid structured outputs.
3. Obtain explicit user approval for M2.
4. Only then design the typed adapter changes and implement against disposable fixtures.

## Main risks

| Risk | M1 response |
| --- | --- |
| Existing AXI globals are unsafe under HTTP concurrency | request-scoped typed methods are a prerequisite |
| SDK defaults expose logging or negotiate legacy protocol | explicit empty extra capabilities, one supported version, discovery and legacy rejection tests |
| Doctor or hooks write unexpectedly | doctor is mutation-only; hooks need two gates and prior trust |
| Browser reaches localhost through DNS rebinding | canonical post-bind Host entry plus exact Host and Origin validation |
| Retry repeats half-finished work | durable idempotency receipt and no auto-retry after partial/unknown state |
| Output leaks or grows without bound | per-tool closed schemas, nested bounds, success/error validation tests |
| MCP code collides with registration code | preserve `mcpServer`; use distinct `gapMCP*` identifiers and compile both |

## Review gate

M2 remains blocked until an independent review passes and the user explicitly approves implementation. Approval still does not authorize merge, push, deployment, or a real `gap sync`.

Sources: [Go SDK v1.9.0](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.0), [SDK license](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.0/LICENSE), [Streamable HTTP 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http), and [MCP security best practices](https://modelcontextprotocol.io/docs/2026-07-28/tutorials/security/security_best_practices).

## Todo

(C) 2026-11-27 M1-M2: Design and build future gap mcp server (stdio + authenticated Streamable HTTP) over GAP AXI core for cloud agents (Grokbot, Dot, Muse, Hermes) +gap id:gap-mcp dep:gap-axi note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-27-gap-tui-vim-axi-mcp-plan.md coord:Bingo M1-spec:revising-review-fail M2:requires-user-approval
