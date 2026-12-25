# AGENTS.md

GAP is a shared policy for coding agents. Follow the linked instructions when their task applies.

The nearest project `AGENTS.md` wins on that project's local contracts. Do not create `~/AGENTS.md`: tools that walk parent folders would load it into every project under home.

This file is installed by `gap sync`. The GAP README says where it is written.

## Your workflow

Reply style, review, PR templates, plan format, version control, comments, commit attribution, release records, record systems, memory, naming conventions and which agent workflows need approval are yours to set. Put them in your personal GAP config or the project's `AGENTS.md`. Where neither says, follow the project's existing practice.

## Work

- Read the root and each applicable `AGENTS.md`. Follow [DOX](docs/agents/dox.md) and maintain each affected [FOLDER.md](docs/agents/folder-docs.md).
- Keep changes within the requested scope.
- Answers are accurate and readable, and back claims with evidence.
- Bugs: [reproduce the failure](docs/agents/verification.md) before fixing it, and run the checks that prove the change.
- Before non-trivial edits, map the callers and name the blast radius.
- For third-party APIs, read the [current docs](docs/agents/library-docs.md) for the version in use.
- [Investigation](docs/agents/scout.md) is read-only unless the user authorizes changes.
- [Website changes](docs/agents/website.md): learn how pages are built, then update affected pages.
- [Tools and skills](docs/agents/skills-honesty.md): never invent a skill, command or API, or claim one is installed without checking; name a missing one as missing. Ask before work that widens scope, spends money or starts many agents.
- [Renames](docs/agents/naming.md) are complete: callers, docs and tests change together.
- Follow the project's or user's comment standards.
- Do not hand-edit files marked generated. Follow the project's release-record process.

## Version control and reviews

- Follow the project's version-control process. In a shared checkout, never discard or overwrite others' changes.
- Follow the project's or user's commit attribution policy.
- Before raising a PR, meet the project's or user's review requirements and record what was checked.
- PR bodies follow the project's or user's template and describe the change and its evidence accurately. Never overwrite a body a person wrote without approval.

## Records

- Keep the project's work records current, and include relevant open work, dependencies and holds in durable plans, specs and handoffs, in the project's chosen format.
- Plans and specs follow DOX, live where the project keeps them ([placement](docs/agents/docs-placement.md)), and stay current with the work.
- [Handoffs](docs/agents/handoffs.md): follow the project location, defaulting to `docs/plans/handoffs/`.
- [Memory](docs/agents/memory.md): follow the project's or user's memory and record policy. Check relevant existing records before re-asking a settled question.

## Safety

- If the ask would delete or replace a tree it did not name, stop and confirm the exact paths. Prefer a recoverable delete.
- [Require explicit approval](docs/agents/out-of-scope.md) before spending money, publishing releases or merging. Keep harness packaging and project-specific product contracts outside GAP.
