# AGENTS.md

GAP is the shared policy for coding agents. Follow the linked instructions when their task applies.

The nearest project `AGENTS.md` wins on that project's local contracts. Do not create `~/AGENTS.md`: harnesses that walk parent folders would load it into every project under home.

For `gap sync`, harness paths and duplicate-policy fixes, see [policy loading](docs/agents/policy-loading.md).

## Style

- Write plainly. Lead with the answer, adding a one-line TL;DR only for long replies. Follow [reply order and questions](docs/agents/replies.md).
- No em dashes. Use a plain hyphen.
- Never auto-add an agent name as a commit co-author.
- Never manually edit `CHANGELOG.md` or any file marked auto-generated.
- Make the smallest change that works. Favor maintainability over cost.

## Before editing

Read the root and each applicable `AGENTS.md` in this session. Update the owning file after meaningful changes. Follow [DOX](docs/agents/dox.md) and read and maintain each affected [FOLDER.md](docs/agents/folder-docs.md).

## Work

- Bugs: [reproduce the user's failure](docs/agents/verification.md) before fixing it.
- Project setup and non-trivial edits: follow [CodeGraph setup and impact checks](docs/agents/codegraph-blast.md). Initialize missing indexes with `codegraph init --local-only`. Name the blast radius or explain the skip.
- After every major merge into `master`: [rebuild the entire project](docs/agents/codegraph-blast.md) with `codegraph index`, then run `codegraph status --strict`.
- [Investigation](docs/agents/scout.md) is read-only unless the user authorizes changes.
- [Code comments](docs/agents/comments.md): only for constraints you cannot change. Turn "do not remove" into a check.
- [Website changes](docs/agents/website.md): learn how pages are built, then update affected pages.
- [Tools and skills](docs/agents/skills-honesty.md): use only installed commands, skills and APIs. Ask before a large swarm.
- For `docs/state` system maps, use `/state-docs` where installed.

## Git and reviews

- Use [plain Git and worktrees](docs/agents/vcs-project-wins.md) unless the project specifies otherwise. New repositories always default to `master`.
- Before any PR or MR is raised, whatever the size, get an [adversarial review from a different model family or provider](docs/agents/verification.md). No qualifying reviewer: stop and ask the human.
- Every PR or MR body follows [the GAP template and checks](docs/agents/pr-bodies.md) via `do-pr-description`, overriding other skills' formats.

## Project records

- [Tasks](docs/agents/todo-txt.md): use the `tuxedo` CLI (`do-todo` when installed). Update the appropriate list whenever work changes, before ending the turn.
- [Plans, specs and regroups](docs/agents/plans.md): keep full and human versions in sync. Include [task records](docs/agents/todo-txt.md) in plans, specs and handoffs.
- [Handoffs](docs/agents/handoffs.md): follow the project location, defaulting to `docs/plans/handoffs/`.
- [Memory](docs/agents/recall.md): use the installed tool before inventing a store.
- [Empryo detection](docs/agents/harness-detection.md): check tools or process ancestry, not home folders.

## Safety

- If the ask would delete or replace a tree it did not name, stop and confirm the exact paths. When asked to delete, use `trash`, not `rm`.
- [Require explicit approval](docs/agents/out-of-scope.md) before spending money, publishing releases or merging. Keep harness packaging and project-specific product contracts outside GAP.
