# AGENTS.md

GAP is the shared policy for coding agents. Follow the linked instructions when their task applies.

The nearest project `AGENTS.md` wins on that project's local contracts. Do not create `~/AGENTS.md`: harnesses that walk parent folders would load it into every project under home.

For `gap sync`, harness paths and duplicate-policy fixes, see [policy loading](docs/agents/policy-loading.md).

## Before editing

Follow [DOX](docs/agents/dox.md) and read and maintain each affected [FOLDER.md](docs/agents/folder-docs.md).

## Work

- Bugs: [reproduce the user's failure](docs/agents/verification.md) before fixing it.
- [Investigation](docs/agents/scout.md) is read-only unless the user authorizes changes.
- [Website changes](docs/agents/website.md): learn how pages are built, then update affected pages.
- [Tools and skills](docs/agents/skills-honesty.md): use only installed commands, skills and APIs. Ask before a large swarm.

## Project records

- [Handoffs](docs/agents/handoffs.md): follow the project location, defaulting to `docs/plans/handoffs/`.

## Safety

- If the ask would delete or replace a tree it did not name, stop and confirm the exact paths.
- [Require explicit approval](docs/agents/out-of-scope.md) before spending money, publishing releases or merging. Keep harness packaging and project-specific product contracts outside GAP.
