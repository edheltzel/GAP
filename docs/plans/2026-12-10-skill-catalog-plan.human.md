# Skill Catalog Plan

| Phase | Status | Proof |
| --- | --- | --- |
| Doctor alias | Next | Same output and exit code |
| Catalog | Planned | Available skills and pin changes |
| Lists | Planned | Scoped and reverse lookups |
| Manual drift | Planned | Faster Items, cached Projects and saved status |
| Docs | Planned | Help and examples agree |

**Goal:** Browse skills without waiting for drift.

**Now:** #255 updates directories without providing a catalog.

**Next:** Start with the alias. Test first and ship each phase separately. Compare five launches per version on BigMac with 15 packages.

**Risks:** Pins can move before installation. Recheck project markers. Only require saved results where drift applies, not for crew with no checks.

[Full plan](2026-12-10-skill-catalog-plan.md) | [Requirements](2026-12-10-skill-catalog-requirements.md)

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
