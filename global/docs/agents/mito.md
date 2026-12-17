# Mito requests

Only apply these routes when Mito coordinates the request. If a required skill, reference, snapshot or check is unavailable, report the blocker. Never bypass a gate. Routing grants no permission to push, post or merge.

## Project status

For “where are we?”, “check in” or “regroup”, take one live snapshot of the current window's open projects and running tabs. Resolve scope before delegating:

- “This project” means the current project only.
- Named projects mean exactly those projects. Expand a named scope to all projects only on explicit request.
- An unscoped request covers every distinct open project in this window.

Delegate `do-regroup` once per selected project. Each lane reports only its assigned project, with a full agent report and a short human overview. No side audits or edits to `todo.txt` or `done.txt`.

Before sending the combined reply, follow `references/mito.md` in the installed `do-regroup` skill. Run `check-reply.py` against the snapshot, sources and reports. Send only after it passes.

## Single-branch pull requests

Use `do-commit` for the requested mode and `do-pr-description` for the [PR body](pr-bodies.md). A different model from the author must review and clear the outgoing changes before any push.

Follow the skill's `check-body.py` instructions. Check the draft before posting. For a body-only request, stop at the checked draft. After authorized posting, fetch the posted body and rerun the check with `--posted` against the same base and head.
