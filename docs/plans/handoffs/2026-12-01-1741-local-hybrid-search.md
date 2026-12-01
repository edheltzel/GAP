# Handoff: local hybrid skill search (gap find)

Date: 2026-12-01
Branch: `feat/local-vector-search` in `.worktrees/feat-local-vector-search` (not pushed, no PR)
Plan: [2026-11-26-local-hybrid-search-plan.md](../2026-11-26-local-hybrid-search-plan.md), human view [plan.human.md](../2026-11-26-local-hybrid-search-plan.human.md)
State: steps 0-9 done. Checkpoint (d) waits for Ed.

## What was built

- `gap find "<query>" [--k 10]`: read-only, never uses the network. Ranks installed skills by BM25 (`richardwooding/bm25`) and Potion BASE8M static embeddings (`trengrj/go-potion`), fused with RRF k=60 after collapsing each list to one best chunk per skill. Human table or `--format json` with `vector: on|off`, a reason when off, and `null` ranks for misses. No index is `NOT_FOUND` with retry `gap reindex`.
- Hidden `gap reindex [--no-model]`: fetches the pinned model (revision bf8b0566, size and sha256 checked, `verified` marker written last) into `~/.gap/models/BASE8M`, opens it once so go-potion's alignment rewrite happens there, then builds the index.
- `internal/find`: fence-aware heading chunker, content-addressed per-package segments under `~/.gap/index/v1` with a manifest of `home` and `project:<root>` scopes, flock plus temp-and-rename writes, corrupt segments skipped with a note, GC, in-tree cosine over normalized float32 rows.
- `gap sync` gains a non-fatal `search index` step. It never downloads; it embeds only when the verified model is already present.
- safetyTable entries for `find` and `reindex`; `gap uninstall` previews and removes `~/.gap/index` and `~/.gap/models`; ownership line in `cmd/gap/AGENTS.md`.
- Tests: `internal/find/find_test.go` and `cmd/gap/find_test.go` with a fake embedder in throwaway HOMEs, a `t.Fatal` transport for the no-network proof, and a real-model test behind `GAP_TEST_POTION=1`.
- `CGO_ENABLED=0` holds: darwin and linux, amd64 and arm64 build; the CgoFiles list matches the baseline (empty).

## Metrics (real HOME, `/tmp/gap-dev`, step 8)

| Measure | Result |
|---|---|
| Binary `-s -w`, before / after | 11,818,290 / 12,393,586 bytes (+575,296, +4.9%) |
| `~/.gap/index` / `~/.gap/models` | 2.8M / 29M |
| Cold reindex, with model download | 9.3 s |
| Cold reindex, model present | 7.8 s |
| Warm reindex (0 rebuilt, 13 reused) | 7.5 s and 7.2 s; `--no-model` 7.3 s |
| `find`, 20 hyperfine runs, network blocked | p50 85.4 ms, p95 92.5 ms, peak RSS about 37 MiB |
| Chunks / segments / skills | 1012 / 13 / 156 |
| Packages (15 selected, 13 with skills indexed) | agent-reviews, chrome-devtools-axi, dev-skills, do-skills, forge, gh-axi, gh-stack, herdr, impeccable, plotter, pstack, typesafe-ai, visual-explainer |

Warm reindex time is the effective-pins and store-state pass, not embedding.

## Eval (step 9)

All 27 expected skills, including the 10 primaries, are in the indexed `home` scope. Each query ran once through `/tmp/gap-dev find "<q>" --k 1000 --format json` with `HTTPS_PROXY`/`HTTP_PROXY` set to `http://127.0.0.1:9`; every run reported `"vector":"on"`. BM25-only and vector-only top 3 are the skills with `bm25` or `vector` rank 1-3 in that output. Those are the per-retriever ranks after the skill collapse, so this equals running each retriever alone; no debug flag was added. Hybrid is the first three RRF results.

Hit = the primary skill is in the top 3. Overlap = expected skills in the top 3. Primary rank in brackets.

| # | Query | BM25 | Vector | Hybrid |
|---|---|---|---|---|
| 1 | review my PR | miss 0/3 [4] | hit 1/3 [2] | hit 1/3 [1] |
| 2 | commit my changes with a conventional message | hit 2/3 [1] | hit 1/3 [2] | hit 2/3 [1] |
| 3 | find the root cause of a failing test | hit 1/3 [1] | hit 2/3 [1] | hit 2/3 [1] |
| 4 | stress test this plan, play devil's advocate | hit 2/3 [1] | hit 2/3 [3] | hit 2/3 [1] |
| 5 | manage my todo list | hit 2/3 [1] | hit 2/3 [1] | hit 2/3 [1] |
| 6 | draw a diagram explaining the architecture | miss 0/3 [4] | hit 1/3 [3] | hit 1/3 [3] |
| 7 | write a handoff note for the next agent | hit 1/3 [1] | hit 1/3 [1] | hit 1/3 [1] |
| 8 | the page is slow, improve performance | miss 0/3 [5] | hit 2/3 [3] | hit 1/3 [3] |
| 9 | keyword research for SEO | hit 2/3 [1] | hit 2/3 [1] | hit 2/3 [1] |
| 10 | design a logo for my app | hit 1/3 [1] | hit 1/3 [1] | hit 1/3 [1] |
| | **hits@3** | **7/10** | **10/10** | **10/10** |
| | **overlap** | 11/30 | 15/30 | 15/30 |
| | **primary at rank 1** | 7/10 | 5/10 | 8/10 |

- Hybrid matches vector on hits@3 and puts the primary first more often (8 vs 5). It fixes query 1, where BM25 alone ranks do-git-pr-review 4th.
- Query 8: vector alone has benchmark-checklist and do-perf; hybrid lets BM25's do-docs in at rank 1 and drops benchmark-checklist.
- Ten queries written with the plan are a smoke test, not a benchmark.

## Risks

- No LICENSE or third-party notices file. A release needs notices for MIT (go-potion, bm25, uniseg), BSD-2 (safetensors), BSD-3 (x/text, x/sys), and the potion-base-8M weights (MIT, downloaded, never shipped). `.goreleaser.yaml` is untouched.
- Young libraries: go-potion v0.2.0 and bm25 v0.2.0. BM25 sits behind `Retriever`, so an in-tree version can replace it. go-potion rewrites `model.safetensors` on first load (30,236,760 to 30,240,768 bytes); the marker is never re-hashed, by design.
- Project-scope churn: every `project:<root>` scope keeps its own segments until GC finds them unreferenced. Many projects with project-load packages grow `~/.gap/index`.
- golang.org/x/text moved v0.24.0 to v0.25.0 and accounts for part of the +4.9% binary.
- Warm reindex costs about 7 s on this machine, and the sync hook pays the same pass.

## Follow-ups (out of scope here)

README, CONCEPTS, site docs, and the tldr page; `.goreleaser.yaml` and the notices file; tags; an Ollama server; merging into `gap search --local`; sync-time model download (Ed's call); a faster warm reindex; a larger eval set.

## Next step

Ed reviews Checkpoint (d). With an OK, open a PR from `feat/local-vector-search`, then add the notices file before any release.

## Todo

```
(C) 2026-11-30 Prototype offline local hybrid skill search (gap find, gap reindex) +gap id:gap-local-vector-search note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-26-local-hybrid-search-plan.md
(B) 2026-12-01 Review local hybrid search Checkpoint (d) and decide whether to open a PR from feat/local-vector-search +gap id:gap-lvs-review dep:gap-lvs-eval @waiting Ed review note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
2026-12-01 Decide whether gap sync should fetch the embedding model once +gap dep:gap-local-vector-search @waiting Ed decision note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-26-local-hybrid-search-plan.md
2026-12-01 Add a third-party notices file before any release that ships local search dep:gap-local-vector-search note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-26-local-hybrid-search-plan.md +gap
2026-12-01 Document gap find and gap reindex in README, CONCEPTS, site docs, and the tldr page +gap dep:gap-lvs-review note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
2026-12-01 Cut warm gap reindex and the sync index step below 7 s (effective-pins and store-state pass, not embedding) +gap dep:gap-local-vector-search note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
2026-12-01 Decide whether gap search gains a --local mode that uses gap find +gap dep:gap-lvs-review @waiting Ed decision note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
```
