# Local hybrid skill search

```mermaid
flowchart LR
  A[Plan: done] --> B[Worktree + baselines: done] --> C[Deps: done] --> D[Build + tests: done] --> E[Real model + eval: done] --> F[Your review d]
  classDef done fill:#cfc
  classDef next fill:#ffc
  class A,B,C,D,E done
  class F next
```

| Step | Status | Note |
| --- | --- | --- |
| Plan and eval list | done | approved |
| Worktree + baselines | done | no cgo packages, binary 11.8 MB |
| Add go-potion and bm25 | done | only approved modules; builds without cgo on 4 targets |
| Build search, index, tests | done | `gap find`, hidden `gap reindex`, sync step; tests pass offline |
| Real model, speed, eval | done | waiting on your review (d) |

| Measure | Result |
| --- | --- |
| Binary | 11.8 MB to 12.4 MB (+4.9%) |
| Index / model on disk | 2.8 MB / 29 MB |
| Reindex cold / warm | 9.3 s / 7.2-7.5 s |
| `gap find`, offline | p50 85 ms, p95 93 ms |
| 10 test queries, right skill in top 3 | keyword 7, semantic 10, hybrid 10 (first place: 7, 5, 8) |

## Goal
`gap find "review my PR"` lists the best matching installed skills, offline. It mixes keyword search with a small local embedding model, all inside the same static `gap` binary.

## Now
- Branch `feat/local-vector-search` in `.worktrees/feat-local-vector-search`, not pushed.
- Handoff: `docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md`.

## Next
1. Your OK on (d), then a PR.
2. Warm reindex spends about 7 s reading installed packages, not embedding; worth a follow-up.

## Risks
- `gap sync` never downloads the model; only `gap reindex` does. Say if sync should.
- A release needs a third-party notices file first.
- Young libraries; the keyword engine sits behind an interface so it can be swapped.
