# Local hybrid skill search

```mermaid
flowchart LR
  A[Plan: done] --> B[Worktree + baselines: done] --> C[Deps: next] --> D[Build + tests] --> E[Real model + eval]
  classDef done fill:#cfc
  classDef next fill:#ffc
  class A,B done
  class C next
```

| Step | Status | Note |
| --- | --- | --- |
| Plan and eval list | done | approved |
| Worktree + baselines | done | no cgo packages, binary 11.8 MB |
| Add go-potion and bm25 | next | stops for review (b) |
| Build search, index, tests | pending | stops for review (c) |
| Real model, speed, eval | pending | stops for review (d) |

## Goal
`gap find "review my PR"` lists the best matching installed skills, offline. It mixes keyword search with a small local embedding model, all inside the same static `gap` binary.

## Now
- Branch `feat/local-vector-search` in `.worktrees/feat-local-vector-search`.
- Before numbers saved: binary size and the (empty) cgo package list.

## Next
1. Add the two approved libraries and prove the build stays cgo-free on four targets.
2. Build the index, `gap find`, and the hidden `gap reindex`.
3. Measure on the real machine and score the 10 test queries.

## Risks
- `gap sync` never downloads the model; only `gap reindex` does. Say if sync should.
- A release needs a third-party notices file first.
- Young libraries; the keyword engine sits behind an interface so it can be swapped.
