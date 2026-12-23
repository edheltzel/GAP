# AGENTS.md

## Purpose

Implementation plans, requirements, and handoffs for this repo. One plan file is not a DOX boundary.

## Ownership

- Plans and requirements live in `docs/plans/` as dated Markdown.
- Handoffs live in `docs/plans/handoffs/`. That is the handoff location for this repo. The folder is git-ignored: handoffs are local, never committed.
- `docs/solutions/` is not a plan. Its frontmatter contract stays in the root `AGENTS.md`.

## Local Contracts

- A plan is a pair: `YYYY-MM-DD-<slug>-plan.md` for agents and `YYYY-MM-DD-<slug>-plan.human.md` for the human, with an optional `YYYY-MM-DD-<slug>-plan.human.html`. A design spec uses the parallel `YYYY-MM-DD-<slug>-spec.md` and `YYYY-MM-DD-<slug>-spec.human.md` names. Follow [plans.md](../../global/docs/agents/plans.md).
- A handoff name is timestamped and descriptive. Follow `global/docs/agents/handoffs.md`.
- End every plan, spec, and handoff with `## Todo` followed by raw todo.txt lines. Copy an existing task unchanged, including its absolute `note:` path, or add the new line to the task list with tuxedo. Keep an agent document and its human pair synchronized.
- Never write a handoff only to `/tmp`, a harness install directory, or home scratch.
- Report the final path.

## Work Guidance

- Follow `global/docs/agents/handoffs.md` when writing a handoff.

## Verification


## Child DOX Index

None.
