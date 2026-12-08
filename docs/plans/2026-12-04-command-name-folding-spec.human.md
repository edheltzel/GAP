# Command-name folding

```mermaid
flowchart LR
  A[Every claim] --> D[Compare in every destination]
  D --> E{Probe key, same folder}
  E -->|one entry, two owners| F[Refuse, name both owners]
  E -->|two entries| G[Publish]
  E -->|cannot tell| H[Refuse, no write]
```

## Goal

One command basename must not replace another package's file when the volume treats the two spellings as one file. If GAP cannot tell, it refuses before any write.

## Now

| | Result |
| --- | --- |
| CLI owner check | Exact basename. Safe. Misses real APFS aliases. |
| MCP key on master (#210) | Folds when unsure. Refused both HIGH bugs. Wrong on ExFAT `I`/`ı`. APFS NFC/NFD is right only through its NFD branch. |
| #213 tables | `cases.Fold` is not ExFAT or APFS. |
| #213 probes | HIGH: symlink HOME plus a missing command dir dropped the old claim. HIGH: a `0500` dir made `Guide.md` and `guide.md` look different, then the pin committed. |

## Next

Probe only inside a private directory on that volume, wherever the plan writes a command or changes a claim (pin-only updates too). Every claim is checked in every destination; no path, symlinked or literal, narrows it. Cost: a rare partial install can cause a safe false refusal. Any failed probe refuses. The CLI probes too, on the fetched tree before the store or pin changes, so a deleted owner's claim still blocks another spelling. MCP repeats the check inside its apply step. Each probe is bound to the folder it ran in and its case-folding flag; if either changes before the write, refuse. A missing folder is created from the probed parent and checked. Hard links with different names are not aliases. Check the owner before the bytes, on MCP and CLI, at plan time and write time. The proof GAP wrote a file is the SHA-256 already in the ledger; it counts only when the whole alias group agrees. No new ledger field, no migration.

Errors: `COMMAND_OWNER_CONFLICT` names both owners; `COMMAND_PROBE_UNCERTAIN` names the folder, the step, and any probe file left behind. Both reach the MCP client. A write-time refusal after the store and lock landed is a partial receipt, not `not_started`.

## Red team

| Attack | Holds by |
| --- | --- |
| Symlink HOME, dir removed (HIGH A) | Missing dir keeps the claim |
| Symlink HOME retargeted, even onto another destination | Symlinked claim checked in every destination (was a hole) |
| `0500` dir, `guide.md` vs `Guide.md` (HIGH B) | Probe fails, refuse before store and lock |
| Future code ignores a failed probe | Every caller returns the error; fault-injection rows catch a dropped one |
| Pin-only update, no command written | Still probed (was a hole) |
| CLI alias with identical bytes | Live `SameFile` owner check first (was a hole) |
| Same owner renames `Guide.md` to `guide.md` | One digest per alias group; a split old ledger is untracked (was a hole) |
| First owner's file deleted, new spelling arrives | Claim still checked by probe key on CLI and MCP (was a hole) |
| Conflict after store and lock landed | Partial receipt (was a hole) |
| NTFS 8.3 short names | Where short names can exist, the probe never decides a `~1`-shaped name; live check or refuse. APFS and ext4 probe normally |
| Harness symlink retargeted between probe and write | Refuse with `identity`, never an owner conflict (was a hole) |
| ext4 `casefold` switched on after the probe | Refuse with `casefold` (was a hole) |
| Explicit `gap pin`, cached store | Checked before `gap.lock` changes (was a hole) |
| Hard-linked `A.md` and `B.md` | Separate entries; only the replaced one gets a new digest |
| Symlinked `$HOME/.pi` on a pin-only update | Probe walks the operator root first; refuses, creates nothing |
| Removed global command | Kept as master: digest proves GAP's own bytes |
| GAP renames its own global command | Old spelling's digest still vouches; a package takeover drops stale global aliases |
| Literal `.claude/commands` symlink retargeted | Claim still checked everywhere (was a hole) |
| Reused inode number | Ledger digest, not inode (draft's inode record could not tell) |
| Old ledger, normal update | Works as on master (draft would have blocked every update) |
| Foreign alias with identical bytes | Owner checked first (was a hole) |

## Risks

| Risk | Response |
| --- | --- |
| Probe cannot be created | Refuse. Do not fall back to the raw name. |
| Fold table merges `ß`/`ss` or Turkish `I` | No fold table. `SameFile` decides. |
| One volume folds, another does not | Per directory. Never one key for all of HOME. |

Full matrix and steps: [2026-12-04-command-name-folding-spec.md](2026-12-04-command-name-folding-spec.md).

## Todo

(D) 2026-12-02 Command-name case and Unicode equivalence across filesystems: master uses strict exact matching (safe, refuses before writes). Two attempts in PR213 (folding tables, destination probes) each introduced HIGH ownership regressions (symlinked HOME missing directory, denied probes missing APFS aliases). Needs a design spec before another attempt id:gap-command-name-folding report:.empryo/tmp/tabs/tab-mx409k9ar1e8/review213b-proof/REPORT.md +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-04-command-name-folding-spec.md owner:Saga @crew branch:docs/command-name-folding-spec head:a1cf9188 roborev:934-open spec:docs/plans/2026-12-04-command-name-folding-spec.md @waiting Ed decides build or not
