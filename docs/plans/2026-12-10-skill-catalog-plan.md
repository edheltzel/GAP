# Skill Catalog Implementation Plan

[Requirements](2026-12-10-skill-catalog-requirements.md) | [Overview](2026-12-10-skill-catalog-plan.human.md)

Ed's December 10 review on BigMac exposed a delay: the TUI can show packages quickly but must wait for drift checks to populate skills. As of December 18, [loadTUIItems](../../cmd/gap/tui_model.go) still calls [inventory](../../cmd/gap/inventory.go). Startup also schedules status separately. [listUtilities](../../cmd/gap/utility.go) reports packages, not their skills. [Directory updates](../../README.md#update-installed-skills-in-one-directory) shipped in #255, not the catalog.

All five phases are proposed. Write failing tests first and ship each phase separately. Include help and behavior docs with the change they describe.

## 1. Doctor alias

Add `dr` to `doctorCmd` in [cli.go](../../cmd/gap/cli.go). Test identical output and exit status for success and failure, plus alias discovery in `gap axi describe`.

## 2. Catalog and pin differences

Write a versioned `~/.gap/state/catalog.json` atomically under a writer lock. In a new catalog module, key entries by scope (global or canonical project root) and package ID. Record source, ref, commit, tree, effective selection fingerprint, timestamp and skills. Keep the shipped set separate from recorded installs:

- Enumerate the full locked manifest or discovered skill set before filtering. Compare with [applyManifest and selectedEntries](../../cmd/gap/components.go) and installation records. Keep source name, renamed destination, paths, load scope, category when present and installed revision. Mark excluded skills `available`, not selected-but-missing skills. Preserve packages without skills.
- Validate against configuration, lock metadata and current `when.files` match outcomes at the project root. Fingerprint those outcomes separately from installation records. Test creating and removing `astro.config.*` matches without changing config or lock: invalidate selection but retain recorded copies. Never fetch, verify stores or count drift on read. With no usable snapshot, show “not cached, run gap sync”. Label old rows stale with the same remedy. Do not substitute another project's rows.
- Refresh after sync, update, self-update, add, remove, restore, pin and any other config, lock or installation mutation, including TUI edits. Reuse locally resolved data. Remove obsolete entries. Invalidate other affected scopes if they cannot be rebuilt. Preserve untouched scopes on partial sync. A pin without a local manifest leaves stale data, not invented installs.
- For #255 directory apply, use actual managed outcomes, including adoption. Do not register external skills from their names. Discovery and dry runs leave bytes unchanged. With `--no-lock`, invalidate affected managed entries without touching locks. On partial failure keep the previous snapshot and flag affected entries stale separately. Test mixed success with a nonzero exit, failure before writes and interrupted publication.
- Compare old and new shipped sets per package when update or sync observes a moved pin. Print additions and removals once, even when update calls sync. Keep the prior comparison baseline across pin-only refreshes until reported. Test a configuration-only change (no diff) and missing baseline (unknown, not all added).

Test each writer, selection changes without pin movement, two projects with the same ID, missing stores, corrupt cache, concurrent writers and stale lock metadata. Verify no new network traffic or changes to install selection.

## 3. Scoped lists and reverse lookup

Keep bare `gap list` unchanged. Test `-g/--global` and `-p/--project` separately for installed package IDs and with `-s/--skills <id>` for shipped skills, availability, scope, category and install paths. Reject both scopes together. Unscoped `-s <skill>` returns every matching owner across global and current project, including duplicate names. Test an ID/name collision, unknown ID with installed IDs as a hint, missing cache, stale rows with warning and exit 0, and matching AXI/JSON output. Assert no store checks or drift calls.

## 4. Manual drift and saved results

Build Items from registered rows plus the catalog. Load Projects from the same cache per root. Replace automatic drift work in full loads, status subprocesses and project scans, including reload and resize. Preserve status information unrelated to drift. Test all these paths with drift counters at zero.

Add a fourth tab after Projects. Only an explicit run starts the existing inventory checks with store caching and progress. Show drifted skills per package. Persist the last completed result with scope, snapshot identity, time and count. Show it in Items, Status and `gap status` without a new drift pass. Distinguish never checked, stale and zero drift. Test restart, cancellation and failure without losing the last good result. Keep live repair checks independent.

Proposed status contract for profiles and selections where drift applies: test read-only `gap status` and AXI/JSON for `never_checked`, `stale` and `completed` with timestamp and count (null when absent). Exit 1 for unknown, stale or positive drift. Exit 0 only for a matching completed zero count and no other failures. When no drift checks apply, report `not_applicable` and preserve the existing exit status. Keep `TestCrewStatusSkipsRecall` passing (exit 0 without a drift result or Recall invocation). Preserve unrelated status errors. Update the independent status claims in `site/src/pages/index.astro` alongside the command.

Compare median launch-to-populated-Items time before and after on BigMac with the same 15 packages and five runs per version. Require a lower median and no background drift.

## 5. Documentation and acceptance

Cross-check [README](../../README.md), [CLI guidance](../../cmd/gap/AGENTS.md), [tldr](../../docs/tldr/gap.md) and [man page source](../../cmd/gap/manpage.go) against help and the requirements. Follow [site guidance](../../site/AGENTS.md) for README anchors. Run `go test ./...` and verify scoped list examples, saved status labels and directory preview behavior before release.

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
