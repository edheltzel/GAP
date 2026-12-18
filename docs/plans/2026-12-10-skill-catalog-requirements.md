# Skill Catalog Requirements

Source: Ed's hands-on TUI review on BigMac, 2026-12-10, and the follow-up brainstorm. Implementation detail lives in [the implementation plan](2026-12-10-skill-catalog-plan.md); this file states what to build.

[Short version](2026-12-10-skill-catalog-requirements.human.md). Proposed, not shipped. Reviewed against [directory updates](../../README.md#update-installed-skills-in-one-directory) on 2026-12-18.

## Goal

A user can see which skills every package ships and installs, from the CLI and the TUI, instantly and without a drift check. Drift becomes something the user runs on purpose, and its last result is remembered.

## In scope

- **`gap dr`**: alias of `gap doctor`.
- **Skill catalog cache**: for each package at its locked commit, every skill it ships, whether it is installed, its scope (global or project), and where it is installed.
- **Refresh rule**: any command that changes gap's state refreshes the cache: `gap sync`, `gap update`, `gap self-update`, `gap add`, `gap remove`, `gap restore`, `gap pin`, and any later command that changes the lock, the config, or the installed skills. A failed command must not publish a complete new snapshot. If some writes succeeded, invalidate affected entries rather than presenting old data as current.
- **`gap list -g`**: installed package IDs in the global scope.
- **`gap list -g -s <id>`**: every skill in that package, from the cache.
- **`gap list -p` / `gap list -p -s <id>`**: the same for the current project scope.
- **Reverse lookup `gap list -s <skill>`**: a skill name instead of a package ID shows which package ships it, its scope and where it is installed.
- **Available skills**: skills a package ships that the user's config leaves out are listed and marked `available`, not hidden.
- **Catalog diff on update**: `gap update` (and sync when a pin moves) prints skills added and removed per package, for example `do-skills: +do-tldr`.
- **TUI Items view**: reads the cache; opening the TUI runs no drift check.
- **TUI Drift view**: a new tab; the drift check runs only when the user starts it.
- **Saved drift result**: the last drift run is stored with its time; the Items view and `gap status` show it (for example, "drift checked 2h ago: 3 skills") without rerunning. Label this as a saved result, not a live health check. Preserve unrelated status checks.
- **Projects tab**: reads the same cache for project-scope skills.
- Docs for every new command and flag: README (also the website docs page), `cmd/gap/AGENTS.md`, `docs/tldr/gap.md`, man page.

## Directory updates and lock changes

- Catalog membership comes from registered packages, not everything in a directory. The directory modes from #255 (`--global`, `--project`, `--path`) do not turn standalone Git or skills.sh installs into packages. Successful adoption can add a package.
- Discovery and dry runs never write the catalog. After apply, refresh affected managed entries, including adoption. Respect `--no-lock`: do not read or write locks even to refresh. Mark affected entries stale when their installed version cannot be established.
- A pin change alone does not install skills. Distinguish what the new pin ships from the last recorded installation. If local evidence is missing, show unknown or stale and suggest `gap sync`. Never present a pending install as complete.

## Out of scope

- Changing how drift is computed.
- Changing what `gap sync` installs.
- Network fetches to build the cache; it is built from the local store and lock only.

## Success

- After `gap add`, `gap remove`, `gap restore`, `gap pin`, `gap sync`, `gap update` or `gap self-update`, `gap list -g -s <id>` reflects recorded installs or explicitly reports missing or stale data. Project changes follow the same rule with `-p`.
- `gap list -g -s do-skills` lists every skill at the locked revision (89 at the original review), marking any the config leaves out as `available`, and runs no store or drift check.
- `gap list -s do-tldr` names `do-skills`, its scope and its install path.
- `gap update` that moves a pin prints the added and removed skills for that package.
- A cache whose commit or tree no longer matches the lock reads as stale ("run gap sync"), never as current.
- Opening the TUI calls no drift check; time from launch to a full Items view on BigMac (15 packages, 5 runs, median) is lower than before.
- The Drift view runs only on demand; after a run, Items and `gap status` show its time and count. Proposed: where drift applies, `gap status` exits 1 on drift, stale or never-checked results and preserves other failures. A crew run without applicable checks still succeeds.
- `gap dr` behaves exactly like `gap doctor`.

## Constraints

- Cache validity is tied to the package source, lock commit and tree, effective configuration and scope, including the project root and current `when.files` matches. A changed match affects eligibility, not recorded ownership.
- Each phase is built test first and ships as its own PR.

## Decisions

- All five brainstorm ideas are in this round (Ed, 2026-12-10).
- Anything that changes gap's state refreshes the cache (Ed, 2026-12-10).
- Project scope (`-p`) ships in this round, not later.

## Todo

(B) 2026-12-10 Alias gap doctor as gap dr +gap id:gap-doctor-alias note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 Cache scoped package skills after state changes +gap id:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md due:2026-12-10
(B) 2026-12-10 Mark excluded skills available +gap id:gap-catalog-available dep:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 Show pin skill diffs on update and sync +gap id:gap-catalog-diff dep:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 List global packages and skills with -g and -s +gap id:gap-list-scope-skills dep:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 Reverse lookup of skill owners +gap id:gap-list-skill-lookup dep:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 Read scoped skills in list -p and Projects +gap id:gap-catalog-project dep:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 Load Items from cache and run Drift manually +gap id:gap-tui-drift-view dep:gap-skill-catalog note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
(B) 2026-12-10 Show saved drift in Items and status +gap id:gap-drift-saved dep:gap-tui-drift-view note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-10-skill-catalog-plan.md
