| Order | Work | Proof before moving on |
| --- | --- | --- |
| 1 | Inventory one folder | Grouped skills appear. External links stay untouched. |
| 2 | Verify sources and branches | Verify a real source, not just a hash. Fixed versions stay fixed. |
| 3 | Check edits and shared versions | Distinguish linked aliases from copies. Protect ignored files too. |
| 4 | Recover interrupted writes | Restart twice. Keep prior updates, later edits and ownership intact. |
| 5 | Apply updates or explicitly adopt | A second run is current. Other projects survive sync and restore. |
| 6 | Expose and document the CLI | Preview writes nothing. Strict mode never opens version locks. |

**Goal.** Update eligible skills in a global, project or custom folder, without importing them first.

**Now.** All six units are implemented in the checkout. Scoped tests passed. [Full plan](2026-12-16-directory-skill-updates-plan.md) · [Requirements](2026-12-16-directory-skill-updates-requirements.md)

**Next.** Preview one folder before updating. No live installations were changed during verification.

**Risks.** Skip shared changes that would affect other copies. Strict mode may miss holds and a later restore may undo its work. Overriding a hold never authorizes replacing edits. Replacement needs separate consent and a verified backup.

## todo.txt

x 2026-12-16 2026-12-16 Support directory-based skill updates with optional and strict no-lock modes +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-16-directory-skill-updates-plan.md report:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-16-directory-skill-updates-requirements.md status:done
