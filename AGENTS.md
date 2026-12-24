# AGENTS.md

This repo publishes GAP, the global agent policy. `global/AGENTS.md` is that contract. Depth docs live in `global/docs/agents/`. `global/AGENTS.md` is the published policy, not a DOX child. Do not add repo workflow to it.

This file covers how to change the repo. Shared behavior rules are in `global/AGENTS.md`. DOX rules are in `global/docs/agents/dox.md`. Before editing, read this file, then every AGENTS.md on the path to the files you touch. Closer docs win on local detail. No child may weaken DOX.

## Publish

Machine `gap sync` writes `global/AGENTS.md` between `<!-- gap:begin -->` and `<!-- gap:end -->` in the files these harnesses already read, publishes each `global/commands/*.md` unchanged into the command files those harnesses already load, then installs and checks the components pinned in `gap.toml` / `gap.lock`. Before writing, it previews those groups and, on a terminal, asks which to sync (`--only`, `--skip`, `--yes` for scripts). Pins live in `~/.gap/store/<id>/<commit>`. `gap status` prints drift and writes nothing. `gap restore [id]` puts component skills back to the lock. Pin commands and their locks: [Commands](README.md#commands). Sync steps, the ledger, and backups are in `cmd/gap/AGENTS.md`; skill adoption and drift choices are in [Manage skills](README.md#manage-skills). Installation and retained checkout requirements: [Install `gap`](README.md#install-gap).

- `~/.claude/rules/global-agent-policy.md`
- `~/.pi/agent/APPEND_SYSTEM.md`
- `~/.omp/agent/APPEND_SYSTEM.md`
- `~/.codex/gap/global-agent-policy.md` (`CODEX_HOME` when set). SessionStart and SubagentStart hooks print that file. Sync leaves old policy text in `~/.codex/AGENTS.md`, so Codex loads the policy twice until `gap sync --remove-codex-legacy`. Run the flag only after both hooks are trusted in `/hooks`; it refuses unless both were in `hooks.json` before that run. Empty `CODEX_HOME` means unset. A relative `CODEX_HOME` is refused.
- `~/.cursor/rules/global-agent-policy.mdc`
- `~/.empryo/EMPRYO.md`. Empryo loads it into every tab. SoulStack keeps its own marked block there, so the first sync is a foreign-file splice and needs a terminal yes.
- `~/.jcode/prompt-overlay.md` (`$JCODE_HOME/prompt-overlay.md` when set). jcode reads it into every new session. Unlike `CODEX_HOME`, a set but empty `JCODE_HOME` is refused: jcode would read the overlay from its working folder. A relative `JCODE_HOME` is refused.
- `~/.omp/agent/commands/<name>.md` for each `global/commands/<name>.md`
- `~/.claude/commands/<name>.md` for the same file. Claude Code loads that directory as user slash commands. `$ARGUMENTS` and `argument-hint` are Claude's own syntax, so the file is copied unchanged.
- `~/.pi/agent/prompts/<name>.md` for the same file. Pi loads that directory as prompt templates and expands `$ARGUMENTS` (proved 2026-11-12 with a probe template under Pi 1.5.2).

The destinations come from the `harnesses` table in `cmd/gap/harness.go`. Codex, Cursor, Empryo, and jcode have no command destination: Codex 0.167 no longer reads custom prompts, and the others' command folders are unproven.

The CLI writes regular files. Do not symlink those paths. Do not add Stow. Publish only from the primary branch (`origin/HEAD`, `master` here), in the main checkout or a worktree, not from another branch. Sync writes the policy between `<!-- gap:begin -->` and `<!-- gap:end -->`. A file that already has those markers is updated in place. Only the block changes, and the rest stays byte for byte. A foreign policy file with no markers stays unless a terminal answers yes. Yes backs that file up under `~/.gap/backups/` and appends the block, so the harness keeps loading the rest. No prompt leaves that file alone and the other destinations still publish. A symlink is still moved aside after a yes. That harness stops loading the old target. The backup keeps those bytes only. Command files are whole-file copies. A foreign command file is replaced after a yes. That harness stops loading the old file. The backup keeps the bytes only. Empty `CODEX_HOME` means unset. A relative `CODEX_HOME` is refused. Grok already loads `~/.claude/rules/global-agent-policy.md` when Claude compatibility is on. Confirm with `grok inspect` before adding a Grok destination. A second copy loads the policy twice. The human note is in `README.md`.
Do not point `~/CLAUDE.md` at the shared file. An ancestor `CLAUDE.md` suppresses that project's `AGENTS.md`.

After a shared markdown change is merged and pulled, run `gap sync`. The merge gate is described in [Merge the change](README.md#step-2-merge-the-change). A copy is stale until that command runs.

## Edit

- Change a shared rule in `global/`, then sync. Do not paste the rule into a harness home by hand. A rule that is one person's choice goes in that person's `~/.config/gap/policy/`, never in `global/`.
- Add a harness destination in `cmd/gap/harness.go` only when that harness actually loads the path. Sync writes that payload. If nothing reads it, the copy is dead.
- A package describes itself with a `gap-utility.toml` in its own repo; a user adds one with `gap add` into `~/.config/gap/`, never into this repo's `gap.toml`. Contract: [Publish a package](README.md#publish-a-package).
- Skill source lives in its component repo, not here. Change a `do-*` skill in Do-Skills, then move the pin with `gap update do-skills` and commit `gap.lock`. Installation selection is in [Manage skills](README.md#manage-skills).
- `docs/solutions/` holds documented solutions to past problems, by category, with YAML frontmatter (`module`, `tags`, `problem_type`). `CONCEPTS.md` is the shared domain vocabulary. Relevant when implementing or debugging in a documented area, or when a domain word is unclear.
- The required Go version is declared in [go.mod](go.mod). `gap.toml` and `gap.lock` are parsed by the TOML subset in `internal/tomlsubset` (wrapped by `cmd/gap/toml.go`, which also writes `gap.lock`); `internal/templatecheck` uses the same reader for the starter's TOML. Dependencies are declared in [go.mod](go.mod). Runtime installation requirements are in [Manage skills](README.md#manage-skills). `go test ./...` is the self-test.
- `README.md` and `CONCEPTS.md` are also the website's docs pages (`/docs/`, `/docs/concepts/`), built from `site/`. A heading rename moves its anchor; follow `site/AGENTS.md` for the redirects and landing links that use it.

## Child DOX Index

- `cmd/gap/AGENTS.md`: how `gap sync` publishes, installs, migrates, and checks drift. Parent keeps the destination list and the publish limits in Publish.
- `docs/plans/AGENTS.md`: plans, requirements, and handoffs.
- `site/AGENTS.md`: the website (landing page and docs, Nimbus on Astro) and its Cloudflare Pages deploy. Node tooling stays inside `site/`.
- `templates/AGENTS.md`: the starter personal config `gap policy init` copies. Its files are inert data, never policy, and pass `scripts/template-privacy.sh` before any push.

Not indexed as DOX children: `global/AGENTS.md` (published policy), `docs/solutions/` (frontmatter contract stays in Edit), `scripts/` (the installer downloads the release binary; `--source` or `GAP_FROM_SOURCE=1` builds from source instead), `internal/find/` (owned by `cmd/gap/AGENTS.md`, see `find.go`), `internal/templatecheck/` (owned by `cmd/gap/AGENTS.md`, see `policy_personal.go`), `internal/tomlsubset/` (owned by `cmd/gap/AGENTS.md`, see `toml.go`).
