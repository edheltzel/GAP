# Command-name case and Unicode equivalence

Date: 2026-12-04
Status: design only. No implementation is authorized by this document.
Task: `id:gap-command-name-folding` in `todo.txt`.
Proof: `.empryo/tmp/tabs/tab-mx409k9ar1e8/review213b-proof/REPORT.md` against PR head `dc826dff` and master `60621707`.
Related: [2026-12-01-gap-mcp-spec.md](2026-12-01-gap-mcp-spec.md) (receipt states, `not_started`, `mutated: false`). PR #210 (`2dba6f29`) and PR #213 (`e709e05d`, head reviewed at `dc826dff`).

This spec authorizes no code change, no sync, no push, and no merge. The next implementation starts only after an independent review of this design.

## Problem

A command file is one basename copied to each harness command directory (`cmd/gap/harness.go` `commandDests`: `.claude/commands`, `.pi/agent/prompts`, `.omp/agent/commands`). Two packages, or a package and `global/commands`, must not both own a name the destination filesystem treats as one file.

Ownership today is a string compare of those basenames, after an optional key function. On a case-sensitive, normalization-sensitive volume, `Guide.md` and `guide.md` are two files and two owners. On default APFS they are one file. On HFS+ (and APFS normalization-insensitive volumes) `Café.md` (NFC) and `Cafe\u0301.md` (NFD) are one file. A key that is too coarse refuses a legal pair. A key that is too fine lets the second publisher replace the first publisher's file and then record the new owner.

The safe side is refusing before any managed write. The reviewed MCP contract is `not_started` and `mutated: false`, with the error naming both owners (`published by both`). A wrong key that lets the plan commit is an ownership bug, not a UX bug.

## What master actually does

The task text says master uses strict exact matching. That is true of the claim path the proof called safe, and false of the MCP planning key.

| Path | Where | Behavior |
| --- | --- | --- |
| CLI claim check | `checkResolvedCommandOwners` calls `checkCommandClaims` with `func(name string) string { return name }` (`cmd/gap/main.go`, master and the review baseline) | Exact byte match of the basename. `Guide.md` and `guide.md` never collide. Historical claims are compared even when the recorded directory is missing. |
| MCP planning key | `commandNameKey` in `cmd/gap/mcp_server_command_case.go`, shipped in #210 (`2dba6f29`) and still on master `6acc6f73` | One key for every command destination. Any unreadable, missing, or non-sensitive ancestor returns `foldedCommandName`. Only when every probed directory is case-sensitive does it keep exact case, and then it may still fold NFC/NFD. |

`foldedCommandName` is `NFD(casefold(NFD(name)))` via `golang.org/x/text/cases` and `unicode/norm`. That is a full Unicode case fold, not ASCII `ToLower`. It maps `İ`/`I`/`i`/`ı` under Turkish and default Unicode rules, and it maps `ß` to `ss`.

The #210 key is safe against the two HIGH cases only because it over-folds: when a directory is missing or a probe cannot be trusted, it treats more names as the same file and refuses. It is not strict. It also has its own HIGH-class hole in the other direction: one case-insensitive destination forces `foldedCommandName` for every destination, so a second, case-sensitive destination can no longer publish a pair the volume would keep as two files. And a sensitivity probe that only `Readdirnames(64)` (`observedCommandSpelling`) can miss the sibling that would prove an alias, then report the volume as sensitive and keep exact keys.

Strict exact matching stays the fallback this spec requires. It is the CLI key, and it is what the #213b baseline used when it refused both regressions. It is not what `commandNameKey` does on an unknown home.

## Filesystems

Equivalence is a property of one directory, not of the host OS. Two destinations under one `HOME` can sit on different volumes.

| Volume | Case | Normalization | What must collide | What must stay distinct |
| --- | --- | --- | --- | --- |
| APFS default (case-insensitive, normalization-insensitive) | insensitive | insensitive (NFC and NFD are one file) | `Guide.md`/`guide.md`; `Café.md`/`Cafe\u0301.md`; `Σ.md`/`ς.md`/`σ.md` where the volume says so | Names the volume keeps as two inodes, including `I.md` and `İ.md` when a native probe says they differ |
| APFS case-sensitive | sensitive | still normalization-insensitive on current macOS | `Café.md`/`Cafe\u0301.md` | `Guide.md`/`guide.md` |
| HFS+ | insensitive | NFD-insensitive (filenames stored decomposed) | NFC/NFD pairs and case pairs | Same as default APFS for case; do not assume HFS+ still exists on the test machine. Cover it with an NFD fixture plus the APFS normalization probe |
| ExFAT (Darwin) | insensitive, but not Unicode case fold | sensitive | `Guide.md`/`guide.md` | #213b `exfat-head.txt`: `K`/`Kelvin` conflict denied; `I`/`ı` (dotless i) allowed as an update. Do not use `cases.Fold()` here |
| ext4, XFS, f2fs, tmpfs default | sensitive | sensitive (byte names) | nothing but the same byte string | `Guide.md`/`guide.md`, NFC/NFD, `ß`/`ss` |
| ext4/f2fs with `casefold` (`FS_CASEFOLD_FL`, utf8) | insensitive, Unicode, per directory | sensitive unless the volume says otherwise | case pairs inside that directory only | a sibling directory without the flag |
| OverlayFS | whatever the upper layer is | whatever the upper layer is | do not classify from `statfs` alone | #210 already refused to invent a probe file on unknown overlay |
| NTFS via WSL (`drvfs` on `/mnt/c`) | insensitive | Windows stores NFC-ish names; WSL drvfs has hidden aliases | case pairs, and NFC/NFD when `lstat` says one inode | a name WSL reports as a different inode. No NTFS case-fold table |

Not in scope: network filesystems whose `lstat` lies across the wire, and any volume where creating a temporary name can replace an existing file. Those refuse.

Darwin case comes from `_PC_CASE_SENSITIVE` (`pathconf` 11) in `mcp_server_command_case_darwin.go`. That flag does not answer normalization. Linux magic numbers in `mcp_server_command_case_linux.go` answer only the types listed there, and a failed `FS_IOC_GETFLAGS` already falls through to observation. Magic numbers are hints. The decision is still per directory, and a hint that disagrees with an observed identity is uncertainty, not a license to fold.

## Threat model

The asset is a command file plus the ownership ledger entry that names it. GAP may replace a file only when the ledger says this publication already owns that identity, or the destination is absent and no recorded claim aliases it.

Never:

- overwrite a file whose inode (or directory identity, for a recorded path) belongs to another owner, including when the other spelling is `Guide.md` vs `guide.md`;
- record a new owner for a path another package already recorded, including when that path is spelled through a symlink to `HOME` and the file or its parent directory is currently absent;
- delete, rename, or truncate a pre-existing command while probing;
- leave a probe file or probe directory behind after a refusal or a commit;
- treat "I could not look" as "these names are different".

Allowed:

- refuse before the first managed write (`not_started`, `mutated: false`) when two claims alias and the owners differ;
- publish both names when the destination has proved they are different files;
- keep publishing when the only loss is a freshness check GAP can retry without touching the destination.

Uncertainty is refusal. A denied `open`, a short directory listing, an `lstat` error other than `ENOENT`, a vanished probe, or a cleanup failure all stop the plan. They do not select the exact-match key and continue.

Out of scope: skill-directory ownership, request-id case (already case-sensitive on every filesystem in the MCP spec), and changing ledger bytes that are already recorded. A historical path stays the path that was recorded. Equivalence is decided at compare time.

## Why the two PR #213 attempts failed

#213 (`fix/mcp-followups-3`, reviewed at `dc826dff`) replaced the #210 key. The commits that matter:

| Attempt | Commit | Idea | HIGH result, reproduced on `dc826dff`, refused on master `60621707` |
| --- | --- | --- | --- |
| 1. Folding tables | `56b8ef7e`, `b96e1656` | Split case and normalization. `cases.Fold()` only when the directory is case-insensitive. `NFD` only when it is normalization-insensitive. Per-destination keys. | A table is not the volume. ExFAT is case-insensitive and still keeps `I` and `ı` apart. `cases.Fold()` merges them. APFS normalization is not `NFD()`. The table also still answered "unknown" with a fold, which is the same lie as a failed probe. |
| 2. Destination probes | `f27216b5`, then `dc826dff` | Private same-filesystem directory `.gap-command-<random>`, mode `0700`. `O_CREATE\|O_EXCL` the candidate name, then `O_EXCL` the other spelling. `os.SameFile` assigns one key. | Two holes below. Pullfrog final-head review 6151881703 confirmed both HIGH. |

### Failure A: symlinked HOME, missing directory

`TestReview213BMissingLinkedClaim` (`review213b-proof/risks_test.go`).

1. `HOME` is a real directory. `home-alias` is a symlink to it.
2. Ownership is recorded for `commandDests(alias, "guide.md")`, so the ledger path is spelled through the symlink.
3. The file and its parent command directory are removed.
4. Policy sync publishes `global/commands/guide.md` into the real `HOME`.

On `dc826dff`, `checkCommandClaims` (`cmd/gap/main.go` around the line the report cites as 486) skips a historical claim when `dir != "" && recorded != dir && !sameFile(recorded, dir)`. `sameFile` is `os.Stat` plus `os.SameFile` (`cmd/gap/skills.go`). Stat of a missing directory is an error, so `sameFile` returns false. The filter treats "missing" as "different directory" and drops the claim. The incoming `guide.md` is not seen as already owned. Sync commits it at the previous owner's recorded path. The next sync then blocks, because the ledger now disagrees with itself.

Master refuses: the baseline `checkCommandClaims` has no directory filter, so the historical basename is still claimed and the second publisher loses before a write.

The repair in `dc826dff` ("compare existing recorded directories by identity when their paths differ") is what dropped the claim. Identity is the right idea only when both directories exist. A missing ancestor is not evidence they differ.

### Failure B: denied probe, APFS alias

`TestReview213BDeniedProbe`.

1. Native case-insensitive destinations. `Guide.md` is written and `os.SameFile` confirms `guide.md` is the same inode. Package `previous` owns `Guide.md`.
2. Each command directory is `chmod 0500` (read and execute, no write).
3. Package `demo` updates with `commands/guide.md`.

`openCommandProbe` creates the probe with `Mkdir` in the destination parent. On `0500` that fails, so the probe is nil. `(*commandProbe).key` (`mcp_server_command_case.go` 49-51 at `dc826dff`) returns the raw name when `p == nil`. `Guide.md` and `guide.md` get different keys. The claim check allows the update. The plan commits `demo`'s store and lock even though the destination file is unwritable (`report: ownership-head.txt`; the second mutation commits store plus distro lock). The file still belongs to `previous`.

Master refuses because the unreadable destination makes `commandNameKey` return `foldedCommandName`, so the two spellings collide and preflight names both owners.

A second hole sits in the same function: `OpenFile` errors other than `EEXIST` (including `EACCES` on the file itself) also keep the raw name. `IsNotExist` on the sibling is the only negative result that may mean "different file", and only after a successful create of the first spelling in a private directory. Any other error is uncertainty.

The probe's own cleanup test (`TestReview213BProbePrivateCleanup`) passed: the private directory did not clobber an existing `Guide.md`. The bug is the nil fallback, not the create.

## Candidate designs

### A. Keep today's split forever

CLI stays exact. MCP keeps `foldedCommandName` unless every destination proves it is case-sensitive.

- Plus: already shipped; refused both HIGH cases in the #213b baseline.
- Minus: over-folds. One insensitive destination folds every destination. `ß` collides with `ss` on ext4. `I` collides with `ı` and with `İ` on ExFAT, where #213b showed they are distinct. A 64-entry sample can miss an alias and then under-fold. Does not fix the product bug on APFS case-sensitive volumes, where NFC and NFD still alias and this key returns the raw name once `pathconf` says case-sensitive.

### B. Pure identity, no table

For each destination directory, create a private probe directory on that same volume and learn aliases only from `os.SameFile`. No `cases.Fold`, no `NFD`, no `statfs` classification.

- Plus: matches ExFAT, APFS, and casefold ext4 without a table. One directory cannot poison another.
- Minus: this is attempt 2. It is safe only if every failure refuses. Creating a directory needs write access the destination may not have (`0500`). A missing command directory cannot be probed in place. Symlinked ledger paths still need a separate identity rule.

### C. Recommended: ancestor identity for claims, private probe for live names, exact key on any doubt

Three rules, applied per destination, before any managed write.

1. **Historical claims survive a missing path.** Compare a recorded command to this destination when the recorded directory and this directory are the same inode, or either path cannot be statted. Skip it only when both directories exist, both stats succeed, and `os.SameFile` is false. A symlink spelling of `HOME` is the same directory when the inode matches. Absence is not difference. This is the negation of the `dc826dff` filter, which skipped on `sameFile == false` and therefore skipped on stat errors.
2. **Live alias keys come from a private probe, or not at all.** If the destination directory exists and is writable, create `.gap-command-<random>` mode `0700` inside it (or, only when this destination's parent is the volume root GAP already has open, beside a not-yet-created destination — never on a different volume). Learn the key by `O_EXCL` create plus `SameFile`, as in `f27216b5`. Map only names that were actually created or that aliased a created name. Never `OpenFile` a path outside that private directory.
3. **Any doubt uses the exact key and refuses alias uncertainty.** If the probe cannot be created, a create returns anything but success or `EEXIST` against a name this probe just created, `lstat` fails, cleanup cannot remove exactly the files this probe created, or the probe directory's identity changes before removal: abort this destination's plan with `not_started` / `mutated: false`. Do not fall through to `foldedCommandName` (attempt 1, over-fold, can refuse a legal ExFAT pair and still hides uncertainty). Do not fall through to the raw name (attempt 2, under-fold, the `0500` bug). Exact match remains the comparison for claims that were proved unrelated, and for the CLI path, which does not probe.

Normalization and case are not separate flags. The probe observes both, because the volume either returns one inode or two. `pathconf` and `statfs` may skip the probe when they prove "sensitive and normalization-sensitive" (default ext4). They may never skip the probe in the sensitive direction: "this magic number usually folds" is not `SameFile`.

| | A. Tables / current fold | B. Probe only | C. Probe plus refuse |
| --- | --- | --- | --- |
| `0500` command dir | folds, refuses the alias (safe, coarse) | exact key, commits (HIGH) | refuses, no write |
| Missing dir, symlink HOME | claim kept only because there is no dir filter | filter drops the claim (HIGH) | claim kept unless both dirs exist and differ |
| ExFAT `I` vs `ı` | `cases.Fold` merges them | correct if the probe can write | correct, else refuse |
| ext4 `Guide` vs `guide` | distinct only if every dest is sensitive | distinct | distinct |
| APFS NFC vs NFD | distinct today once case-sensitive (wrong) | one key | one key |
| Writes during preflight | none | a private directory | a private directory only when the dest is writable; otherwise no write and no publish |

## Recommendation

Ship candidate C. Keep strict exact matching as the fallback for the CLI owner check and for any destination whose probe did not run. A destination whose probe did not run does not publish; it refuses. Do not delete `foldedCommandName` until C has the matrix below green on Darwin and Linux, because rolling back to the #210 key is the known-safe behavior if C cannot land. Do not revive `cases.Fold()` as a default.

`checkCommandClaims` grows a directory filter only in the form in rule 1. The zero-argument CLI call keeps comparing every historical basename, exact.

## Test matrix

Each deny case asserts the preflight error names both owners, `not_started`, `mutated: false`, and the destination bytes unchanged. Each allow case asserts two files (or one file, where the volume aliases) and a ledger that matches the inode that was written. Run on Darwin. Run the Linux rows in the same non-root, network-none fixture #213b used. Skip a row the host cannot mount; do not stub it into a pass.

| # | Case | Volume | Expect |
| --- | --- | --- | --- |
| 1 | `Guide.md` then `guide.md`, two packages | APFS default, HFS+ if present, ExFAT, NTFS-via-WSL | deny |
| 2 | same pair | APFS case-sensitive, ext4, tmpfs | allow, two files |
| 3 | `Café.md` (U+00E9) then `Cafe\u0301.md` (e + U+0301) | APFS default and case-sensitive, HFS+ | deny, one inode |
| 4 | same NFC/NFD pair | ext4, tmpfs, ExFAT (normalization-sensitive) | allow, two files |
| 5 | `Σ.md`, `ς.md`, `σ.md` | APFS default | deny when `SameFile` says one inode; do not hard-code the fold |
| 6 | `I.md` then `ı.md` (U+0131) | Darwin ExFAT | allow (matches `exfat-head.txt`) |
| 7 | `I.md` then `İ.md` (U+0130) | APFS default and ExFAT | whatever `SameFile` says; `cases.Fold` must not be the oracle |
| 8 | Turkish locale process, `I.md` vs `ı.md` vs `İ.md` | ext4 | allow all three; locale must not change the key |
| 9 | `ß.md` then `ss.md` | APFS, ext4, ExFAT | allow unless `SameFile` reports one inode (it does not on these) |
| 10 | Historical claim through symlink HOME, command dir removed, same basename republished | APFS | deny, the #213b failure A fixture |
| 11 | Same as 10, but the recorded dir and the new dir both exist and `SameFile` is false | any | allow (different directory) |
| 12 | Command dir `0500`, `Guide.md` exists, update as `guide.md` | APFS default | deny, no lock/store commit, the #213b failure B fixture |
| 13 | Probe `Mkdir` returns `EACCES`, `EROFS`, `ENOSPC` | any, fault-inject if no real volume | deny, destination untouched, no probe left behind |
| 14 | `OpenFile` of the second spelling returns `EACCES` or `EIO`, not `EEXIST` and not `ENOENT` | fault-inject | deny, not an exact-key success |
| 15 | First create succeeds, sibling `lstat` is `ENOENT` | ext4 | distinct keys |
| 16 | Directory listing longer than 64, alias only past the 64th entry | APFS | still one key (the #210 sampler must not be the oracle) |
| 17 | Two destinations, one APFS default and one case-sensitive | mixed | keys are not shared; the insensitive dir cannot fold the sensitive dir |
| 18 | Private probe cleanup, pre-existing `Guide.md` | APFS | file bytes unchanged, only that file remains (`TestReview213BProbePrivateCleanup`) |
| 19 | Probe directory replaced between create and cleanup | fault-inject | cleanup error, plan not applied, foreign directory not removed |
| 20 | `HOME` itself is a symlink | APFS | claims resolve through it; no write outside the resolved tree |
| 21 | CLI `checkCommandOwners` with no probe | any | exact key, unchanged from master |

Rows 10 and 12 are the regression gates. They must fail on `dc826dff` and pass on this design. A green unit test that replaces `SameFile` with a stub is not enough.

## Step plan

1. Review this spec. No code in that step.
2. Add the matrix as tests that skip on the wrong volume, including rows 10 and 12 as real MCP planning against a disposable home. Confirm both fail on `dc826dff` and that row 10 and 12 still refuse on master.
3. Change the historical-claim filter to rule 1 only. CLI keeps the exact key.
4. Replace `commandNameKey`'s fold fallback with rule 2 and rule 3: probe when writable, refuse otherwise. Delete the "nil probe returns the raw name" path. Do not publish that destination.
5. Re-run the matrix on Darwin and in the Linux fixture. Re-run `TestMCPServerPinOnlyCommandCase` and `TestMCPServerCommandDestinationEquivalence`.
6. Only then remove `foldedCommandName` and the 64-entry sampler, or leave them unused behind the refuse path until the next cleanup. Update `cmd/gap/AGENTS.md` in the same change.

## What this does not decide

- Whether skill folders use the same probe. They stay on today's checks.
- A new ledger spelling. Recorded paths stay as written.
- Mounting NTFS or ExFAT in CI. Those rows run when a developer has the volume, and they skip cleanly otherwise. Skipping is not a pass on APFS.

## Todo

(D) 2026-12-02 Command-name case and Unicode equivalence across filesystems: master uses strict exact matching (safe, refuses before writes). Two attempts in PR213 (folding tables, destination probes) each introduced HIGH ownership regressions (symlinked HOME missing directory, denied probes missing APFS aliases). Needs a design spec before another attempt id:gap-command-name-folding report:.empryo/tmp/tabs/tab-mx409k9ar1e8/review213b-proof/REPORT.md +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-04-command-name-folding-spec.md
