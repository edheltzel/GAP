# Local hybrid skill search

_depth: full — self-contained plan_

## Context

## Goal
Prototype offline hybrid search over the skills GAP installs: `gap find "<query>" [--k 10]`. It combines BM25 and Potion static embeddings, merged with RRF. The index is built incrementally per package by a hidden `gap reindex` and by a non-fatal hook in `syncAll`. Everything ships in the same CGO_ENABLED=0 static binary.

## Red-team verdict (advisor, Judge mode): approve with changes. All changes are folded in below.
| # | Objection | Resolution in this plan |
|---|---|---|
| 1 | `find --reindex` would make a read-only command write and download | Split it out. `gap find` is read-only and never uses the network. A hidden `gap reindex` has its own safetyTable entry (`TestDescribe` walks hidden commands too, axi_test.go:543) |
| 2 | Sync silently downloading 30 MB, and tests hitting the network | **Sync never downloads.** It builds BM25 always, and vectors only when the verified model is already present. Only `gap reindex` fetches. Test HOMEs have no model, so no network and no TestMain change. **Decision for Ed:** sync could also fetch the model once; say so if you want that |
| 3 | Project-layer churn and leakage | Segments are content-addressed: `segments/<key>.gob`. The manifest maps scopes `home` and `project:<abs root>` to segment keys. A query unions `home` with the current project's scope. GC removes only unreferenced segments |
| 4 | Change key misses resolution inputs | The key adds each skill's resolved relative SKILL.md path, plus SkillPath, Discover, and the From map. `IndexFormat` replaces "chunker version" |
| 5 | First `potion.New` rewrites model.safetensors (`alignSafetensors`, atomic tmp+rename, go-potion v0.2.0 potion.go:172) | `gap reindex` calls `potion.New` once, right after writing the marker, so the rewrite happens in the writing command. The marker is never re-hashed and its size is never re-checked. Any query-time New or Embed error means BM25-only |
| 6 | Mixed vector/no-vector segments bias fusion | If any in-scope segment lacks vectors for the current revision, the vector retriever is off and the result says why |
| 7 | Agent output contract | A typed `setResult` payload with `vector:on/off`, `reason`, and `null` ranks for misses. No index means a `NOT_FOUND` error whose retry is `gap reindex` |
| 8 | Dependency completeness | Listed below. Step 3 pastes the real `go mod tidy` diff, and anything outside this list means STOP |
| 9 | NaN from a zero vector | Normalization checks the norm. A zero query vector skips the vector retriever. k is clamped to the corpus size |
| 10 | Weak network proof | The query test swaps `http.DefaultTransport` for one that calls `t.Fatal` |
| 12 | Concurrency, corrupt segments, staleness | Writes go tmp+rename under `~/.gap/index/lock` (flock, same pattern as projects_lock_unix.go). A gob decode error skips that segment with a note. Packages whose store is not storeOK keep their old segment, and results from it are marked `stale` |
| 11 | Simpler shape: in-tree BM25 | Kept `richardwooding/bm25`, your chosen stack, behind the `Retriever` interface so it can be swapped. Say if you prefer about 60 lines in-tree |

## Choices
- **Vector store: in-tree exhaustive dot product over L2-normalized float32 (256-d). No chromem-go.** At about 3k rows it costs microseconds. This removes the MPL-2.0 question, gob-per-doc persistence, and the OpenAI-default footgun.
- **`gap search` stays unchanged.** Possible merge later as `gap search --local`, your call. Not in this work.
- **Scope config:** `~/.config/gap/find.toml` with `scope = "skill" | "all"` (default `skill`), parsed by the existing TOML subset in toml.go. gap.toml's schema is untouched. A missing file means `skill`.
- **Pins the dev binary reads:** `/tmp/gap-dev` resolves `sourceRoot()` through `~/.gap/checkout`, so the real-machine numbers index the installed checkout's effective pins, not this worktree's gap.toml. That is intended.

## Architecture
```mermaid
flowchart LR
  subgraph cmd/gap
    S[syncAll after checkDrift] --> B
    R[hidden gap reindex] --> M[model.Fetch pinned rev]
    R --> B[buildIndex]
    F[gap find] --> Q[find.Query]
    B --> C[corpus: effectivePinsWith + selectedEntries + entrySkillDir]
  end
  subgraph internal/find
    B --> K[segment key] --> CH[chunker] --> E[Embedder]
    Q --> BM[BM25 Retriever] & V[Vector Retriever] --> RRF[collapse to skill + RRF k=60]
  end
  E -.-> P[go-potion BASE8M] 
  M --> MD[(~/.gap/models/BASE8M)]
  B --> IX[(~/.gap/index/v1)]
  Q --> IX
```

## Internal interface (internal/find)
```go
type Chunk struct { Pkg, Skill, Path, Heading, Description, Text string; Stale bool }
type Embedder interface { Revision() string; Embed(texts []string) ([][]float32, error) }
type Hit struct { Chunk int; Score float64 }
type Retriever interface { Name() string; Rank(query string, qvec []float32, idx *Loaded) []Hit } 
type Result struct { Pkg, Skill, Path, Heading string; RRF float64; BM25Rank, VectorRank *int; Stale bool }
```
- `potionEmbedder` lives in `internal/find/potion.go`.
- The query-time constructor `OpenEmbedder(modelsDir) (Embedder, reason string)` returns nil plus a reason unless the `verified` marker and both files exist. Only then does it `os.Setenv("GO_POTION_HOME", modelsDir)` and call `potion.New`.
- `cmd/gap` holds `var newEmbedder = find.OpenEmbedder` so tests can inject a fake.

## Layout
```
~/.gap/models/BASE8M/{model.safetensors,tokenizer.json,verified}
   verified = JSON {revision:"bf8b0566…", safetensors_sha256, tokenizer_sha256}
~/.gap/index/v1/manifest.json   {format, built_at, scopes:{"home":[key…],"project:/abs":[key…]}, segments:{key:{pkg,commit,skills:[…],vectors:"<rev>|none"}}}
~/.gap/index/v1/segments/<key>.gob   []Chunk + [][]float32 (nil when no model)
~/.gap/index/lock
```

## Change-detection key
`sha256` of a canonical JSON object with these fields:
- `IndexFormat` (const `1`, bumped on any change to chunking, frontmatter handling, BM25 fields, or gob schema);
- package id;
- lock commit and tree;
- SkillPath, Discover, and the sorted From map;
- sorted `[{name, relSKILLmdPath}]` from `entrySkillDir`;
- scope;
- model revision, or `none` when the model is not verified.

The storeprint fingerprint is not used. Same key means segment reused, no read and no embed. Any change, or `none` changing to a revision, means that package's segment is rebuilt.

## Chunking
- The body after frontmatter is stripped by the existing `parseFrontmatter`. Name and description come from `parseSkillMD`.
- Split on ATX headings outside fenced code.
- A section under about 60 tokens merges forward. A section over 500 tokens (words / 0.75) splits at paragraph boundaries.
- Embedded and BM25 text is `name + description + heading + body`. Every chunk carries pkg, skill, path, and description.
- `scope=all` adds every other `*.md` under the skill dir, sorted.

## Query / fusion
1. BM25 over all chunks, dropping Score==0.
2. Vector: dot product over all rows when the embedder is on, every in-scope segment has vectors for the current revision, and the query vector norm is greater than 0.
3. Each list collapses to skills: best-ranked chunk per (pkg, skill), keeping its heading.
4. RRF `1/(60+rank)`, with 1-based ranks.
5. Sort by RRF, then by package and skill. Top `min(k, n)`.
6. Hit flags are set only for a non-zero score.

## Dependencies (approval list)
| Module | Version | License | Why |
|---|---|---|---|
| github.com/trengrj/go-potion | v0.2.0 | MIT | Model2Vec encoder, pure Go plus Go asm (pool_*.s, not cgo) |
| github.com/nlpodyssey/safetensors | v0.0.0-20250209183917-bfb01cc25f7c | BSD-2-Clause | go-potion dependency |
| golang.org/x/text | v0.24.0 → v0.25.0 | BSD-3-Clause | go-potion requires it |
| github.com/richardwooding/bm25 | v0.2.0 | MIT | BM25, stdlib only |
| github.com/rivo/uniseg | v0.4.7 (already indirect) | MIT | go-potion direct dependency, no change |
| golang.org/x/sys | v0.47.0 (already ≥ the v0.45 required) | BSD-3 | no change |
| github.com/stretchr/testify v1.11.1 (+go-spew ISC, go-difflib BSD-3, yaml.v3) | go.sum only if tidy adds hashes | MIT | go-potion's test-only requirement, never compiled |

chromem-go is **not** added.
**Risk to flag, not decide:** GAP has no LICENSE file. A release would need a third-party notices file covering MIT/BSD-2/BSD-3 (and the potion-base-8M weights, MIT, downloaded and never shipped). Not done here; no .goreleaser edits.

## Eval (approve before step 9)
Hit = the primary skill (first listed) is in the top 3. Also reported: overlap of top 3 with the expected set. All are global (non project-only) skills from this checkout's gap.toml. Step 9 first confirms each one is in the indexed set and STOPs if any is missing.
| # | Query | Expected top-3 (primary first) |
|---|---|---|
| 1 | review my PR | do-git-pr-review, resolve-reviews, do-adversarial-review |
| 2 | commit my changes with a conventional message | do-commit, do-git-safe-pr-workflow, do-work |
| 3 | find the root cause of a failing test | do-debug, principle-fix-root-causes, figure-it-out |
| 4 | stress test this plan, play devil's advocate | do-redteam, interrogate, do-adversarial-review |
| 5 | manage my todo list | do-todo, do-regroup, do-gh-pm |
| 6 | draw a diagram explaining the architecture | visual-explainer, do-recipe-diagrams, do-show-me |
| 7 | write a handoff note for the next agent | do-handoff, do-regroup, do-work |
| 8 | the page is slow, improve performance | do-perf, benchmark-checklist, do-review-frontend |
| 9 | keyword research for SEO | uber-keyword-research, uber-seo-foundations, uber-content-demand-finder |
| 10 | design a logo for my app | do-make-logo, do-illo, do-art |

## Critical files
`internal/find/index.go`, `internal/find/query.go`, `cmd/gap/find.go`, `cmd/gap/main.go` (syncAll hook), `cmd/gap/axi_describe.go`.

## Out of scope / follow-ups (for the summary)
README/CONCEPTS/site docs, .goreleaser.yaml and the notices file, tags, an Ollama server, merging `gap search`, docs/tldr page entry, sync-time model download.

## Execution rules
- Mark a step `active` before its work. Mark it `done` only after its edits and verification pass. Use `skipped` only with a true reason.
- Feedback from Ed on a step reopens that step and its dependents.
- **STOP** at checkpoints (a) through (d) and wait for OK.
- Never run gap sync, update, add, remove, restore, uninstall, or self-update with the dev binary.
- Never push, tag, merge, rebase, or write to GitHub.
- Stage files by name only.

## Files
- **create** `internal/find/chunk.go` — Markdown heading chunker (~500 tokens, words/0.75), fence-aware; IndexFormat const.
- **create** `internal/find/index.go` — Segment key, manifest + gob segments, scope sets, GC, flock + tmp/rename writes, Load (skip corrupt segments).
- **create** `internal/find/query.go` — Embedder/Retriever interfaces, BM25 retriever (richardwooding/bm25, drop Score==0), vector retriever (in-tree dot product, normalize with zero-norm guard), skill collapse, RRF k=60, Result.
- **create** `internal/find/model.go` — Pinned BASE8M download: temp file, size+sha256 check, rename, write verified marker last; ModelStatus(dir) reads marker+files only (no hashing).
- **create** `internal/find/potion.go` — OpenEmbedder: marker+files present -> Setenv GO_POTION_HOME, potion.New, Encode; else nil + reason.
- **create** `internal/find/find_test.go` — Unit tests: chunking, RRF (zero-score drop, skill collapse, null ranks), key changes, NaN guard, checksum failure via httptest (bad bytes -> no marker), mixed-vector disable, corrupt segment skip.
- **create** `cmd/gap/find.go` — findCmd (readOnly, --k), reindexCmd (hidden; --no-model), corpus selection from effective pins, buildIndex used by sync and reindex, human/agent output, find.toml scope reader.
- **create** `cmd/gap/find_test.go` — Throwaway HOME + sourceRootFor fixture: sync builds index; unchanged ⇒ no rebuild; changed tree/names/scope/model ⇒ rebuild; project scope union; find never touches network (t.Fatal transport); BM25-only message; agent JSON shape; uninstall removes index+models. Opt-in GAP_TEST_POTION=1 real-model test.
- **modify** `cmd/gap/main.go` — Call buildIndex non-fatally after checkDrift in syncAll; add a progress step.
  - modify `syncAll` (function:53): Add progressStep{Label: "search index"} when components exist; after the drift block and err check, call `indexAfterSync(home, projectRoot, d, pins)` which never returns an error to sync (prints one stderr line `search index: <err>`; in agent mode raise() a non-fatal issue).
  - **current code** [lines 135-143]:
    ```
    	if len(d.Components) > 0 {
    		planSteps = append(planSteps,
    			progressStep{Label: "commands and MCP"},
    			progressStep{Label: "skills: upgrade unedited"},
    			progressStep{Label: "skills: install missing"},
    			progressStep{Label: "skills: check drift"},
    		)
    	}
    	bar.plan(planSteps)
    ```
  - **current code** [lines 242-255]:
    ```
    		bar.step("skills: check drift", nil)
    		driftOK, err = checkDrift(home, entries)
    		if err == nil {
    			bar.mark(driftOK)
    		}
    	} else if len(d.Components) > 0 {
    		bar.add(-3)
    	}
    	if !configured && slices.ContainsFunc(entries, projectSkillInPlace) {
    		noteProject(projectRoot)
    	}
    	if err != nil {
    		return err
    	}
    ```
- **modify** `cmd/gap/cli.go` — Register findCmd() and reindexCmd(); update uninstall Long text to name ~/.gap/index and ~/.gap/models.
  - modify `rootCmd AddCommand list` (variable:177): Append findCmd(), reindexCmd() after searchCmd().
  - **current code** [lines 553-555]:
    ```
    on a terminal. ~/.gap/store, state.json, and published.json are removed only after
    every step succeeds; a failure exits 1 and keeps them so the command can run again.
    ~/.gap/backups, ~/.gap/recovery, your ~/.config/gap settings, and the gap binary stay.`,
    ```
- **modify** `cmd/gap/axi_describe.go` — safetyTable entries.
  - modify `safetyTable` (variable:26): Add "find": {ReadOnly: true, Note: "never uses the network; reads ~/.gap/index and ~/.gap/models only"} and "reindex": {Note: "writes ~/.gap/index; downloads the pinned embedding model into ~/.gap/models unless --no-model; changes no lock"}.
  - **current code** [lines 42]:
    ```
    	"search":      {Note: "queries the network"},
    ```
- **modify** `cmd/gap/uninstall.go` — Preview and remove ~/.gap/index and ~/.gap/models.
  - modify `uninstallAll` (function:417): Add index and models to the removal list.
  - **current code** [lines 342]:
    ```
    	for _, rel := range []string{"store", "state", "state.json", "published.json"} {
    ```
  - **current code** [lines 596]:
    ```
    	for _, path := range []string{filepath.Join(home, ".gap", "store"), filepath.Join(home, ".gap", "state"), statePath(home), filepath.Join(home, ".gap", "published.json")} {
    ```
- **modify** `cmd/gap/uninstall_test.go` — Assert ~/.gap/index and ~/.gap/models are listed in the preview and removed after a successful uninstall in a throwaway HOME.
- **modify** `cmd/gap/AGENTS.md` — Ownership line for find.go/internal/find, the index/model layout, key, and the sync-never-downloads rule.
- **modify** `go.mod` — Add approved dependencies only (go get + go mod tidy).
- **create** `docs/plans/2026-11-26-local-hybrid-search-plan.md` — Agent plan copy (repo plan-pair contract) with ## Todo section.
- **create** `docs/plans/2026-11-26-local-hybrid-search-plan.human.md` — Short visual human overview.

## Steps
### step-0. Checkpoint (a): wait for Ed's OK on this plan and the eval list

Do nothing until approved. Approval also approves the dependency table.

### step-1. Worktree + baselines

Files: `docs/plans/2026-11-26-local-hybrid-search-plan.md`, `docs/plans/2026-11-26-local-hybrid-search-plan.human.md`

```sh
grep -qx '.worktrees/' "$(git rev-parse --git-common-dir)/info/exclude" || echo '.worktrees/' >> "$(git rev-parse --git-common-dir)/info/exclude"; git worktree add -b feat/local-vector-search .worktrees/feat-local-vector-search && cd .worktrees/feat-local-vector-search && CGO_ENABLED=1 go list -deps -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' ./cmd/gap > $EMPRYO_TMP/cgo-before.txt && CGO_ENABLED=0 go build -ldflags '-s -w' -o $EMPRYO_TMP/gap-before ./cmd/gap && stat -f %z $EMPRYO_TMP/gap-before
```

From the main checkout:
- Add `.worktrees/` to info/exclude if missing.
- Create the worktree.
- Record baselines: the CgoFiles list and the binary size. Save both to $EMPRYO_TMP.
- Copy the plan pair into docs/plans/ and commit `docs(plans): add local hybrid search plan`.
- Add tuxedo tasks to <repo>/todo.txt with +gap.

### step-2. Add dependencies; prove CGO-free four-target build

Files: `go.mod`, `go.sum`, `internal/find/deps.go`

```sh
go get github.com/trengrj/go-potion@v0.2.0 github.com/richardwooding/bm25@v0.2.0 && go mod tidy && git diff go.mod go.sum && for os in darwin linux; do for a in amd64 arm64; do CGO_ENABLED=0 GOOS=$os GOARCH=$a go build ./... || exit 1; done; done && CGO_ENABLED=1 go list -deps -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' ./cmd/gap | diff $EMPRYO_TMP/cgo-before.txt -
```

In the worktree, add only the dependencies in the approved list. Run the four-target build and the CgoFiles diff.
- Paste the exact go.mod and go.sum diff into the checkpoint report.
- Any module or version not in the approved table means STOP.
- Use a throwaway `internal/find/deps.go` that imports both libraries with `_`, so tidy keeps them. Delete it in step 3.

Commit: `build(deps): add go-potion and bm25 for local search`. Then report **Checkpoint (b)** and STOP.

### step-3. internal/find: chunker, key, index store

Files: `internal/find/chunk.go`, `internal/find/index.go`

**chunk.go**
- `IndexFormat = 1`.
- `Chunk(pkg, skill, relPath, description, body string) []Chunk`.
- Handles ATX headings outside ``` and ~~~ fences.
- Merges a section under 60 tokens forward. Splits a section over 500 tokens at paragraph breaks; a single paragraph that is still too large splits at word boundaries.

**index.go**
- `Key(KeyInput) string`: sha256 of canonical JSON, with sorted fields as in the context.
- Manifest read and write.
- `Lock(dir)` uses flock; reuse the approach in cmd/gap/projects_lock_unix.go, with a no-op on other platforms.
- Writes are atomic: temp file in the same dir, fsync, rename.
- `Load(dir, scopes) (*Loaded, notes []string)` skips a segment that fails to decode and adds a note.
- `GC` deletes segments that no scope references.

### step-4. internal/find: retrievers, RRF, model, embedder

Files: `internal/find/query.go`, `internal/find/model.go`, `internal/find/potion.go`, `internal/find/deps.go`

**query.go**
- Interfaces from the context.
- BM25: rebuild `bm25.New()` from stored chunk text, call `Search(q, n)`, drop Score==0.
- Vector: `normalize` returns false on a zero norm. Rank by dot product.
- `Search(idx, emb Embedder, q string, k int) Response{Vector string, Reason string, Results []Result}`. It disables vectors when emb is nil, when any segment's vectors revision is not emb.Revision(), or when the query norm is 0.
- Collapse to the best chunk per (pkg, skill), then RRF k=60 with 1-based ranks. Clamp k.

**model.go**
- Constants: revision `bf8b056651a2c21b8d2565580b8569da283cab23`, plus the sizes and sha256 values of both files.
- `Fetch(ctx, client *http.Client, baseURL, dir)` downloads each file to a temp file, checks size and sha256, then renames both into place. It writes `verified` last and removes a stale marker first.
- `Verified(dir) bool` only stats the marker and both files and parses the marker revision. It never hashes and never checks size.

**potion.go**
- `OpenEmbedder(modelsDir)`: when Verified, `os.Setenv("GO_POTION_HOME", modelsDir)`, then `potion.New(ctx, potion.BASE8M)`, and use `Encode` per text. Otherwise return nil with reason "run gap reindex to enable semantic search".
- Remove deps.go.

### step-5. internal/find tests (fake embedder, no network)

Files: `internal/find/find_test.go`

```sh
go test ./internal/find/
```

The fake embedder hashes tokens into 256-d vectors. Cover:
- Chunking: headings, fences, merge and split, metadata on every chunk.
- RRF: hand-computed scores, a zero-score BM25 hit dropped, two chunks of one skill collapsing to one result with the better heading, `nil` rank for a miss.
- Zero query vector: vector retriever off.
- Key: same input gives the same key. Changing tree, names, a resolved path, scope, model revision, or IndexFormat changes the key.
- Checksum: an httptest server serves bad bytes, so there is no marker and Verified is false. Good bytes give a marker. Use a small fake pair, with a test-only override of the expected digests through an unexported var.
- A corrupt segment is skipped with a note.
- Mixed vector revisions turn the vector retriever off.

### step-6. cmd/gap: corpus, buildIndex, find, reindex, sync hook, safety, uninstall

Files: `cmd/gap/find.go`, `cmd/gap/main.go`, `cmd/gap/cli.go`, `cmd/gap/axi_describe.go`, `cmd/gap/uninstall.go`, `cmd/gap/AGENTS.md`

**edit** `cmd/gap/axi_describe.go`:
```diff
- 	"search":      {Note: "queries the network"},
+ 	"find":        {ReadOnly: true, Note: "never uses the network; reads ~/.gap/index and ~/.gap/models only"},
+ 	"reindex":     {Note: "writes ~/.gap/index; downloads the pinned embedding model into ~/.gap/models unless --no-model; changes no lock"},
+ 	"search":      {Note: "queries the network"},
```

**edit** `cmd/gap/uninstall.go`:
```diff
- 	for _, rel := range []string{"store", "state", "state.json", "published.json"} {
+ 	for _, rel := range []string{"store", "state", "state.json", "published.json", "index", "models"} {
```

**edit** `cmd/gap/uninstall.go`:
```diff
- 	for _, path := range []string{filepath.Join(home, ".gap", "store"), filepath.Join(home, ".gap", "state"), statePath(home), filepath.Join(home, ".gap", "published.json")} {
+ 	for _, path := range []string{filepath.Join(home, ".gap", "store"), filepath.Join(home, ".gap", "state"), statePath(home), filepath.Join(home, ".gap", "published.json"), filepath.Join(home, ".gap", "index"), filepath.Join(home, ".gap", "models")} {
```

**edit** `cmd/gap/cli.go`:
```diff
- on a terminal. ~/.gap/store, state.json, and published.json are removed only after
+ on a terminal. ~/.gap/store, state.json, published.json, and the search index and model in
+ ~/.gap/index and ~/.gap/models are removed only after
```

**edit** `cmd/gap/main.go`:
```diff
- 	if !configured && slices.ContainsFunc(entries, projectSkillInPlace) {
- 		noteProject(projectRoot)
- 	}
- 	if err != nil {
- 		return err
- 	}
+ 	if !configured && slices.ContainsFunc(entries, projectSkillInPlace) {
+ 		noteProject(projectRoot)
+ 	}
+ 	if err != nil {
+ 		return err
+ 	}
+ 	if len(d.Components) > 0 {
+ 		bar.step("search index", nil)
+ 		bar.mark(indexAfterSync(home, projectRoot, d))
+ 	}
```

**edit** `cmd/gap/main.go`:
```diff
- 			progressStep{Label: "skills: check drift"},
- 		)
+ 			progressStep{Label: "skills: check drift"},
+ 			progressStep{Label: "search index"},
+ 		)
```

**Corpus**
- `effectivePinsWith(repoRoot, home, projectRoot, "", newStoreCache())`, which is read-only and never fetches. Confirm by reading storeCache.state.
- Skip the crew profile.
- For each component with `c.Store != ""` call `selectedEntries(c, c.Store, projectRoot)`, then `entrySkillDir(e, name)`.
- Global entries go to scope `home`. Entries with `e.Project != ""` go to `project:<root>`.
- A component with no OK store keeps its previous segment, marked stale.

**buildIndex(home, projectRoot, d, pins, emb)**
- Takes the index lock.
- Computes keys and reuses matching segments.
- Otherwise it reads the SKILL.md files, plus the other *.md files when scope is all, through `parseSkillMD` and `parseFrontmatter`. Then chunk, embed, and write the segment.
- Updates only the scopes being built, then runs GC.
- Returns stats: packages, chunks, rebuilt, reused.

**Sync hook**
- `indexAfterSync`: `emb` is `newEmbedder(models)` with no download. In sync, `d` holds only the selected components. Merge that with the existing manifest so skipped packages keep their keys.

**Commands**
- `reindexCmd`: hidden, `--no-model`. Without that flag it calls `find.Fetch` when the model is not verified, then opens the embedder once (the first New aligns the file), then runs buildIndex and prints the stats. Writes only under ~/.gap/index and ~/.gap/models.
- `findCmd`: `readOnly`, `cobra.ExactArgs(1)`, `--k` (default 10), with an Example. It loads `home` plus `project:<invokingProjectRoot>`. No index means `NOT_FOUND`, retry `gap reindex`.
- Human output is a table: rank, package, skill, path, heading, rrf, bm25, vector. When vectors are off it prints one dim line with the reason. Agent output is `setResult(findResult{Vector, Reason, Results})`.

**Other edits**
- safetyTable: add the find and reindex entries.
- uninstall: add `index` and `models` to both lists and to the Long text.
- cmd/gap/AGENTS.md: add the ownership line.

### step-7. cmd/gap tests; Checkpoint (c)

Files: `cmd/gap/find_test.go`, `cmd/gap/uninstall_test.go`, `cmd/gap/main.go`

```sh
go test ./... && go vet ./...
```

Use a throwaway HOME (TestMain's isolateHome) and the `sourceRootFor` fixture from commands_test.go:226. The tests swap `newEmbedder` for a fake.
- syncAll with a component writes a manifest and segments.
- A second sync, and a reindex, rebuild nothing (assert the reused count).
- Changing the lock tree, the names, the find.toml scope, or the fake revision rebuilds only that package.
- Two project roots keep separate project scopes and the home scope is shared.
- `gap find` swaps `http.DefaultTransport` for a transport that calls t.Fatal and returns ranked results. With no model it shows the BM25-only line and `vector: off`.
- The `--format json` envelope matches the shape.
- Uninstall removes index and models.
- Real-model test only under `GAP_TEST_POTION=1`.

If `bar.add(-3)` arithmetic in syncAll needs `-4`, fix it. Commit in small conventional commits (`feat(find): …`, `test(find): …`). Report **Checkpoint (c)** and STOP.

### step-8. Real-model run + offline proof

```sh
go build -o /tmp/gap-dev ./cmd/gap && trash ~/.gap/index 2>/dev/null; time /tmp/gap-dev reindex && time /tmp/gap-dev reindex && HTTPS_PROXY=http://127.0.0.1:9 HTTP_PROXY=http://127.0.0.1:9 /tmp/gap-dev find "review my PR" && du -sh ~/.gap/index ~/.gap/models
```

Build only to /tmp. The reindex writes only ~/.gap/index and ~/.gap/models.
- Run it cold first, removing only ~/.gap/index beforehand, never models after the first download.
- Then run it warm.
- Record both times, the chunk count, and the packages indexed.
- Then do the offline proof.
- Run find 20 times, measuring p50 and p95 with hyperfine or a shell loop using `date +%s%N` / `/usr/bin/time`.
- Measure sizes with du for ~/.gap/index and ~/.gap/models.
- Measure the binary after: `CGO_ENABLED=0 go build -ldflags '-s -w' -o $EMPRYO_TMP/gap-after ./cmd/gap`.

### step-9. Eval + summary; Checkpoint (d)

Files: `docs/plans/handoffs/`

- Confirm the 10 expected primary skills are in the indexed set. STOP if any is missing.
- Run each query three ways: BM25-only, vector-only, and hybrid. Use a hidden `--retriever bm25|vector|hybrid` debug flag on find, which is a local query-only switch and goes in the plan doc, or run it through the GAP_TEST_POTION test harness.
- Report hits@3 for each.
- Write `docs/plans/handoffs/<timestamp>-local-hybrid-search.md` with: what was built, the metrics table (binary before and after, index and models size, cold and warm build time, find p50 and p95, chunks, packages), the eval table, risks (notices file, young libraries, project-scope churn, x/text size), follow-ups, and a ## Todo section. Add the todo lines with tuxedo.
- Commit `docs(plans): add local hybrid search handoff`.
- Report **Checkpoint (d)**.

## Verification
- Four-target CGO_ENABLED=0 go build ./... passes; CgoFiles list identical to baseline
- go test ./... passes offline with fake Embedder; network-touch test uses t.Fatal transport
- TestDescribe / TestManCoversEveryCommand pass with find + reindex in safetyTable
- Proxy-blackholed /tmp/gap-dev find "review my PR" returns ranked results with vector: on
- hits@3 reported for bm25, vector, hybrid on the approved 10 queries
- Binary size before/after, index+models size, cold/warm build, p50/p95 of 20 finds, chunk count reported

## Validation Warnings
- `cmd/gap/uninstall_test.go` is marked modify but has no code_snippets. Read the file and paste the relevant code.
- `cmd/gap/AGENTS.md` is marked modify but has no code_snippets. Read the file and paste the relevant code.
- `go.mod` is marked modify but has no code_snippets. Read the file and paste the relevant code.
- `cmd/gap/uninstall_test.go` is listed as modify but no step has edits for it. Add concrete old→new diffs.
- `cmd/gap/AGENTS.md` is listed as modify but no step has edits for it. Add concrete old→new diffs.
- `go.mod` is listed as modify but no step has edits for it. Add concrete old→new diffs.

## Status
| Step | Status | Note |
|---|---|---|
| step-0 | done | plan, eval list, and dependency table approved |
| step-1 | done | worktree `.worktrees/feat-local-vector-search` on `feat/local-vector-search` from 01413d25; baselines: CgoFiles list empty, `CGO_ENABLED=0 -ldflags '-s -w'` binary 11818290 bytes (go1.27.4 darwin/arm64) |
| step-2 | done | added go-potion v0.2.0, bm25 v0.2.0, safetensors (indirect), x/text v0.24.0 to v0.25.0; testify v1.10.0 to v1.11.1 hashes in go.sum only; `CGO_ENABLED=0 go build ./...` passes on darwin and linux, amd64 and arm64; CgoFiles list still empty; throwaway `internal/find/deps.go` holds the imports. Checkpoint (b): waiting for Ed's OK |
| step-3 | done | `internal/find/chunk.go` (`IndexFormat`, `Chunks`, fence-aware ATX split, merge under 60 tokens, split over 500 at paragraphs then words) and `index.go` (`Key`, manifest, gob segments, `Load` skips corrupt segments, `GC`); `Lock` in `lock_unix.go`/`lock_other.go`. The function is `Chunks`, since Go cannot share the name with the `Chunk` type. `deps.go` stays until step-4 so tidy keeps bm25 and go-potion |
| step-4 | done | `query.go` (`Embedder`, `Retriever`, `BM25` drops Score==0, `Vector` cosine over stored rows, `Normalize` false on zero norm, `Search` turns vectors off for a nil embedder, a segment revision other than the embedder's, an embed error, or a zero query vector; best chunk per skill, RRF k=60 with 1-based ranks, sort by RRF then package and skill, k clamped), `model.go` (`Fetch` downloads to temp files, checks size and sha256, renames both, writes `verified` last after removing a stale one; `Verified` stats files and parses the marker revision only; digests in unexported `modelFiles`), `potion.go` (`OpenEmbedder`, `ReasonNoModel`); `deps.go` removed, `go mod tidy` leaves go.mod and go.sum unchanged. Pinned files at bf8b0566: model.safetensors 30236760 bytes sha256 f65d0f32…, tokenizer.json 683666 bytes sha256 e67e803f… |
| step-5 | done | `internal/find/find_test.go`: fake embedder hashes tokens into 256-d vectors; chunking (ATX headings, backtick, tilde and indented fences, merge forward and back, paragraph and word splits, metadata on every chunk), hand-computed RRF with skill collapse to the better heading and `nil` ranks, zero-score BM25 drop, hybrid on, zero query vector off, key stable under reorder and changed by package, commit, tree, SkillPath, Discover, From, names, resolved path, scope, model and IndexFormat, `Fetch` against httptest (bad sha256 and long body leave no marker or files, good bytes write the marker, failed refetch removes the old marker), `OpenEmbedder` with no model, corrupt segment skipped with a note, mixed vector revisions off without embedding the query; `go test ./internal/find/` passes offline |
| step-6 | done | `cmd/gap/find.go`: `findCmd` (read-only, `--k`, inspect group), hidden `reindexCmd` (`--no-model` skips the download and still uses a model already present), `buildIndex` (lock, key per package and scope, reuse, stale keep for a package without a verified store, `keep` set so sync's skipped packages keep their segments, GC), `indexAfterSync` (no download, never fails sync), `find.toml` scope reader; `SegmentInfo.Chunks` added for the stats; safetyTable `find` and `reindex`; uninstall preview, removal, and help name `~/.gap/index` and `~/.gap/models`; sync gains the `search index` step (`bar.add(-3)` stays right, since that step runs whenever packages are selected); cmd/gap/AGENTS.md ownership line. Throwaway-HOME smoke (store symlinked, `--no-model`): 15 packages, 1012 chunks, 13 rebuilt then 13 reused; `find` ranks BM25-only with `vector: off` and a JSON envelope with `null` vector ranks |
| step-7 | done | `cmd/gap/find_test.go` with a counting fake embedder in a throwaway HOME (two packages, `readyEnvReviewDistro`/`sourceRootFor`): sync writes the manifest and two segments; a second sync and `reindex --no-model` embed nothing and reuse 2; changing the lock tree or the names rebuilds only `tools`, while `find.toml` scope, the fake revision, and no model rebuild both (those keys are global), GC keeps two segment files; two projects keep separate `project:` scopes over a shared `home`; sync without a model never touches `~/.gap/models` under a `t.Fatal` transport; `find` under that transport ranks `do-todo` first in table rows and JSON, `vector: off` with the no-model reason and `"vector":null` ranks, `NOT_FOUND` with `gap reindex` retry and no writes without an index; real-model test behind `GAP_TEST_POTION=1` (optional `GAP_TEST_POTION_MODELS`). `uninstall_test.go` asserts the preview names `~/.gap/index` and `~/.gap/models` and both are removed. `bar.add(-3)` unchanged. `go vet ./...` clean; `go test -timeout 40m ./...` passes (cmd/gap exceeds go test's default 10m) |
| step-8 | done | Real HOME, `/tmp/gap-dev` (CGO_ENABLED=0). Cold `reindex` with model download 9.3s (15 packages, 13 indexed segments, 1012 chunks, 13 rebuilt); cold with model present 7.8s; warm 7.5s and 7.2s (0 rebuilt, 13 reused), `--no-model` warm 7.3s. Warm time is the effective-pins and store-state pass, not embedding (`gap status` on the same machine 47.7s). Packages: agent-reviews, chrome-devtools-axi, dev-skills, do-skills, forge, gh-axi, gh-stack, herdr, impeccable, plotter, pstack, typesafe-ai, visual-explainer; scopes `home` only. Offline proof: `HTTPS_PROXY=HTTP_PROXY=http://127.0.0.1:9 find "review my PR"` ranks do-git-pr-review first, JSON `"vector":"on"`. hyperfine 20 runs offline: p50 85.4 ms, p95 92.5 ms, peak RSS about 37 MiB. Sizes: `~/.gap/index` 2.8M, `~/.gap/models` 29M (model.safetensors 30240768 after potion's alignment rewrite, marker revision bf8b0566). Binary `-s -w`: 11818290 before, 12393586 after (+575296, +4.9%). CgoFiles list identical to baseline |
| step-9 | done | All 10 primary skills (and all 27 expected) are in the `home` scope. Eval ran each query once offline through `/tmp/gap-dev find --k 1000 --format json`; BM25-only and vector-only top 3 come from the per-retriever `bm25`/`vector` ranks in that output (the collapsed list ranks, equal to running each retriever alone), so no `--retriever` flag was added. hits@3: BM25 7/10, vector 10/10, hybrid 10/10; overlap 11/30, 15/30, 15/30; primary at rank 1: 7, 5, 8. Handoff `docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md`. Checkpoint (d): waiting for Ed's OK |

## Todo
```
(C) 2026-11-30 Prototype offline local hybrid skill search (gap find, gap reindex) +gap id:gap-local-vector-search note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-26-local-hybrid-search-plan.md
(B) 2026-12-01 Review local hybrid search Checkpoint (d) and decide whether to open a PR from feat/local-vector-search +gap id:gap-lvs-review dep:gap-lvs-eval @waiting Ed review note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
2026-12-01 Decide whether gap sync should fetch the embedding model once +gap dep:gap-local-vector-search @waiting Ed decision note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-26-local-hybrid-search-plan.md
2026-12-01 Add a third-party notices file before any release that ships local search +gap dep:gap-local-vector-search note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-11-26-local-hybrid-search-plan.md
2026-12-01 Document gap find and gap reindex in README, CONCEPTS, site docs, and the tldr page +gap dep:gap-lvs-review note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
2026-12-01 Cut warm gap reindex and the sync index step below 7 s (effective-pins and store-state pass, not embedding) +gap dep:gap-local-vector-search note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
2026-12-01 Decide whether gap search gains a --local mode that uses gap find +gap dep:gap-lvs-review @waiting Ed decision note:/Users/ed/Developer/Atlas/GAP/docs/plans/handoffs/2026-12-01-1741-local-hybrid-search.md
```
