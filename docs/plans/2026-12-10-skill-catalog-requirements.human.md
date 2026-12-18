# Skill Catalog Requirements

| Question | Proposed answer |
| --- | --- |
| What ships? | Global and project lists show installed and available skills. |
| Who owns a skill? | Reverse lookup shows packages, scopes and paths. |
| What changed? | Update and sync report skills added or removed by a pin change. |
| When was drift checked? | Run Drift manually. Items and status show the last time and count. |

**Goal:** Browse skills in the CLI, Items and Projects without drift checks or network access.

**Now:** #255 updates directories. External skills stay outside the catalog unless adopted.

**Next:** Add the doctor shortcut, refresh the catalog after state changes and connect the lists and TUI. All work is proposed.

**Risks:** Flag incomplete updates and changed project markers. Missing or stale drift results fail status only where drift applies. Previews must not write the cache.

[Full requirements](2026-12-10-skill-catalog-requirements.md) | [Plan](2026-12-10-skill-catalog-plan.human.md)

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
