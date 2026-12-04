# Infinitary support plan

Status: requirements settled in a brainstorm with Ed on 2026-12-02. Nothing built yet.

## Goal

Infinitary crewmates and the Infinitary first mate follow GAP and use DoSkills, with one copy of each source and no hand steps after `gap sync`.

## Evidence (checked 2026-12-02 on this machine)

- Infinitary runs every crewmate in its own agent, not in a vendor CLI. Claude crew use the Claude Code SDK. Codex and Grok crew run a Pi-style session on the subscription sign-in (`"provider":"openai-codex"`, `"xai"`). Source: the six logs under `~/Library/Application Support/infinitary/crewmates/*/sessions/`.
- Every crewmate, any provider, gets `<personal_instructions path="/Users/ed/.claude/CLAUDE.md">`. None gets `~/.claude/rules/*`, `~/.codex/AGENTS.md` or `~/.agents/AGENTS.md`. GAP is in none of the six logs.
- Crew skills: Claude crew get a staged `personal` plugin linking `~/.agents/skills` (244) and `~/.claude/skills` (12). Codex and Grok crew get an `<available_skills>` list with `SKILL.md` paths (149 entries, 78 `do-*`). Skills with `disable-model-invocation: true` are left out. Project skills win over personal ones.
- Precedence, quoted from the crew addendum: crew rules win on delivery, scope, safety, credentials, tools, approvals and unrelated work; the project's own instructions win on tests; personal instructions win on style and judgment otherwise.
- Crew tools have no question tool. Decisions go through `emit_card`. The host commits each turn and pull requests are squashed on merge.
- The first mate log has no personal instructions and no skills list. A runbook `guide.md` is its only door for GAP.
- Personal runbooks live in `~/Library/Application Support/infinitary/fleet/personal/runbooks/<id>/`. A change there reaches the first mate and crew with no prompt. A copy added through the first mate asks again on every update.
- A runbook `crew` part can be conditional: `"crew": [{"file": "crew.md", "when": {"kind": [...], "place": [...], "delivery": [...]}}]` (built-in `testing` and `delivery` runbooks).
- Built-in runbooks ship in `/Users/ed/Applications/Infinitary.app/Contents/Resources/app.asar` under `resources/runbooks/` (16 runbooks). Each can be switched off in Settings, or replaced by a copy that names it in `replaces`.
- Grok's Claude compatibility reads `~/.claude/CLAUDE.md` as well as `~/.claude/rules/*.md` (Ed confirmed).
- Infinitary cannot run Empryo as first mate or crew. It runs its own agent on a chosen model (subscriptions, Amazon Bedrock, or a Custom API server). Empryo can reach in only as an MCP integration.

## Decisions

1. Move GAP's Claude destination from `~/.claude/rules/global-agent-policy.md` to a `gap:begin`/`gap:end` block in `~/.claude/CLAUDE.md`, beside SoulStack's block. Sync removes the old rules file and records the removal in the ledger, so Claude Code does not load the policy twice. One copy then reaches Claude Code, Grok, and every Infinitary crewmate.
2. Recall follows in the same release: `GAP_POLICY_FILES` in `hooks/lib/learned-tail.ts:47-53` names `.claude/CLAUDE.md` instead of `.claude/rules/global-agent-policy.md`. The Recall memory pointer (`~/.claude/rules/memory.md`) must reach `~/.claude/CLAUDE.md` so crewmates see it.
3. New `infinitary` destination in `cmd/gap/harness.go`: `gap sync` owns `fleet/personal/runbooks/gap/` when its `runbook.json` has `"author": "GAP"`. Any other folder there is backed up and needs a terminal yes. Sync runs only when the Infinitary support folder exists.
4. The GAP runbook carries:
   - `guide.md` for the first mate: document updates (DOX, FOLDER.md, website), naming, commit conventions, repos (`master`, worktrees under `.worktrees/<name>`), plans and handoffs, todo.txt routes, reporting.
   - `crew.md` delivery bridge: maps GAP and DoSkills delivery steps onto Infinitary's flow (the host commits; do-commit push, roborev and PR steps yield to Infinitary delivery; "Next" menus become a card only when the card rules allow one).
   - No full policy copy. Crew already get it from `~/.claude/CLAUDE.md`.
5. Infinitary's built-in "Commit and PR naming" stays on and coexists for now. A separate spec decides whether GAP replaces it.
6. Plannotator's `~/.claude/rules/plannotator-inbox.md` is left alone.
7. Fold in the DOX tab's findings (tab "Docs update"): `cmd/gap/AGENTS.md` long lines and missing mcp and platform files, root `AGENTS.md` index gaps, `internal/find` docs, `TODO.md` drift, em dashes, Go comments.

## Phases

1. Policy move and Recall (decisions 1, 2). Touch `cmd/gap/harness.go:30`, `commands_test.go:164`, `main_test.go:827`, `uninstall_test.go:153`, `AGENTS.md:11`, `cmd/gap/AGENTS.md:71`, `global/AGENTS.md:11,18`, `README.md:282,570`, `docs/solutions/logic-errors/policy-link-relative-base.md:63`. Recall change ships in the Recall repo, then `gap update recall`.
2. Infinitary runbook destination (decisions 3, 4). New payload source in `global/infinitary/` (`runbook.json`, `guide.md`, `crew.md`). Proof: Settings, Runbooks, Yours lists GAP with its switch on; a new crewmate log shows `crew.md`; a first mate session shows `guide.md`.
3. DOX fold-in (decision 7). Starts after PR #215 (feat/local-vector-search) merges: #215 already touches `AGENTS.md`, `cmd/gap/AGENTS.md`, `commands_test.go`, `main_test.go`, `uninstall_test.go` and adds the `internal/find` docs. Phases 1 and 2 rebase onto #215 if it merges first. Order agreed with Clanker, the managing tab.

Proof for phases 1 and 2 follows the gotcha in Recall: never run a real `gap sync` with a temp HOME.

## Follow-ups outside this plan

- Spec which Infinitary built-in runbooks GAP replaces, switches off or keeps (decision 5).
- Audit the leftover hand-written rules in `~/.claude/rules/` (`codegraph.md`, `coding-guidelines.md`, `context7.md`, `handoff.md`, `version-control.md`). They were stowed from this repo and dropped in 184dcfdd. `version-control.md` contradicts GAP's worktree rule. None reach Infinitary crewmates.
- Empryo inside Infinitary: only possible as an MCP integration or as a feature request through Infinitary `/feedback`.

## Todo

2026-12-02 Move GAP Claude destination to a gap block in ~/.claude/CLAUDE.md and remove ~/.claude/rules/global-agent-policy.md +gap id:gap-inf-policy note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Recall: GAP_POLICY_FILES and memory pointer reach ~/.claude/CLAUDE.md +gap +recall id:gap-inf-recall dep:gap-inf-policy note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Add infinitary destination: gap sync owns fleet/personal/runbooks/gap with guide.md and crew.md +gap id:gap-inf-runbook dep:gap-inf-policy note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Fold Docs update tab DOX fixes into the Infinitary plan +gap id:gap-inf-dox note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Spec: which Infinitary built-in runbooks GAP replaces, switches off or keeps +gap id:gap-inf-builtins-spec note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
2026-12-02 Audit leftover ~/.claude/rules files (codegraph, coding-guidelines, context7, handoff, version-control) +gap id:gap-claude-rules-audit note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-02-infinitary-plan.md
