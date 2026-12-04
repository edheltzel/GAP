# Infinitary support: overview

Agent version: [2026-12-02-infinitary-plan.md](2026-12-02-infinitary-plan.md).

## What we found

| Who | Gets GAP today | Gets DoSkills today | Door |
|---|---|---|---|
| Claude crewmate | No | Yes | `~/.claude/CLAUDE.md` + skills plugin |
| Codex crewmate | No | Yes (78 `do-*`) | `~/.claude/CLAUDE.md` + skills list |
| Grok crewmate | No | Yes (78 `do-*`) | `~/.claude/CLAUDE.md` + skills list |
| First mate | No | No | Runbook `guide.md` only |

Codex and Grok crew are not the vendor CLIs. They run in Infinitary's own agent and read the same Claude file.

## Plan

1. Move GAP's Claude copy into `~/.claude/CLAUDE.md`. One copy reaches Claude Code, Grok and all crew. Recall follows.
2. `gap sync` writes a GAP runbook: a first-mate guide, and a short crew note on how GAP's commit and PR steps fit Infinitary's own delivery.
3. Fold in the DOX tab's doc fixes, after PR #215 merges (it touches the same files).
4. Later, a spec on which built-ins GAP replaces or switches off. Until then, Commit and PR naming stays on beside GAP.

## Not in this plan

Leftover files in `~/.claude/rules`: audit later. Empryo cannot be Infinitary's first mate; MCP or a feature request only.

## Todo

2026-12-02 Move GAP Claude destination to a gap block in ~/.claude/CLAUDE.md and remove ~/.claude/rules/global-agent-policy.md +gap id:gap-inf-policy note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Recall: GAP_POLICY_FILES and memory pointer reach ~/.claude/CLAUDE.md +gap +recall id:gap-inf-recall dep:gap-inf-policy note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Add infinitary destination: gap sync owns fleet/personal/runbooks/gap with guide.md and crew.md +gap id:gap-inf-runbook dep:gap-inf-policy note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Fold Docs update tab DOX fixes into the Infinitary plan +gap id:gap-inf-dox note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Spec: which Infinitary built-in runbooks GAP replaces, switches off or keeps +gap id:gap-inf-builtins-spec note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Audit leftover ~/.claude/rules files (codegraph, coding-guidelines, context7, handoff, version-control) +gap id:gap-claude-rules-audit note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
