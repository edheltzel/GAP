# Command-name folding

```mermaid
flowchart LR
  A[Claim] --> B{Both dirs exist and differ?}
  B -->|yes| C[Different directory]
  B -->|no, missing or same inode| D{Writable private probe?}
  D -->|aliases| E[One owner, refuse the second]
  D -->|two files| F[Publish both]
  D -->|cannot tell| G[Refuse, no write]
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

Probe only inside a private directory on that volume, and only where the plan writes. Keep a historical claim when its directory is missing, the same inode, or no current destination at all. Any failed probe refuses. Check the owner before the bytes. The proof GAP wrote a file is the SHA-256 already in the ledger, not the inode. No new ledger field, no migration.

## Red team

| Attack | Holds by |
| --- | --- |
| Symlink HOME, dir removed (HIGH A) | Missing dir keeps the claim |
| Symlink HOME retargeted elsewhere | Orphan claim checked in every destination (was a hole) |
| `0500` dir, `guide.md` vs `Guide.md` (HIGH B) | Probe fails, refuse before store and lock |
| Future code ignores a failed probe | Key returns an error, no silent raw name |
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

(D) 2026-12-02 Command-name case and Unicode equivalence across filesystems: master uses strict exact matching (safe, refuses before writes). Two attempts in PR213 (folding tables, destination probes) each introduced HIGH ownership regressions (symlinked HOME missing directory, denied probes missing APFS aliases). Needs a design spec before another attempt id:gap-command-name-folding report:.empryo/tmp/tabs/tab-mx409k9ar1e8/review213b-proof/REPORT.md +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-04-command-name-folding-spec.md
