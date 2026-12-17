# Update installed skills by directory

## Goal

Let someone point GAP at a folder of installed skills, see which ones can be updated, and update them without first registering their packages. The folder can mix GAP, skills.sh, and manually installed skills.

## In scope

- Select the global skills directory (`~/.agents/skills`), the current project's `.agents/skills`, or an explicit directory. Discover installed skills under that root, including skills grouped in subdirectories. List what GAP found without applying updates.
- Preview each skill's path, known source, current and target versions when available, and proposed action or reason for skipping. Apply eligible updates in one run. Report updated, current, skipped and failed skills separately.
- Update only installed skills in the selected directory. A shared package is not permission to add new skills, run package hooks, or update other installations.
- Keep the original manager by default. In normal mode, offer explicit adoption of selected verified skills into GAP as a separate choice.

## Out of scope

Changing the behavior of an unscoped `gap update`, guessing repositories by skill name, switching branches, moving fixed tags or commits, and scheduling background updates. This is not a skill authoring or deletion tool.

## Success

1. A global directory contains a GAP skill, a matching skills.sh installation, a standalone skill with a verifiable tracked Git branch and clean checkout, and a copied skill with no known source. All three verified sources have newer versions. Preview changes no installation, registration or version record. Applying updates the first three and reports the fourth without prompting. A repeat run reports the three as current.
2. Selecting a project or custom folder updates an independently versioned nested skill there. A sibling outside the folder, a link to an external installation, and the global copy remain unchanged. A missing directory reports an error instead of falling back to another scope.
3. Normal mode preserves skills.sh ownership and records the new installed version without changing unrelated entries. A missing lock does not block an independently verifiable clean skill. An unreadable or incompatible existing record blocks the affected update, not unrelated skills. Adoption transfers only explicitly selected skills.
4. Strict no-lock mode updates a clean skill with independent source and branch evidence even when version locks are unreadable. It never opens, creates or changes a version lock. For each skip, identify the path and missing or conflicting evidence, such as the repository, skill path or tracked branch. Before applying, warn that lock-only holds are invisible, records may go stale, and a later sync or restore may undo the update. Demonstrate this with a subsequent restore against an older lock.
5. A held release branch stays put by default. A one-run override advances it on that branch and leaves the hold in effect next time. Known tags and fixed commits stay put in both runs. An edited skill stays untouched even with the hold override.
6. Explicit replacement of an edited skill saves its original contents first and reports the backup location. If backup fails, leave the skill untouched. Neither replacement nor a hold override permits an unknown source or an out-of-scope write.
7. Projects A and B share a package lock. Updating A alone would change B's expected version. Preview and apply both report the shared version conflict, even with a hold override. Neither installation nor the lock changes. Subsequent sync and restore in each clean project leave both at their original versions. Repeat with two copies in different agent folders and with a skipped sibling sharing the lock. An independent eligible skill still updates.
8. Modify only a file ignored by the usual drift comparison, such as a file under `node_modules`, then separately add an untracked file, change permissions, retarget a link or add a nested skill. Default updates preserve each change. A change made after preview invalidates the affected replacement. Explicit replacement never authorizes deleting a separately owned skill.
9. Interrupt an update or adoption between replacing files and publishing each manager record. On restart, recover the complete old or complete new state, including ownership, before another conflicting write. Repeat recovery without changing the result. An intervening user edit survives: stop the affected operation, keep recovery material, and report what needs manual attention. Completed independent updates stay complete.

## Constraints

- Verify the upstream repository and skill within it. A name match, a catalog hit or an enclosing project's Git remote alone is not sufficient. If evidence is missing or conflicting, skip and report without asking for a source. Continue with the other skills.
- Protect everything replacement could discard, not just files the manager hashes. Compare the whole installed copy with a trustworthy baseline, including extra paths, file contents, permissions and link targets. Treat uncertain edits as edits. Recheck before writing. Replacement requires separate consent and a recoverable backup. Never follow a link outside the selected root or overwrite a different owner's nested skill.
- In normal mode, a version change must be safe for every installation sharing its record, including later sync and restore. Skip the whole affected group if another expected version would change outside the selected updates or if GAP cannot prove isolation. Never silently take ownership.
- Recover files and manager records together for every set of skills sharing a version change. Do not report success while they disagree. A preview never performs recovery. Strict mode cannot repair a pending version-record change: refuse the conflicting write without reading the lock and explain that normal recovery is needed.

## Decisions

| Choice | Effect |
| --- | --- |
| Normal mode | Use available version records, including skills.sh. No lock required when independent evidence suffices. |
| Strict no-lock mode | Neither read nor write GAP or third-party version locks. No adoption. Warn before applying. Use only independent evidence and respect all known restrictions. |
| Override holds | Ignore update holds for this run only. Follow the configured branch, not the repository default. Report fixed versions as skipped. |
| Replace local edits | Permit backed-up replacement of otherwise eligible skills. Does not override holds or establish provenance. |

These choices are independent. A lock-free run is not permission to overwrite edits. The restriction on version locks does not remove protection against concurrent writes.

## todo.txt

x 2026-12-16 2026-12-16 Support directory-based skill updates with optional and strict no-lock modes +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-16-directory-skill-updates-plan.md report:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-16-directory-skill-updates-requirements.md status:done
