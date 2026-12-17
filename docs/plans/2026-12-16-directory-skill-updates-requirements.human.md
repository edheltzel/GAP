| What GAP finds in the folder | Default action |
| --- | --- |
| Verified, unchanged skill on a branch | Update on that branch. Keep its original manager. |
| No lock, but independent proof of source and clean copy | Update without requiring an import. |
| Unknown or conflicting source | Skip, explain and continue. No prompts. |
| Held branch | Skip unless you lift the hold for this run. |
| Fixed tag or commit | Leave it fixed, even with a hold override. |
| Shared version would affect another copy | Skip the group. Later sync and restore must leave other copies alone. |
| Changes anywhere in the folder | Protect even files the manager ignores. Require consent and a backup. |
| Interrupted update or adoption | Recover files and ownership together. Preserve later edits and flag conflicts. |

**Goal.** Preview and update installed skills in one global, project or custom folder, regardless of who installed them.

**Now.** [Requirements](2026-12-16-directory-skill-updates-requirements.md) implemented in the checkout. Directory updates preserve the original manager by default.

**Next.** Preview a directory before applying changes. [Implementation plan](2026-12-16-directory-skill-updates-plan.md).

**Risk.** Strict mode never reads or writes version locks. Report missing evidence per skill. Warn before applying: hidden holds may be missed and stale records can let sync or restore undo updates.

## todo.txt

x 2026-12-16 2026-12-16 Support directory-based skill updates with optional and strict no-lock modes +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-16-directory-skill-updates-plan.md report:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-16-directory-skill-updates-requirements.md status:done
