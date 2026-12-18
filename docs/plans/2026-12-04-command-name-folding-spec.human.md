# Command-name folding

```mermaid
flowchart LR
  A[Every claim] --> D[Compare in every destination]
  D --> E{Probe key, same folder}
  E -->|one entry, two owners| F[Refuse, name both owners]
  E -->|two entries| G[Check apply gates]
  E -->|cannot tell| H[Stop and report effects]
```

## Goal

One command basename must not replace another package's file when the volume treats the two spellings as one file. If GAP cannot tell in planning, it refuses before managed writes. If a check fails during apply, it stops and reports what already landed.

## Now

| | Result |
| --- | --- |
| CLI owner check | Exact basename. Misses real APFS aliases. |
| MCP key on master (#210) | Folds when unsure. Refused both HIGH bugs. Wrong on ExFAT `I`/`ı`. APFS NFC/NFD is right only through its NFD branch. |
| #213 tables | `cases.Fold` is not ExFAT or APFS. |
| #213 probes | HIGH: symlink HOME plus a missing command dir dropped the old claim. HIGH: a `0500` dir made `Guide.md` and `guide.md` look different, then the pin committed. |

## Next

Implementation is parked until a shipped failure reproduces and the design gets independent review. The two regressions above were in #213.

Probe a private directory wherever a command, claim, or alias-based ledger evidence changes. In each destination touched by the plan, compare all historical claims under that destination’s own keys, including deleted files and paths through old symlinks. Do not probe non-targets. Include applicable ledger-only spellings as evidence, not owners. Hard links under distinct names stay separate. If two harness paths lead to the same entry for the same export, write it once and checkpoint both paths. For a missing shared directory, prove both paths go through the same parent and create the directory once; refuse if it appears externally. Check ownership before comparing bytes.

CLI sync validates verified cached or temporary manifests before promoting missing stores. CLI add, update, and sync check all planned command writes before any configuration, registration, pin, or store changes, even if only the content changes. A pin-only change still probes without creating a harness directory. Recheck directory identity and folding before committing commands, claims, ledger changes, or pins, even if no command file is written. If the destination can change its folding mode between validation and publishing the command or its claim, refuse unless GAP can guard that interval. Planning and pin-only apply never create missing harness directories.

**Release gate:** For a missing command, publish atomically without replacing a file that appears late. For an occupied command, GAP must be able to prevent replacement of an unexpected entry. Today's exchange checks after displacement and does not meet this rule. Refuse unsupported occupied writes before managed changes; do not ship this as a compatible command update until the gate passes, including on a separate mount. Stage recovery on the destination volume, not across a rename into HOME.

Commit each command's digest and applicable claim before advancing to the next destination so a later failure does not turn finished work into an untracked file. Recover interrupted checkpoints separately, with their own receipt and verified file and ledger evidence, never just matching payload bytes. The existing digest ledger format stays unchanged.

Errors: `COMMAND_OWNER_CONFLICT` names both owners; `COMMAND_PROBE_UNCERTAIN` names the folder and failed step, and the retained probe location only when known. A duplicate export names the two exports, not two owners. An untracked command reports a bounded HOME-relative path. A definite refusal after any managed change returns a partial receipt. Unknown effects take precedence. Both receipts preserve the bounded refusal message.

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
| Conflict after an earlier command landed | Partial receipt; the completed command retains durable proof |
| NTFS 8.3 short names | Where short names can exist, the probe never decides a `~1`-shaped name; live check or refuse. APFS and ext4 probe normally |
| Harness symlink retargeted between probe and write | Refuse with `identity`, never an owner conflict (was a hole) |
| ext4 `casefold` switched on after the probe | Refuse with `casefold` (was a hole) |
| Explicit `gap pin`, cached store | Checked before `gap.lock` changes (was a hole) |
| Hard-linked `A.md` and `B.md` | Separate entries; only the replaced one gets a new digest |
| Symlinked `$HOME/.pi` on a pin-only update | Probe walks the operator root first; refuses, creates nothing |
| Removed global command | Automatic takeover requires exact spelling and unanimous matching evidence. CLI approval and backup still require guarded replacement. |
| GAP renames its own global command | Old spelling's digest still vouches; a package takeover drops stale global aliases |
| Literal `.claude/commands` symlink retargeted | Claim still checked everywhere (was a hole) |
| Reused inode number | Ledger digest, not inode (draft's inode record could not tell) |
| Old ledger, normal update | No migration; occupied writes still need the release gate |
| Foreign alias with identical bytes | Owner checked first (was a hole) |

## Risks

| Risk | Response |
| --- | --- |
| Probe cannot be created | Refuse. Do not fall back to the raw name. |
| Fold table merges distinct names | Probe each target. A shared inode alone cannot distinguish aliases from hard links. |
| One volume folds, another does not | Per directory. Never one key for all of HOME. |

Every matrix row needs coverage; a skipped volume is not a pass. Full matrix and steps: [2026-12-04-command-name-folding-spec.md](2026-12-04-command-name-folding-spec.md).

## Todo

(E) 2026-12-02 Command-name case and Unicode equivalence across filesystems; parked until a reproducing failure exists +gap id:gap-command-name-fold
