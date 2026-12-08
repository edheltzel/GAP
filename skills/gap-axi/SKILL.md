---
name: gap-axi
description: Operate GAP, the global agent policy CLI, from any agent through its live agent interface. Use when a task involves the gap command, publishing the agent policy, or adding, updating, checking, or restoring agent skills and packages with gap.
user-invocable: false
---

# GAP for agents

Do not rely on remembered `gap` syntax. Ask the installed binary:

1. `gap axi` prints live state in one call: version, GAP checkout, project, harnesses and their policy, package counts with drift and new commits, a command index, and next steps.
2. `gap describe <command>` prints that command's arguments, flags, safety, and examples. `gap describe` alone lists every command and the error codes.

Run every other gap command with `--axi` (TOON) or `--format json`. In that mode gap never reads stdin and prints one result with `ok`, `data` or `output`, and `next_steps`.

`gap search <query>` asks skills.sh and prints a `gap add` line per skill. `gap search` with no query, or `gap search --packages`, lists the known packages in `catalog.toml`.

On failure, read `error`:

- `INTERACTION_REQUIRED`: a person must decide. Run `retry_cmd` only when its added flag is what the user asked for; otherwise ask the user.
- `UNTRUSTED_HOOK`: never add a repo to `[trust]` on your own; ask the user.
- Any other code: follow `hint` and `retry_cmd`. `mutated: true` means gap wrote something before it stopped. A missing or unreadable search index retries as `gap reindex --keywords`, which rebuilds the keyword index from installed skills and never uses the network. Do not run `gap sync --yes` to repair the index.

Before a command whose `safety.read_only` is false, tell the user what it will change.
