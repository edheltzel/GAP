Summary: Foundry mostly follows GAP's intent as a home repo. Em dashes in tracked notes are a confirmed mismatch; absent FOLDER.md, handoff, and worktree paths are unverified because their creation rules are conditional and no trigger is evidenced. Empryo can load Foundry's instructions automatically when opened there, while a profile adds reusable tab behavior; there is no configured default profile today. GAP sync plus a profile covers much of the setup, but does not turn the profile into a remote home-repo loader or absorb commands, hooks, or MCP configuration.

# Foundry and Empryo profile research

As of 2026-12-03. Read-only inspection of `/Users/ed/Developer/Foundry`, GAP policy, local Empryo config and public Empryo and AI Hero docs. No changes were made in either inspected repository or under `~/.empryo`.

## 1. Does Foundry follow GAP?

| Rule | Score | Evidence |
|---|---|---|
| AGENTS.md / DOX chain | Partly | Foundry has a root `AGENTS.md` that explains scope and links folder guidance, but no child `AGENTS.md` or Child DOX Index is present (`Foundry/AGENTS.md:1-43`; file inventory). GAP expects parent/child ownership and refreshed indexes (`GAP/global/docs/agents/dox.md:9-17, 37-47`). |
| FOLDER.md files | Unverified | Foundry has no `FOLDER.md`. It has `docs/folder-doc.md`, a generic template, and `docs/self-updating-docs.md` says to create one only after code was changed in that folder, unless asked (`Foundry/docs/self-updating-docs.md:5-7`). GAP likewise requires creation only after a code change in that folder or when asked (`GAP/global/docs/agents/folder-docs.md:1-3`); the inspected evidence does not show a qualifying change or request. |
| Project todo and home route | Followed | Foundry has a project `todo.txt` (`Foundry/todo.txt:1-6`), and `/Users/ed/todo.txt:11` routes `+foundry` to `/Users/ed/Developer/Foundry/todo.txt`. The local instructions describe this split (`Foundry/AGENTS.md:17-19`). |
| Default branch | Followed | Current branch and `origin/HEAD` both resolve to `master`; only `master` is listed. GAP requires `master` (`GAP/global/AGENTS.md:45`). |
| Worktrees under `.worktrees/` | Unverified | No worktree is currently present and no `.worktrees/` directory exists. GAP requires worktrees for parallel or isolated work (`GAP/global/docs/agents/vcs-project-wins.md:5-8`), but the inspected evidence does not establish an applicable parallel or isolated task. |
| `docs/plans/handoffs` | Unverified | No `docs/plans/` or handoffs directory exists. GAP says to create the default `docs/plans/handoffs/` location before writing a handoff (`GAP/global/docs/agents/handoffs.md:5-10`); the inspected evidence reports no handoff to write and no resume point, so absence alone does not establish a violation (`Foundry/regroup/2026-11-18-regroup-foundry.md:4`). |
| No code comments | Followed | Tracked code is just `bin/foundry-check`; it has a shebang and module docstring, but no inline comment tokens. The root policy forbids code comments (`GAP/global/AGENTS.md:40`; `GAP/global/docs/agents/comments.md:5-12`). |
| No conflicting CLAUDE.md | Followed | `Foundry/CLAUDE.md:1` contains only `@AGENTS.md`, so it forwards to the same project instructions rather than conflicting. GAP warns against ancestor pointers that suppress project AGENTS (`GAP/global/AGENTS.md:11,25`). |
| No em dashes | Not | Tracked `regroup/2026-11-18-regroup-foundry.md:8-20,28-30` uses em dashes repeatedly; tracked `.codegraph/.gitignore:1-3` also uses them. GAP says to use a plain hyphen (`GAP/global/AGENTS.md:25`). |

Foundry's Git pre-commit hook invokes `bin/foundry-check`, which warns about pointer problems and never blocks commits (`.git/hooks/pre-commit`; `Foundry/AGENTS.md:21-23`; `Foundry/bin/foundry-check:58-64`). This is useful repo-specific wiring, not proof of a GAP-wide hook.

## 2. How easy is a Foundry Empryo profile?

**Easy for tab defaults and behavior, incomplete as a replacement for the home repo.** Empryo profiles are custom agent Markdown files with frontmatter and an instruction body. Supported profile fields include `model`, `forgeMode`, `effort`, `tools` / `disallowedTools`, `skills`, `routing`, and `features` (`https://empryo.com/docs/tools/profiles`). Profile files go in `.empryo/agents/` or `~/.empryo/agents/`; project profiles win over global profiles. Real examples include `/Users/ed/.empryo/agents/pstack/poteto.md:1-12` (profile with `effort`, `skills`, instructions) and `how-explorer.md:1-12` (read-only specialist with tools allow-list). No `agents/` directory or profile is present in Foundry's `.empryo` tree or GAP's `.empryo` tree.

| Foundry part | Profile fit |
|---|---|
| Home-repo instructions and project pointers | Profile body can state workflow, but profile is not an external AGENTS file loader. Better: start Empryo in Foundry and let its project instructions load. |
| Shared skills | `skills: [...]` can load selected installed skill names into the tab. Foundry itself says it stores no skills; GAP installs shared skills (`Foundry/AGENTS.md:9-11`; `GAP/global/AGENTS.md:34`). Empryo skill lookup includes `~/.agents/skills` (`https://empryo.com/docs/tools/skills`). |
| Commands | No profile field. GAP's slash-command publishing targets Claude, OMP and Pi, not Empryo (`GAP/AGENTS.md:18-22`). A profile's instructions can tell the agent to use a command, but cannot register it. |
| Hooks | No profile field. Empryo hooks are configured in `.empryo/config.json` / `.empryo/hooks.json`, or supported Claude/Codex hook files (`https://empryo.com/docs/tools/hooks`). Foundry's only identified hook is a Git pre-commit hook, not an Empryo hook. |
| Agents | A profile is itself a custom agent with tab settings, and a profile can also be delegated as a specialist. Foundry's `AGENTS.md` is project instruction, not a collection of Empryo agent definitions (`https://empryo.com/docs/tools/agents`, `https://empryo.com/docs/tools/profiles`). |
| MCP | No profile field. MCP servers belong in global or project Empryo config (`~/.empryo/config.json` currently has `mcpServers` at lines 75 onward; `https://empryo.com/docs/reference/configuration`). |
| Model, mode, effort, tools, routing, features | Direct fit via profile frontmatter. |

A profile body could name `/Users/ed/Developer/Foundry/AGENTS.md` and instruct the model to read it, but that is a prompt convention, not a documented external-file include feature. The durable, automatic path is to open Foundry as the active project.

## 3. Can a profile load automatically and make a session follow Foundry?

**Profiles can load by default, but no default profile is configured. Foundry's instructions already load automatically when the project is opened.** The global `/Users/ed/.empryo/config.json:71-74` enables `instructionFiles: ["empryo", "codex"]`, and its `mcpServers` begins at line 75. Empryo documents `codex` as the switch for reading `AGENTS.md`; its default project instruction is otherwise `EMPRYO.md` (`https://empryo.com/docs/context/prompt-system#project-instructions`). Foundry's `.empryo/config.json:1-4` only sets `defaultForgeMode` and `projectsLayout`; it has no `defaultProfile`. The global config has `defaultForgeMode` at line 288 but no `defaultProfile` key. GAP's project config also has no `defaultProfile` (`GAP/.empryo/config.json:1-21`).

The docs prove that `defaultProfile` in global config applies to every new tab, project `.empryo/config.json` can override it, and `empryo --profile <name>` / `/profile default <name>` can select one (`https://empryo.com/docs/tools/profiles`, `https://empryo.com/docs/reference/configuration`). A session launched in Foundry can therefore use its already-loaded `AGENTS.md`, and a profile can provide additional reusable settings. The profile does not automatically point to another repo's AGENTS.md: the docs describe the profile's own instruction body and project instructions from the active project, not an external path field. Explicitly instructing a profile to read Foundry by absolute path is possible in principle but not documented as guaranteed instruction loading.

## 4. Matt Pocock's home repo pattern

The article's key points (`https://www.aihero.dev/the-home-repo-pattern`):

1. Keep shared skills, `AGENTS.md`, and cross-project docs in one versioned home repo.
2. Start agents in that repo; use its `AGENTS.md` as a navigation map to repositories already on disk or clone them when absent.
3. Keep repo-specific instructions, code, build commands, history, and issue trackers in their own repositories.
4. Inventory and classify material before moving it; keep secrets where they are, and get approval before changes.
5. Use per-repo worktrees for parallel feature work; plain path pointers often suffice instead of submodules, with progressive disclosure as repo count grows.

Foundry is a close match: its root says it is the home repo, tells sessions to start there, says it only points at projects, and lists full paths and clone remotes (`Foundry/AGENTS.md:1-5,25-42`; `Foundry/README.md:12-19,37-45`). It is more intentionally separated from shared rules and skills: those come from GAP, not Foundry (`Foundry/AGENTS.md:9-11`). GAP `gap sync` publishes shared rules and installs pinned skills (`GAP/AGENTS.md:9,31-36`), while an Empryo profile can supply model/mode/tools/routing/feature defaults. Together they cover versioned navigation, shared policy and skills, and per-tab configuration. They do not by themselves supply profile-specific commands, hooks or MCP servers, nor a documented external-home-repo include. A project-local profile or global default also needs an explicit profile definition and selection/default setting.

## Verdicts

1. **GAP compliance:** Partly. Most home-repo and routing foundations are in place; handoff/FOLDER conventions, em-dash style, and an actual worktree layout are gaps or unproven.
2. **Profile conversion:** Easy for model, mode, effort, tools, selected skills, routing, features and tab instructions; not a complete container for commands, hooks, MCP, or Foundry's repo pointers.
3. **Automatic loading:** Foundry's AGENTS.md is already loaded when Foundry is the active project because global Empryo config enables `codex`; no default profile is set. A profile can be made default, but direct external-repo instruction loading is unproven.
4. **Home repo fit:** Strong fit already. `gap sync` plus a profile covers shared policy/skills plus tab setup, but does not replace Foundry or automatically bundle every Empryo integration.

## Rescored 2026-12-04

- FOLDER.md files: Not → Unverified. GAP and Foundry require creating the file only after a qualifying code change in that folder or when asked; the inspected files do not establish either trigger.
- Worktrees under `.worktrees/`: Partly → Unverified. The directory is absent, but no applicable parallel or isolated task is evidenced.
- `docs/plans/handoffs`: Not → Unverified. The directory is absent, but GAP requires creating it when a handoff is written; the inspected evidence says there was no handoff or resume point.

Revised GAP score: 4 followed, 1 partly, 1 not followed, 3 unverified across nine checks.

Biggest risks or blockers:
- A default profile affects all new tabs and can change permission mode; review the profile and use project scope if global behavior is not intended (`https://empryo.com/docs/tools/profiles`).
- Instructions in an external Foundry path are not a documented profile include; launching from Foundry is the proven path.
- GAP's Empryo sync destination is policy only, not custom command publication; do not assume `gap sync` installs Foundry-specific Empryo hooks, agents or MCP servers (`GAP/AGENTS.md:22`).
