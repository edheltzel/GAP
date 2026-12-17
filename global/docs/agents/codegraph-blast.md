# CodeGraph indexing and blast radius

## Set up the project

Run the CLI from the project root, not a package subdirectory. At setup or before the first non-trivial edit, run `codegraph status`.

- Not initialized: run `codegraph init --local-only`. This builds the initial index and keeps `.codegraph/` out of Git.
- Initialized but missing a usable index: run `codegraph index` to rebuild it.
- Pending changes during ordinary work: run `codegraph sync` before relying on the graph. If the index is current, reuse it.

## After a major merge into `master`

Treat a feature, a substantial refactor, a change to shared interfaces or dependencies, or a change spanning packages as major. Count squash merges and fast-forwards too. If unsure, rebuild.

1. Confirm the main checkout is on `master` and contains the merged change. A remote merge alone does not update the local files. If the checkout cannot be updated safely, report the pending rebuild. Never discard local changes or index the feature worktree instead.
2. At that checkout's root, run `codegraph init --local-only` if necessary, then **always run `codegraph index`**. This rebuilds the whole project from scratch, even if the watcher or an incremental sync reports no pending changes.
3. Wait for completion, including on large repositories. Run `codegraph status --strict` and confirm it reports the intended project and exits successfully. Report the merged revision and result. If the CLI is missing or a command fails, report the blocker rather than claiming the graph is current.

## Before editing

- Use CodeGraph before non-trivial edits. Do not guess structure, callers, or conventions it can answer.
- Use `codegraph explore` for orientation and `codegraph impact` to identify affected code. Confirm exhaustive caller lists against source: the graph can miss calls.
- Do not trust the index for unfetched remote state. If the checkout is behind origin, ground truth is the remote tree, not the local index.
- Map callers, shared types, and config surfaces the change touches.
- If you skip a blast-radius pass, say why in one line (truly local, docs-only, or generated).

## Done

Name the affected callers, types and configuration or explain the waiver. Skipping an edit-time check never waives the post-merge rebuild.
