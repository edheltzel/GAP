# CodeGraph indexing and blast radius

## Set up the project

Run `codegraph status` from the project root at setup or before the first non-trivial edit. If the CLI is unavailable, report setup as blocked. With permission, install it using `npm install -g @colbymchenry/codegraph`.

- Before reusing or syncing an index, compare the reported `Project` with the current checkout's root using canonical paths. A nested worktree can report its parent's index as current. If uninitialized or mismatched, run `codegraph init --local-only` at the intended root. This builds a local index outside Git tracking. Run `codegraph status` again and stop if the root still differs.
- Initialized but missing a usable index: run `codegraph index` to rebuild it.
- Pending changes during ordinary work: run `codegraph sync` before relying on the graph. If the index is current, reuse it.

## After a major merge into `master`

Treat a feature, a substantial refactor, a change to shared interfaces or dependencies, or a change spanning packages as major. Count squash merges and fast-forwards too. If unsure, rebuild.

1. Confirm the main checkout is on `master` and contains the merge. If behind and authorized, fetch the project's `master`, verify the fetched commit includes the merge and fast-forward with `git merge --ff-only --no-overwrite-ignore <verified-sha>`. Preserve local edits, including any pending task record. If blocked, record the pending rebuild with the merge revision and resume at this step on the next safe local update. Never substitute the feature worktree.
2. Check that no staged, unstaged or untracked edits affect the files to index. If they do, defer as in step 1. Check the reported project and initialize as above, then **always run `codegraph index`** from the updated root. A watcher or incremental sync never replaces this full rebuild.
3. Wait for completion, including on large repositories. Run `codegraph status --strict`. Confirm the project, revision and source files still match the checkout you verified. Report the indexed revision only if those checks pass. Otherwise report the blocker.

## Before editing

- Use CodeGraph before non-trivial edits. Do not guess structure, callers, or conventions it can answer.
- Use `codegraph explore` for orientation and `codegraph impact` to identify affected code. Confirm exhaustive caller lists against source: the graph can miss calls.
- Do not trust the index for unfetched remote state. If the checkout is behind origin, ground truth is the remote tree, not the local index.
- Map callers, shared types, and config surfaces the change touches.
- If you skip a blast-radius pass, say why in one line (truly local, docs-only, or generated).

## Done

Name the affected callers, types and configuration or explain the waiver. Skipping an edit-time check never waives the post-merge rebuild.
