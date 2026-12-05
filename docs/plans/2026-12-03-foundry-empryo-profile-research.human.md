Summary: Foundry is already a strong home repo and Empryo loads its AGENTS.md when opened there. Em-dash style is a confirmed mismatch; absent FOLDER.md, handoff, and worktree paths are unverified because their creation rules are conditional and no trigger is evidenced. No Empryo profile is set as default. A profile complements Foundry and GAP sync, but does not replace the repo map or configure commands, hooks, or MCP.

# Foundry + Empryo profile: human summary

| Question | Verdict | Evidence |
|---|---|---|
| 1. GAP compliance | Partly | `Foundry/AGENTS.md` has a clear home-repo contract and `master` is the default branch. Em dashes remain in tracked notes. `todo.txt` and `~/todo.txt` route are present. `FOLDER.md`, handoff path and `.worktrees/` are absent, but whether their creation is required is unverified because the cited evidence shows no qualifying code change, handoff, or parallel/isolated task. |
| 2. Profile conversion | Easy for tab behavior, incomplete as a home-repo replacement | Profiles support model, mode, effort, tools, skills, routing, features and instructions. No profile fields for commands, hooks or MCP. |
| 3. Automatic load | Instructions yes, default profile no | Global `~/.empryo/config.json` enables `AGENTS.md`; Foundry has no `defaultProfile` in `.empryo/config.json`, and the global config has no `defaultProfile`. |
| 4. Home repo pattern | Foundry already matches it; GAP + profile help | Foundry points to project repos; `gap sync` distributes policy/skills; a profile adds tab setup. None makes external Foundry instructions a documented profile include. |

- **GAP score:** 4 followed, 1 partly, 1 not followed, 3 unverified across the nine requested checks.
- **Instructions:** Starting Empryo in Foundry is the proven way to load `Foundry/AGENTS.md`; global config has `instructionFiles: ["empryo", "codex"]`.
- **Profile shape:** Save under `.empryo/agents/` for project scope or `~/.empryo/agents/` globally. Real local example: `~/.empryo/agents/pstack/poteto.md`.
- **Profile does not absorb:** Commands, Empryo/Git hooks, MCP servers, or the home repo's pointer list.
- **Foundry vs AI Hero:** Foundry follows the pattern closely. Its distinctive choice is to keep shared rules and skills in GAP rather than copy them into the home repo.
- **5 article takeaways:** One versioned home for shared skills/rules/docs; start sessions there; keep project specifics in each repo; inventory before moving and preserve secrets; use repo worktrees and progressive disclosure as scale grows.
- **Risks:** A global default profile affects every new tab; profile-to-external-AGENTS loading is not documented; GAP sync does not publish Empryo custom commands.

## Rescored 2026-12-04

- FOLDER.md files: Not → Unverified. No qualifying code change or request to create one is evidenced.
- Worktrees under `.worktrees/`: Partly → Unverified. No applicable parallel or isolated task is evidenced.
- `docs/plans/handoffs`: Not → Unverified. The cited evidence says no handoff or resume point exists; GAP requires the directory when writing one.

Full evidence and citations: `docs/plans/2026-12-03-foundry-empryo-profile-research.md`.
