# How agents load GAP

Edit `global/AGENTS.md` in the GAP repository. After merging and pulling the change, run `gap sync` (install it once with `go install ./cmd/gap` from the repo root). It writes regular files, not symlinks. Do not use Stow.

- Claude reads `~/.claude/rules/global-agent-policy.md`. Do not also point `~/CLAUDE.md` here. An ancestor `CLAUDE.md` suppresses project `AGENTS.md`.
- Pi reads `~/.pi/agent/APPEND_SYSTEM.md`. Pi does not scan `rules/`. Do not add `SYSTEM.md`.
- OMP reads `~/.omp/agent/APPEND_SYSTEM.md`. Do not add `SYSTEM.md`.
- Codex gets `gap/global-agent-policy.md` from SessionStart and SubagentStart hooks in Codex home (`~/.codex` or `CODEX_HOME`). Old policy text in `AGENTS.md` can load twice. [Verify both hooks before removing the legacy copy](../../../README.md#set-up-codex-once-per-machine). Do not add `AGENTS.override.md`.
- Cursor reads `~/.cursor/rules/global-agent-policy.mdc`.
- Empryo reads `~/.empryo/EMPRYO.md`. Do not add a second copy elsewhere.
- jcode reads `~/.jcode/prompt-overlay.md` (`JCODE_HOME` when set).
- Grok loads `~/.claude/rules/*.md` when Claude compatibility is on. Do not add a second copy.

Pi packaging, themes, and footers stay in `~/.pi/agent/AGENTS.md`. Do not paste them here.
