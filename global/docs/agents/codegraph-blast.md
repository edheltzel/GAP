# CodeGraph indexing and blast radius

## Set up the project

Run `codegraph status` from the project root at setup or before the first non-trivial edit. If the CLI is unavailable, report setup as blocked. With permission, install it using `npm install -g @colbymchenry/codegraph`.

- Not initialized: run `codegraph init --local-only`. This builds the initial index and keeps `.codegraph/` out of Git.
- Initialized but missing a usable index: run `codegraph index` to rebuild it.
- Pending changes during ordinary work: run `codegraph sync` before relying on the graph. If the index is current, reuse it.

## After a major merge into `master`

Treat a feature, a substantial refactor, a change to shared interfaces or dependencies, or a change spanning packages as major. Count squash merges and fast-forwards too. If unsure, rebuild.

1. Confirm the main checkout is on `master`, contains the merge, and has no staged, unstaged or untracked changes to files CodeGraph will index. A remote merge alone does not update local files. If the checkout is behind or local edits prevent an accurate build, preserve them and report the rebuild as pending. Do not index the feature worktree instead.
2. At that checkout's root, run `codegraph init --local-only` if necessary, then **always run `codegraph index`**. This rebuilds the whole project from scratch, even if the watcher or an incremental sync reports no pending changes.
3. Wait for completion, including on large repositories. Run `codegraph status --strict`. Confirm the project, revision and source files still match the checkout you verified. Report the indexed revision only if those checks pass. Otherwise report the blocker.

## Before editing

- Use CodeGraph before non-trivial edits. Do not guess structure, callers, or conventions it can answer.
- Use `codegraph explore` for orientation and `codegraph impact` to identify affected code. Confirm exhaustive caller lists against source: the graph can miss calls.
- Do not trust the index for unfetched remote state. If the checkout is behind origin, ground truth is the remote tree, not the local index.
- Map callers, shared types, and config surfaces the change touches.
- If you skip a blast-radius pass, say why in one line (truly local, docs-only, or generated).

## Done

Name the affected callers, types and configuration or explain the waiver. Skipping an edit-time check never waives the post-merge rebuild.
