# PR bodies

## Rules

- Every pull or merge request body uses the shape in the `do-pr-description` skill's `template.md`, in this order: `## TL;DR`, `## Screenshots` when anything visual changed, `## Files`, then an optional `Start here:` line. Only a ticket line or `Stacked on #N` may come before the TL;DR.
- The TL;DR is two sentences: what was wrong, missing, or impossible, with a concrete example, then what is different now. One more sentence may carry a necessary why. No other prose sections.
- The Files table has one row per changed file and one verb clause per row. Mechanical groups (snapshots, lockfiles, locale copies, renames) collapse into one glob row.
- This is an exact, template-only PR-body contract. A skill that composes PR bodies, such as `ce-commit-push-pr` Step 4, `do-commit`, or `do-gh-stack`, writes this shape instead of its own and adds no sections. Its rule against listing changed files does not apply.
- Screenshots: before from a worktree at the merge base, after from the branch, with matching viewport, theme, data, and crop. Upload through the forge (`gh pr create --attach` on GitHub). Never commit images to the feature branch.
- Never overwrite a PR body a person wrote unless asked. Bodies the skill writes end with `<!-- do-pr-description -->`.
- Check a body with the skill's `scripts/check-body.py` before and after posting.
- When `do-pr-description` is not installed, still write this shape by hand.

## Done

The posted body passes `check-body.py --posted`, and the PR page shows every image.
