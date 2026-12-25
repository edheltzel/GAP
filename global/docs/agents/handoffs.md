# Handoffs

## Rules

- Resolve project root, then follow the nearest AGENTS/DOX handoff location.
- If the repo defines none, default to `$PROJECT_ROOT/docs/plans/handoffs/` (or the project's documented equivalent) and create it before writing.
- Never write handoffs only to `/tmp`, OS temp, home scratch, or harness install/config dirs.
- Name the handoff as the project or user prefers.
- End with the open work, in the project's chosen record format.
- Handoffs are local working files: never commit one, ignore the folder in git, and untrack any tracked one with `git rm --cached` so the file stays on disk.
- Report the final path.

## Done

The next agent can open the handoff from the path you reported.
