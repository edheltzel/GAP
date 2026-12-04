# GAP list config source and reply style plan

Two items, planned with the Ringo tab. Item 1 is from Ed and shipped in #220. Item 2 was Ringo's proposal and shipped in #223. Both are done; the sections below each item's outcome are the original plan, kept as a record.

## Outcome (2026-12-03)

Item 1 shipped in #220 with a changed design: the `source` column stays, and its values are `default` and `user` in the table, pipe, JSON, and MCP (`distro` was renamed to `default`, not relabeled `gap`/`you`). A package is declared only in the GAP checkout `gap.toml` (default) or `~/.config/gap/gap.toml` (user, including project-scope adds); the project `.gap/gap.toml` and profiles can only override, and an override file is listed only when it changes the merged package. The terminal table, JSON, and MCP show override paths; piped `CONFIG` holds only the absolute declaring path. The Design below is the original plan.

## Item 1: `gap list` shows where each package is configured

### Goal
Every `gap list` row names the file that declares the package and any file that overrides it, so a user knows which file to edit, `gap remove`, or `gap enable` against.

### Now (read 2026-12-03)
- `listCmd` (cmd/gap/cli.go:606) calls `listUtilities` (cmd/gap/utility.go:676), which builds rows from `registeredRows` (cmd/gap/inventory.go:85) and prints `id, source, repo, ref, commit, hooks` in `printList` (utility.go:694).
- `source` is only `distro` or `user` (inventory.go:105-107). No path is shown.
- Config layers, in merge order:
  1. Shipped distro: `<GAP checkout>/gap.toml` (`readDistro`, components.go:67), lock `<GAP checkout>/gap.lock`.
  2. User layer: `~/.config/gap/gap.toml` (`userConfigFile`, utility.go:43), lock `~/.config/gap/gap.lock`. `gap add` writes here by default (add.go:1017).
  3. Project layer: `<project>/.gap/gap.toml` (`projectConfigFile`, utility.go:47). `gap add` with project scope registers the package in the user file and records the project selection here (add.go:1019); `gap init` creates it; it cannot declare a package, and it can set `enabled`, `ref`, `load`, `when.files`.
- `gap list` reads layers 1 and 2 only (`registeredPins`, components.go:810). The project layer is merged by `inventoryFor` (inventory.go:162) and the MCP `configLayers` (mcp_server_config.go:41), not by list.

### Design
- Track provenance during merge: `mergeOverrideText` (override.go:94) already receives `path`. Record on `component` the declaring file (`ConfigPath`, first file that creates `[components.<id>]`) and the overriding files (`OverridePaths`, later files that change a key for that id). Distro components get the checkout `gap.toml` path from `readDistro`.
- Add `Config` and `Overrides` to `itemRow` (inventory.go:11), filled in `registeredRowsFor`.
- `gap list` reads the project layer of the invoking project (`invokingProjectRoot`, components.go:863) so project overrides show up on the user-declared rows. Rows are not hidden: a package disabled by the project still lists, marked by its override.
- Terminal table: new `config` column after `id`. Show the declaring path with `~` for home and `./.gap/gap.toml` for the current project; append `(+ ./.gap/gap.toml)` when another file overrides it.
- Rename the `source` column (Ed, 2026-12-03: `distro` is misleading). `distro` is GAP-internal vocabulary (CONCEPTS.md#distro), and next to `repo` it reads like "where the code comes from". In the terminal table and the TUI, the header becomes `added by` with values `gap` (shipped in the GAP checkout's `gap.toml`) and `you` (`gap add`, user or project file). The `config` path says which file to edit, so the column only answers who owns it.
- Keep machine contracts stable (as shipped, the values became `default`/`user` everywhere): piped `SOURCE` values and the JSON/MCP `source` field stay machine values; scripts and agents read those. `itemRow.Source` and `user()` stay as they are; only the display label maps.
- Piped output: add a `CONFIG` column at the end so existing scripts that read fixed columns keep working. Full absolute paths in pipes.
- Agent JSON (`listPackage`, axi.go:549): add `config` (string) and `overrides` (array). Update the MCP `list` schema in mcp_server_schemas.go and its reviewed-spec test, and `packageRows` (mcp_server_snapshot.go:85) so MCP and CLI agree.
- TUI packages tab: show the same path in the row detail, not as a new column (width).

### Steps
1. Reproduce: in a temp HOME with a distro package, a `gap add` user package, and a project-scope `gap add` in a test repo, run `gap list`; record that no path shows and whether the project package is missing.
2. Provenance in merge (override.go, components.go) with tests in override/components tests.
3. Rows, table, pipe, JSON (inventory.go, utility.go, axi.go).
4. MCP schema and parity (mcp_server_schemas.go, mcp_server_snapshot.go, mcp_server_reads_test.go).
5. TUI row detail (tui_view.go), with the `added by` label wherever the TUI shows Source.
6. Docs: README `gap list` section and Manage skills, CONCEPTS.md if "config layer" is new vocabulary, `cmd/gap/AGENTS.md`, site docs per site/AGENTS.md, man/tldr examples.
7. Prove: rerun step 1 in the real binary (`go install ./cmd/gap`), terminal and piped; `go test ./...`.

### Risks
- Pipe consumers: CONFIG appended last and SOURCE values unchanged, checked by a test on the header line and a row.
- README and the TUI docs say "source" and "distro" (README Items, `x` key): update the user-facing words, keep CONCEPTS.md#distro for the repo's own vocabulary.
- Long paths widen the terminal table: `~` and `./` shortening, truncation from the left if the frame overflows.
- Reading the project layer in list could fail on a malformed `.gap/gap.toml`: show the error with that path, same as `gap status`.
- Review note from Ringo: the label must point to the file to edit; `gap add` writes to `~/.config/gap/` (or the project `.gap/gap.toml`), never to the GAP repo `gap.toml` (root AGENTS.md, Edit).

### Open questions for Ed
- Should the distro path show the GAP checkout path, or a fixed label `GAP distro (gap.toml)` since users should not edit it?

## Item 2: reply style rule (shipped in #223)

Shipped as a Style line in `global/AGENTS.md` (TL;DR only when needed, answer, support, next-step questions) and `global/docs/agents/replies.md`, then `gap sync --only policy`. The Now, Design, Steps, and Proposed text below are the original plan, kept as a record.

### Goal
Agent replies lead with the answer, use bullets or tables over prose, add visuals when they help, and skip filler, in every harness GAP publishes to.

### Now
- No GAP rule covers reply shape. Only plans get a visual `.human.md` (global/docs/agents/plans.md).
- "Plain words, short, show don't tell" lives only in SoulStack's block in `~/.empryo/EMPRYO.md`, which only Empryo loads.

### Design
- One short "Replies" bullet in `global/AGENTS.md` under Work, linking a depth doc.
- New `global/docs/agents/replies.md`: lead with the answer, bullets or tables over prose, visuals when they help, no filler, say what was checked.
- After merge and pull: `gap sync` so every harness gets it.

### Proposed text (for Ed to approve)
`global/AGENTS.md` bullet under Work:

> - Reply short and visual: the answer first, then bullets or a table. No filler, no restating the question, no process narration. Details: [replies.md](docs/agents/replies.md).

`global/docs/agents/replies.md`:

> # Replies
>
> Replies drift long. Keep each one short enough to read at a glance.
>
> ## Rules
>
> - Lead with the answer or the result. A question gets the answer in 1 to 5 lines.
> - Bullets or a table over paragraphs. One fact per line.
> - Show when it helps: a table, a diagram, a screenshot, a before and after.
> - Cite `path:line` instead of quoting code.
> - Cut filler: no greeting, no restating the ask, no process story, no offers.
> - Say what was checked and what was not done, one line each.
>
> ## Done
>
> The reader gets the answer from the first line, and nothing in the reply could be cut without losing a fact.

### Steps
1. Ed approves the rule text.
2. Ringo writes `global/AGENTS.md` bullet and `replies.md`.
3. Merge, pull, `gap sync`; confirm the block in each destination with `gap status`.

## Todo
x 2026-12-03 2026-12-03 Rename distro to default and show each package's config file in gap list (table, pipe, JSON, MCP), rebased on #219 in .worktrees/default-config-r, tests green, PR open awaiting review +gap id:gap-list-config-path note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-03-gap-list-config-and-replies-plan.md pr:https://github.com/edheltzel/GAP/pull/220
x 2026-12-04 2026-12-03 Add a Replies rule to global/AGENTS.md plus global/docs/agents/replies.md, then gap sync +gap id:gap-replies-rule note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-03-gap-list-config-and-replies-plan.md pr:https://github.com/edheltzel/GAP/pull/223
