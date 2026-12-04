# gap list config source + reply style

| # | What you get | Owner | Status |
| --- | --- | --- | --- |
| 1 | `gap list` shows which file each package lives in, and which file overrides it | this tab | shipped in #220 (source values `default` / `user`, no `added by` column) |
| 2 | One GAP rule: replies lead with the answer, tables over prose, visuals | GongShow | shipped in #223 and synced |

```mermaid
flowchart LR
  A["GAP checkout gap.toml (shipped)"] --> B["~/.config/gap/gap.toml (gap add)"] --> C["project .gap/gap.toml (overrides only)"] --> L["gap list: config column"]
```

What shipped (#220):

| id | config | source | ref |
| --- | --- | --- | --- |
| util | ~/.config/gap/gap.toml (+ ./.gap/gap.toml) | user | main |

- Source values are `default` and `user` everywhere: table, pipe, JSON, MCP.
- Overrides show in the table, JSON, and MCP. Piped `CONFIG` holds only the full declaring path.

## Todo
x 2026-12-03 2026-12-03 Rename distro to default and show each package's config file in gap list (table, pipe, JSON, MCP), rebased on #219 in .worktrees/default-config-r, tests green, PR open awaiting review +gap id:gap-list-config-path note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-03-gap-list-config-and-replies-plan.md pr:https://github.com/edheltzel/GAP/pull/220
x 2026-12-04 2026-12-03 Add a Replies rule to global/AGENTS.md plus global/docs/agents/replies.md, then gap sync +gap id:gap-replies-rule note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-03-gap-list-config-and-replies-plan.md pr:https://github.com/edheltzel/GAP/pull/223
