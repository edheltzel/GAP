# Command-name case and Unicode equivalence

Date: 2026-12-04
Status: design only. No implementation is authorized by this document.
Task: `id:gap-command-name-folding` in the live task list, the main checkout's `todo.txt`. The root `todo.txt` committed on this branch predates the task. The `## Todo` lines of both documents copy that live line unchanged.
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
- leave a probe file or probe directory behind after a refusal or a commit, except when cleanup itself fails: then the refusal names each entry left behind, and managed files, ownership, and foreign entries stay untouched;
- on MCP, create a probe outside the operator directory, including through a symlinked harness parent such as `$HOME/.pi`. The CLI publishes through symlinked harness parents by design, so its probe follows the same parents and is created only in the directory its own publish is about to write;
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
- Minus: over-folds. One insensitive destination folds every destination. `ß` collides with `ss` on ext4. `I` collides with `ı` and with `İ` on ExFAT, where #213b showed they are distinct. A 64-entry sample can miss an alias and then under-fold. Does not fix the product bug on APFS case-sensitive volumes. Once every probed directory is case-sensitive and `commandDirNormalizationSensitive` reports sensitive, `commandNameKey` returns the raw name (`mcp_server_command_case.go`). When that probe reports normalization-insensitive, the key is `norm.NFD.String`, not the raw name. On current macOS a case-sensitive APFS volume is still normalization-insensitive, so NFC and NFD stay one key there only because of that NFD branch. A probe that reports the volume as normalization-sensitive returns the raw name and lets the two spellings through.

### B. Pure identity, no table

For each destination directory, create a private probe directory on that same volume and learn aliases only from `os.SameFile`. No `cases.Fold`, no `NFD`, no `statfs` classification.

- Plus: matches ExFAT, APFS, and casefold ext4 without a table. One directory cannot poison another.
- Minus: this is attempt 2. It is safe only if every failure refuses. Creating a directory needs write access the destination may not have (`0500`). A missing command directory cannot be probed in place. Symlinked ledger paths still need a separate identity rule.

### C. Recommended: ancestor identity for claims, private probe for live names, exact key on any doubt

Four rules, applied per destination. Rules 1 to 3 run before any managed write. Rule 4 runs in planning and again at write time.

1. **Historical claims are compared in every destination.** A recorded command path is never narrowed to one destination, by its spelling or by `os.SameFile`, on MCP or CLI. A lexical match is still a mutable path: the CLI allows a symlinked `.claude/commands`, so a claim recorded under that literal path may point at a directory Pi reaches today, and a symlink spelled as `home-alias`, a missing directory, or another spelling of `HOME` is no evidence either. Each claim's basename is compared, under each destination's probe key, in every destination the plan writes, as master does with its exact key. Absence is not difference, and "resolves somewhere else now" is not "was published there". This replaces the `dc826dff` filter, which skipped on `sameFile == false` and therefore skipped on stat errors. The cost is a false refusal in one rare state: a partial install that recorded `Guide.md` only in case-sensitive Pi blocks another package's `guide.md` in case-insensitive Claude. That refusal names both owners and loses nothing; an install that finished recorded the claim in every destination anyway, because `commandDests` (`cmd/gap/harness.go:225`) lists every harness.
2. **Live alias keys come from a private probe, or not at all.** Probe every destination where this plan writes a command or introduces or changes a command claim. A pin-only update that stages a store and lock whose manifest lists commands changes the claim set even when it writes no command file (`checkClaims`, `cmd/gap/mcp_server_packages.go:169` and `:311`), so it is probed like a write (`TestMCPServerPinOnlyCommandCase`). On MCP, open the probe location through the operator `os.Root` and walk its parents with `gapSubdirs(root, dir, false)` (`cmd/gap/mcp_server_changes.go:84`) before creating anything, pin-only plans included, so a symlinked or escaping parent refuses with `PROJECT_BOUNDARY` and nothing is created; every probe create goes through that root. The CLI probes only in the directory its own publish is about to write, so it creates nothing where its publish would not. Every probe result is bound to the directory it ran in: the probe opens that directory once (an `os.Root` or directory handle), records its device and inode and, where readable, its `casefold` flag, and keeps the handle. The ownership check and the write both go through that handle. Right before the keys are used and again right before the write, the destination path is resolved again and the `casefold` flag is read again on the held handle. If the path no longer reaches the probed directory (a harness symlink retargeted, a directory replaced), the plan refuses with `COMMAND_PROBE_UNCERTAIN` (`identity` step). If the flag changed (an operator enabled `casefold` on an empty ext4 directory after the probe), or it was read at probe time and can no longer be read, the plan refuses with `COMMAND_PROBE_UNCERTAIN` (`casefold` step). Neither case reuses keys from another folding behavior. When the probe ran in the nearest existing ancestor because the destination was missing, the missing components are created relative to the held ancestor handle (`os.Root.Mkdir`, never a fresh path walk), the new destination is opened from that handle, and it must be on the ancestor's device with the probed `casefold` flag where the flag is readable. That new handle is then the bound destination for the ownership check and the write; a destination that appears and cannot be verified this way refuses with `COMMAND_PROBE_UNCERTAIN` (`identity` step). Create `.gap-command-<random>` mode `0700` inside the destination directory. When the destination directory does not exist yet, create it inside the nearest existing ancestor instead: nothing can be mounted on a path that does not exist, and ext4 and f2fs `casefold` is inherited by a new subdirectory, so the probe directory has the folding the destination will get. Where `FS_IOC_GETFLAGS` works, the probe directory's `casefold` flag must equal the destination's (or the ancestor's); a mismatch refuses. Learn the key by `O_EXCL` create plus `SameFile`, as in `f27216b5`: create each candidate basename (incoming names and every claim compared in this destination) once; an `EEXIST` is an alias only after `lstat` of that name succeeds and `SameFile` matches a file this probe created. Never `OpenFile` a path outside the private directory. The probe models case and normalization only. It cannot model NTFS 8.3 short names: a fresh directory hands out `~1` where the live directory may still hold `~2` from an entry since deleted, or where a recorded literal `GUIDE~1.MD` keeps that alias from ever being assigned, so a probe answer about short names can be wrong in both directions. On every destination whose filesystem can allocate 8.3 short names or whose type is unknown (NTFS, FAT, SMB, WSL `drvfs` and `9p`, anything `statfs` does not name), the probe never decides a pair in which either name has the short-name shape (a `~` followed by a digit before the extension), whether the name is incoming or a historical claim. Such a pair is decided by live evidence only: `lstat` of both paths and `os.SameFile` when both exist. When live evidence cannot establish the relationship, the plan refuses with `COMMAND_PROBE_UNCERTAIN` (`short-name` step). Filesystems known to have no short names (APFS, HFS+, ext4, xfs, btrfs, f2fs, zfs, tmpfs) use the regular probe for those names too, so a recorded `guide~1.md` on APFS does not block an unrelated `help.md`.
3. **Any doubt refuses.** If the probe cannot be created, a create returns anything but success or `EEXIST` against a name this probe just created, `lstat` fails, cleanup cannot remove exactly the files this probe created, or the probe directory's identity changes before removal: abort this destination's plan with `COMMAND_PROBE_UNCERTAIN`, `not_started`, `mutated: false`. Do not fall through to `foldedCommandName` (attempt 1, over-fold, can refuse a legal ExFAT pair and still hides uncertainty). Do not fall through to the raw name (attempt 2, under-fold, the `0500` bug). The key function returns `(key, error)`, not a bare string, and every consumer returns that error before it compares a key. The signature alone does not enforce this, because Go lets a caller discard the error with `_`. The observable guard is the fault-injection rows 13, 14, and 19: each must refuse, so a consumer that drops the error fails them. Delete the nil-probe path of attempt 2. A destination where this plan neither writes a command nor changes a claim is not probed and keeps the exact key, as master does, so an unwritable directory blocks only plans that touch commands there. The CLI probes the same destinations before it promotes a store or saves a pin: `pinCommit` already promotes a fetched tree into the store through `placeStore` (`cmd/gap/components.go:1146`), and its callers then save the pin: `gap update` for a user package (`cmd/gap/utility.go:657`, then `saveSelectedPin` at `:665`), the default-package lock move (`cmd/gap/check.go:240`, then `writeLock` at `:246`), and `gap add` (`cmd/gap/add.go:772`). So does the explicit `gap pin` (`pinComponent`, `cmd/gap/components.go:1101`, then `writeLock` at `:1107`). Every CLI pin change that introduces or changes a command claim validates before the lock or selected pin is written: the claim check runs on the manifest of the proposed tree, against the proposed pin set. That tree is the fetched temporary tree, checked before `placeStore`, or, when `pinCommit` returns a verified cached store without fetching (`cmd/gap/components.go:1127` to `:1135`), that cached store. A refusal removes any temporary tree and leaves the previous store and lock or selected pin unchanged. It runs again in `checkResolvedCommandOwners` before the first write and compares historical claims by the probe key, because an exact key misses a claim whose file is gone: package A's `Guide.md` deleted, package B publishes `guide.md`, and the CLI would record a second owner for one name (row 37). A failed CLI probe refuses with the same message. When an ordinary `unlink` or `rmdir` fails inside a probe directory whose identity still matches, the message names every probe entry left behind, as a verified path relative to `HOME`, and says GAP did not remove it. When the probe directory's identity changed (it was moved and something else now sits at its path), the message gives the original probe path, says the retained entries' location is unknown, and leaves the replacement untouched; GAP never deletes an entry it did not create, and managed files and ownership stay unchanged.
4. **Publication refuses an untracked file and a foreign alias at the live destination.** The check runs in MCP planning, before the store and lock commit, and again right before each write: in `publish` (`cmd/gap/main.go:1664`) on the CLI, and in the MCP apply step of `gapChanges.publish` (`cmd/gap/mcp_server_packages.go:441`) before its generic `MUTATION_CONFLICT` fingerprint refusal. The apply-error receipt forwards that check's bounded message, so a partial receipt still names the path or both owners. It reads the live destination path, not the store copy. Rule 2's identity and `casefold` checks run first; only a directory that passes them is classified, so a retarget reports `identity`, never an owner conflict. A foreign alias is a recorded command path under another owner (another package in `state.json`, or a current `global/commands` name) that is another spelling of the same directory entry as the name about to be published: in the same directory, with the same probe key (`guide.md` beside a recorded `Guide.md`, or NFC beside a recorded NFD). At write time, `lstat` of both paths and `os.SameFile` confirm it when both exist. `SameFile` with different probe keys is a distinct hard link, and allowed, only when the write goes through the same directory handle the probe ran in (rule 2): two names the operator hard-linked share an inode, and the atomic replace changes only the entry it writes. If the directory identity changed since the probe, `SameFile` on two spellings is treated as an alias and refuses. A short-shaped pair, which the probe never decides, is taken as an alias on `SameFile` alone. It runs even when the live bytes equal the payload, and before the `publishComponentCommands` fast path that records ownership without writing (`cmd/gap/main.go:476`). An untracked file is a regular file or symlink already at the destination that no ledger digest vouches for (below). A foreign alias refuses on both paths with `COMMAND_OWNER_CONFLICT` and records no owner. An untracked file refuses in MCP; the CLI keeps master's prompt and backup for it. The receipt depends on what already landed. A refusal in planning, or at write time before any managed step of the plan committed, is `not_started` with `mutated: false`. A write-time refusal after earlier steps committed (a user-package update commits its store and lock before its command steps) is the existing partial receipt: `PARTIAL_MUTATION`, `state: partial`, `mutated: true`, manual review (`gapMutationReceipt.fail`, `cmd/gap/mcp_server_mutation.go:92`). Either way the plan does not replace the file, does not record a new owner, and does not publish the rest of that destination.

Errors must reach the MCP client. Today `executeGapMutation` copies a preflight message into the receipt only for `codeUntrusted` (`cmd/gap/mcp_server_mutation.go:193`), so any other planner error arrives as a bare code. Add two typed `axiError` codes, list both in `errorCodes` (`cmd/gap/axi_describe.go:56`), and forward both messages the way `codeUntrusted` is forwarded:

- `COMMAND_OWNER_CONFLICT` for a proven collision: two owners whose claims the volume treats as one file, or a foreign alias. Message: `command <name> is published by both <owner> and <owner>`, each name and owner ID cut to 100 bytes. Only this code promises two owners.
- `COMMAND_PROBE_UNCERTAIN` for every rule 3 refusal and the short-name refusal. Message: the destination directory relative to `HOME` and the step that failed (`mkdir`, `create`, `lstat`, `cleanup`, `identity`, `casefold`, `short-name`). No second owner is named, because none is established.

An untracked file keeps the existing foreign-file refusal, which names the path. The CLI prints the same messages.

Ownership and the proof that GAP wrote a file are two records, and both already exist:

- **Owner**: `~/.gap/state.json`, `components[id].commands`, a list of destination paths as recorded (`recordOwnership`, `cmd/gap/doctor.go`). `checkCommandClaims` reads it. Global commands have no `state.json` entry. Their owner is the current `global/commands` list (`globalCommandNames`, `cmd/gap/main.go:439`).
- **Proof of publication**: the ledger (`readLedger`, `cmd/gap/main.go:1003`) maps a destination path to the SHA-256 of the bytes GAP last wrote there (`publish`, `cmd/gap/main.go:1664`, sets `ledger[dest] = digest(payload)`). `ours` allows a replace only when the file is absent, its bytes equal the payload, or its digest equals the ledger digest.

The content digest is the durable proof, not the inode. An inode number can be reused after the published file is deleted, and two paths with one inode prove only that the volume aliases them. A digest match proves the bytes at the path are bytes GAP wrote there. A recycled inode with other bytes fails it. A recycled inode with the same bytes holds nothing GAP did not write, so replacing it loses no user data. No new ledger field is needed, and no existing ledger entry needs migration, so an install whose ledger predates this design keeps updating its own commands exactly as on master.

Two changes to how that proof is used:

1. **Owner before bytes.** `ours` (`cmd/gap/main.go:717`) allows a replace when the live bytes equal the payload. On an alias that is not enough: package `demo` publishing `guide.md` with the same bytes as `previous`'s `Guide.md` passes `ours` today, `publish` writes `ledger[guide.md]`, and `recordOwnership` gives one inode two owners. A later update of `demo` then matches its own digest and replaces `previous`'s file. This holds on the CLI as well, because its exact key never sees the alias. Rule 4's owner check runs first on both paths, so a foreign alias refuses even when the bytes match.
2. **One digest per alias group.** The ledger is keyed by the exact spelling GAP wrote, and `recordOwnership` appends claims (`cmd/gap/doctor.go:125`). After a same-owner rename from `Guide.md` to `guide.md` on an insensitive volume, both spellings stay in `state.json` and both may hold ledger digests. The alias group of a destination is that destination plus every same-owner recorded path in the same directory whose basename has the same probe key: other spellings of one directory entry. A hard link under an unrelated key (`A.md` and `B.md` linked together) is a separate entry and never joins the group, even though `SameFile` matches it. A digest vouches for the file only when every ledger entry of the group carries that same digest; `ledger[dest]` gets no precedence over the rest of its group. When `publish` writes a destination, it sets the new digest on each ledger entry of its group and leaves every other digest alone. On the CLI that happens after the atomic replace, for each grouped spelling that `lstat` and `os.SameFile` show is the replacement file. On MCP the publication ledger is serialized in planning and staged as its own step after the command steps (`cmd/gap/mcp_server_packages.go:339`), so the planner writes the new digest into every group entry of the staged ledger from the probe result, and after each replace the apply step confirms with `lstat` and `os.SameFile` that every grouped spelling reaches the replacement; a mismatch fails that step before the ledger step commits, with the partial receipt. Either way, so a group written under this design never holds two values and an older digest stops vouching for anything. Historical claims in `state.json` stay as recorded. Global commands have no `state.json` claims, so the global owner's recorded paths are the ledger entries under a command destination that no package claims: when GAP renames its own `global/commands/Guide.md` to `guide.md` with the same bytes, the old `Guide.md` ledger entry joins the group of `guide.md`, its digest vouches for the installed copy, and the publish moves the digest to every spelling of the group. An edited copy still fails the digest, and a package claiming the retired name still sees no ledger entry under its own spelling. When a package takes over an exact spelling whose only evidence is global (a retired global command), the ownership transfer deletes the ledger entries of that spelling's other global-only aliases, so a stale global digest never joins the package's group later. The transfer is the moment the package's claim is first recorded, not the write: it also runs on the CLI fast path that records ownership without writing when bytes and the exact digest already match (`cmd/gap/main.go:476` to `:481`), and in MCP planning when the staged state adds the claim. When the group's entries disagree (a ledger written before this design, with the older digest under `Guide.md` and the newer under `guide.md`), the latest publication cannot be established and the file is untracked whichever spelling is published next: MCP refuses, the CLI prompts and backs up. A file whose bytes match only a superseded digest is a local edit and takes the same foreign path, never a silent replace.

**Retired global commands.** Global publication writes a ledger digest and no `state.json` claim (`publishCommandsWithProgress`, `cmd/gap/main.go:408`). When a GAP revision removes `Guide.md` from `global/commands`, the installed copy has no owner, and a package may claim `Guide.md`. This spec keeps that master behavior on purpose. The ledger digest proves the bytes there are bytes GAP itself wrote, so replacing them loses no user data, and no current source still claims the name. A copy edited since then fails the digest and takes the untracked path. A package spelling the retired name differently (`guide.md`) has no ledger entry under that spelling, so the aliased file is untracked as well. Recording an owner for retired global copies is out of scope (below).

Any `lstat` or read error other than `ENOENT` on the destination or the recorded path refuses. A missing recorded path is not "no owner": rule 1 keeps the claim, and the owner check still names it.

Normalization and case are not separate flags. The probe observes both, because the volume either returns one inode or two. `pathconf` and `statfs` may skip the probe when they prove "sensitive and normalization-sensitive" (default ext4). They may never skip the probe in the sensitive direction: "this magic number usually folds" is not `SameFile`.

| | A. Tables / current fold | B. Probe only | C. Probe plus refuse |
| --- | --- | --- | --- |
| `0500` command dir | folds, refuses the alias (safe, coarse) | exact key, commits (HIGH) | refuses, no write |
| Missing dir, symlink HOME | claim kept only because there is no dir filter | filter drops the claim (HIGH) | claim compared in every destination |
| ExFAT `I` vs `ı` | `cases.Fold` merges them | correct if the probe can write | correct, else refuse |
| ext4 `Guide` vs `guide` | distinct only if every dest is sensitive | distinct | distinct |
| APFS NFC vs NFD | one key today on case-sensitive APFS, because the normalization-insensitive branch returns `norm.NFD.String`; raw, and therefore distinct, if that probe ever reports sensitive (wrong) | one key | one key |
| Writes during preflight | none | a private directory | a private directory only in destinations the plan writes; refuse if it cannot be made |

## Red team against the two regressions

Each row is an attack on candidate C built from one of the two #213 HIGH failures. "Holds" names the rule that stops it. Rows marked "revised" were holes in the previous draft of this spec and are fixed above.

| # | Attack | Without the rule | Holds by |
| --- | --- | --- | --- |
| A1 | Failure A as reproduced: claim spelled through `home-alias`, command dir removed, same basename republished | `dc826dff` drops the claim on the stat error | Rule 1: a stat error keeps the claim; exact basename collides; refuse (row 10) |
| A2 | As A1, and the `home-alias` symlink itself removed | Same drop | Rule 1: still a stat error |
| A3 (revised) | `home-alias` retargeted to another existing directory; the published file still sits in the real `HOME` | An earlier draft skipped the claim (both dirs exist, differ), then wrote into the real `HOME`; identical bytes passed `ours` and recorded a second owner | Rule 1: a path spelled through a symlink is compared in every destination; rule 4 owner before bytes (row 25) |
| A4 (revised) | Recorded path is literally another current destination, but that destination is a symlink that was retargeted (`.claude/commands` now case-sensitive, Pi now the old insensitive directory) | An earlier draft narrowed a lexically current path to its own destination, so Pi accepted `guide.md` against the old `Guide.md` claim | Rule 1 never narrows; the claim is compared everywhere (rows 11, 42) |
| A5 | Destination dir missing on first publish, two packages bring `Guide.md` and `guide.md` | Probe in a missing dir is impossible; attempt 2 returned the raw name | Rule 2 probes in the nearest existing ancestor; rule 3 refuses if it cannot (row 27) |
| A6 (revised) | A partial publication recorded `Guide.md` only in `.claude/commands` through `home-alias`; the alias is retargeted so that path now resolves to the current Pi directory; the old file is gone; a second package brings `Guide.md` | An earlier draft treated "resolves to another current destination" as proof and compared the claim only in Pi, freeing the Claude name | Rule 1: a mutable spelling is compared in every destination; `SameFile` never narrows a claim (row 34) |
| B1 | Failure B as reproduced: `0500` command dir, `previous` owns `Guide.md`, `demo` updates with `guide.md` | Nil probe returned the raw name, pin committed | Rule 3: probe cannot be created, refuse before store and lock (row 12) |
| B2 | Dir writable, `Guide.md` itself `0400` | Attempt 2 `OpenFile` `EACCES` kept the raw name | Rule 2 never opens `Guide.md`; the private probe learns the alias; owners collide |
| B3 | Sibling create returns `EACCES`, `EIO`, `ENAMETOOLONG` | Raw name | Rule 3 (row 14) |
| B4 (revised) | A future caller ignores a failed probe | Same class as the nil fallback | Rule 3: every consumer returns the `(key, error)` error before comparing. Go still allows `_`, so the guard is fault-injection rows 13, 14, and 19, which refuse only if the error is honored |
| B5 | Unwritable command dir, plan updates a package with no commands there | Previous draft would refuse every plan, a new over-refusal | Rule 2 probes only destinations the plan writes; others keep master's exact key (row 26) |
| B6 | Probe succeeds, then the destination becomes unwritable before sync writes | n/a | `publish` fails at write time; the claim check already passed honestly. Receipt states for a failed write stay as in the MCP spec |
| B7 (revised) | Pin-only update: the store and lock change, no command file is written, global `Guide.md` beside package `guide.md` | An earlier draft probed only destinations the plan writes, so the exact key let the pin commit | Rule 2 probes wherever a plan changes a claim (row 29, `TestMCPServerPinOnlyCommandCase`) |
| B8 (revised) | Write-time conflict after a user-package update has committed its store and lock | An earlier draft promised `not_started` there | Rule 4 returns the partial receipt when steps already landed (row 33) |
| R1 (revised) | Inode number reused after the published file is deleted | Previous draft added a device, inode, and "generation" record; a file cannot present a generation, so the check could not tell a reused inode apart | Rule 4 uses the existing ledger SHA-256 of the written bytes; other bytes fail `ours` (row 24) |
| R2 (revised) | An install whose ledger predates this design updates its own command | Previous draft refused every replace without a new identity record, so no command could ever update again | Rule 4 needs no new field; same-owner, same-path updates behave as on master (row 28) |
| R3 (revised) | Foreign alias whose bytes equal the incoming payload | `ours` allows it (`existing == payload`) and `recordOwnership` adds a second owner | Rule 4 checks the owner before the bytes (row 23d) |
| R4 (revised) | CLI: second package publishes `guide.md` with bytes identical to the first package's `Guide.md` | Exact key misses the alias, `ours` accepts equal bytes, a second owner is recorded, and a later CLI update replaces the first package's file under its own digest | Rule 4 live `SameFile` owner check on the CLI, before `ours` and before the fast path (row 30) |
| R5 (revised) | Same owner renames `Guide.md` to `guide.md`; a later update, then a local edit that restores the older bytes | Two ledger digests for one file: the older one rejects a clean update, or vouches for restored bytes | One digest per alias group, rewritten on every publish (rows 31, 32) |
| R6 (revised) | NTFS 8.3 short names: the probe directory assigns `~1` where the live directory kept `~2` | A fresh probe directory cannot reproduce short-name allocation | Live `SameFile` for existing names; a new short-shape basename refuses with `COMMAND_PROBE_UNCERTAIN` (row 35) |
| R7 (revised) | MCP client needs both owner names | `executeGapMutation` drops every preflight message except `codeUntrusted` | `COMMAND_OWNER_CONFLICT` and `COMMAND_PROBE_UNCERTAIN` are forwarded; only the first names two owners |

An earlier draft also said the ledger maps a path to an owner. It maps a path to a content digest; owners live in `state.json`. Rule 4 is now written against those two real records.

## Recommendation

Ship candidate C. Strict exact matching stays the key for destinations the plan neither writes nor changes a claim in, on MCP and CLI alike. A destination the plan writes whose probe did not finish refuses; it never falls back to the exact key or to the fold. Do not delete `foldedCommandName` until C has the matrix below green on Darwin and Linux, because rolling back to the #210 key is the known-safe behavior if C cannot land. Do not revive `cases.Fold()` as a default.

`checkCommandClaims` grows a directory filter only in the form in rule 1, orphan claims included. The CLI call keeps comparing every historical basename in every destination it writes, by that destination's probe key, as rule 1 requires on both paths.

## Test matrix

Each deny on a proven collision asserts `COMMAND_OWNER_CONFLICT` in the MCP receipt with both owners in its message. Each probe-failure deny asserts `COMMAND_PROBE_UNCERTAIN` naming the directory and the failed step, with no second owner. Each untracked-file deny asserts the foreign-file refusal naming the path. A deny in planning, or at write time before any step landed, asserts `not_started` and `mutated: false`; a write-time deny after earlier steps asserts the partial receipt (row 33). Every deny asserts the destination bytes unchanged. Each allow case asserts two files (or one file, where the volume aliases) and a ledger that matches the inode that was written. Run on Darwin. Run the Linux rows in the same non-root, network-none fixture #213b used. Skip a row the host cannot mount; do not stub it into a pass.

| # | Case | Volume | Expect |
| --- | --- | --- | --- |
| 1 | `Guide.md` then `guide.md`, two packages | APFS default (case-insensitive), HFS+ if present, ExFAT, NTFS-via-WSL | deny |
| 2 | same pair | APFS case-sensitive, ext4, tmpfs | allow, two files |
| 2a | same pair | APFS case-insensitive | deny: the two spellings are one inode, so this is not the two-file allow |
| 3 | `Café.md` (U+00E9) then `Cafe\u0301.md` (e + U+0301) | APFS default and case-sensitive, HFS+ | deny, one inode |
| 4 | same NFC/NFD pair | ext4, tmpfs, ExFAT (normalization-sensitive) | allow, two files |
| 5 | `Σ.md`, `ς.md`, `σ.md` | APFS default | deny when `SameFile` says one inode; do not hard-code the fold |
| 6 | `I.md` then `ı.md` (U+0131) | Darwin ExFAT | allow (matches `exfat-head.txt`) |
| 7 | `I.md` then `İ.md` (U+0130) | APFS default and ExFAT | whatever `SameFile` says; `cases.Fold` must not be the oracle |
| 8 | Turkish locale process, `I.md` vs `ı.md` vs `İ.md` | ext4 | allow all three; locale must not change the key |
| 9 | `ß.md` then `ss.md` | APFS, ext4, ExFAT | allow unless `SameFile` reports one inode (it does not on these) |
| 10 | Historical claim through symlink HOME, command dir removed, same basename republished | APFS | deny, the #213b failure A fixture |
| 11 | Claim recorded only in case-sensitive Pi (partial install); another package publishes `guide.md` to every destination, Claude case-insensitive | APFS default plus case-sensitive | deny with both owners: the accepted false refusal of rule 1 |
| 12 | Command dir `0500`, `Guide.md` exists, update as `guide.md` | APFS default | deny, no lock/store commit, the #213b failure B fixture |
| 13 | Probe `Mkdir` returns `EACCES`, `EROFS`, `ENOSPC` | any, fault-inject if no real volume | deny, destination untouched, no probe left behind |
| 14 | `OpenFile` of the second spelling returns `EACCES` or `EIO`, not `EEXIST` and not `ENOENT` | fault-inject | deny, not an exact-key success |
| 15 | First create succeeds, sibling `lstat` is `ENOENT` | ext4 | distinct keys |
| 16 | Directory listing longer than 64, alias only past the 64th entry | APFS | still one key (the #210 sampler must not be the oracle) |
| 17 | Two destinations, one APFS default and one case-sensitive | mixed | keys are not shared; the insensitive dir cannot fold the sensitive dir |
| 18 | Private probe cleanup, pre-existing `Guide.md` | APFS | file bytes unchanged, only that file remains (`TestReview213BProbePrivateCleanup`) |
| 19 | (a) cleanup `unlink` returns `EACCES` in a probe directory whose identity still matches; (b) the probe directory is moved and replaced between create and cleanup | fault-inject | refuse, plan not applied. (a) message names each retained entry by verified path. (b) message gives the original probe path and says the retained location is unknown; the replacement is not touched |
| 20 | `HOME` itself is a symlink | APFS | claims resolve through it; no write outside the resolved tree |
| 21 | CLI publish to a destination it writes | any | probes like MCP; a failed probe refuses with `COMMAND_PROBE_UNCERTAIN`; an existing foreign alias refuses (row 30) |
| 22 | Untracked file already at the live destination (`guide.md` present, not in this package's ledger) | APFS default and case-sensitive | deny before the write, destination bytes unchanged, `not_started`, `mutated: false` |
| 23a | Foreign case alias (recorded `Guide.md` owned by another package, publish `guide.md`) | APFS case-insensitive | deny: `SameFile` proves one inode, both owners are named, inode unchanged |
| 23b | Same case pair | APFS case-sensitive | allow, two files, unless `SameFile` says one inode |
| 23c | Foreign normalization alias (recorded NFD owned by another package, publish NFC) | APFS case-insensitive and APFS case-sensitive | deny on both: NFD and NFC stay one inode on both variants, both owners are named, inode unchanged |
| 23d | Foreign alias with bytes identical to the incoming payload | APFS case-insensitive | deny: owner check before `ours`; no second owner in `state.json` |
| 24 | Published file deleted, a new file with other bytes created at the same path, fault-injected to reuse the recorded device and inode number, then a later publish of the same command | any | deny in MCP, `not_started`, `mutated: false`, bytes unchanged; CLI prompts and backs up as on master. Inode equality is never the proof; the ledger digest is |
| 25 | Recorded command path spelled through `home-alias`, alias retargeted to another existing directory, file still in the real `HOME`, same basename republished | APFS | deny: orphan claim compared in every destination |
| 26 | Command dir `0500`, plan updates a package with no command there | any | allow, no probe, exact key as master |
| 27 | Destination dir missing, `Guide.md` and `guide.md` from two packages; repeat under an ext4 `casefold` parent | APFS default, ext4 casefold | deny (probe in the nearest ancestor); ext4 without casefold allows two files |
| 28 | Ledger and `state.json` written by master, same owner updates its command at the same path | any | allow, digest matches, no migration step |
| 29 | Global `Guide.md`, package `guide.md`, MCP update that stages store and lock and writes no command (`TestMCPServerPinOnlyCommandCase`) | APFS default; APFS case-sensitive | deny before the lock commit on default; allow on case-sensitive |
| 30 | CLI: package B publishes `guide.md` with bytes identical to package A's `Guide.md`, then B updates | APFS default | deny with both owners; no B claim and no `guide.md` ledger entry; A's file never replaced |
| 31 | Same owner renames `Guide.md` to `guide.md`, then updates again | APFS default | allow both; every ledger entry of the group holds the newest digest |
| 32 | As 31, then a local edit restores the older `Guide.md` bytes, then an update | APFS default | MCP denies as untracked; CLI prompts and backs up |
| 33 | User-package update; after planning, an untracked `guide.md` appears at the destination before its command step | APFS | write-time refusal: `PARTIAL_MUTATION`, `partial`, `mutated: true`, manual review; file untouched; no owner recorded |
| 34 | Claim recorded in `.claude/commands` only, through `home-alias`; alias retargeted so that path resolves to the current Pi directory; old file removed; second package brings the same basename | APFS | deny: the claim is compared in every destination |
| 35 | Existing long name with live short alias `GUIDE~2.MD`; package publishes the long name, then a package publishes `GUIDE~1.MD` | NTFS via WSL, native fixture | existing alias denies through live `SameFile`; the short-shape name denies with `COMMAND_PROBE_UNCERTAIN`; the probe never decides |
| 36 | `Guide.md` removed from `global/commands`, installed copy unchanged, package publishes `Guide.md`; repeat with the copy edited | any | unchanged copy: allow as master (digest proves GAP's bytes); edited copy: MCP denies as untracked, CLI prompts |
| 37 | Package A's recorded `Guide.md` deleted, then CLI and MCP publish package B's `guide.md` | APFS default; APFS case-sensitive | deny with both owners on default, no B claim recorded; allow on case-sensitive |
| 38 | Pre-design ledger: older digest under `Guide.md`, newer under `guide.md`, same owner; a local edit restores the older bytes; update publishes `Guide.md` | APFS default | MCP denies as untracked; CLI prompts and backs up; never a silent replace |
| 39 | One owner records `A.md` and `B.md`, hard-linked; update replaces `A.md` | APFS | allow; only `A.md`'s digest changes; the next update of unchanged `B.md` allows |
| 40 | `$HOME/.pi` is a symlink to a writable directory outside `HOME`; MCP pin-only update with commands for Pi | APFS | deny with `PROJECT_BOUNDARY`; no probe entry created outside `HOME` |
| 41 | Historical claim literally `GUIDE~1.MD`; package publishes `Guide Long Name.md` | NTFS via WSL, native fixture | the probe does not decide; live `SameFile` decides when both exist, else `COMMAND_PROBE_UNCERTAIN` |
| 42 | Claim recorded under literal `.claude/commands`, a symlink to insensitive dir X; later Claude retargeted to a case-sensitive dir and Pi to X; old file deleted; second package publishes `guide.md` | APFS default plus case-sensitive | deny: the claim is compared in every destination |
| 43 | Two packages own `A.md` and `B.md`; the operator hard-links them; package A updates | APFS | allow: distinct probe keys; only `A.md` is replaced; `B.md` and its owner unchanged |
| 44 | CLI user-package update adds `guide.md` while another package owns `Guide.md` | APFS default | deny before the store is promoted and the pin saved; previous pin kept |
| 45 | GAP renames `global/commands/Guide.md` to `guide.md` and changes its content; the installed copy still holds the old ledgered bytes | APFS default | allow on CLI and MCP; both ledger keys advance to the new digest |
| 46 | Claim recorded only under `.claude/commands` (a real case-sensitive directory), file deleted; MCP publishes `guide.md` into a real case-insensitive Pi directory | APFS default plus case-sensitive | deny with `COMMAND_OWNER_CONFLICT` at planning |
| 47 | CLI probes a case-sensitive Pi directory, then the Pi harness symlink is retargeted to case-insensitive APFS before the write; package B's ledger digest matches package A's live bytes | APFS default plus case-sensitive | deny with `COMMAND_PROBE_UNCERTAIN` (`identity`), not an owner conflict; A's file untouched |
| 48 | Retired global `Guide.md` and `guide.md` both in the ledger; a package takes over `guide.md` with new bytes, later renames to `Guide.md` | APFS default | allow both; the global-only `Guide.md` entry is gone after the takeover |
| 49 | Two consecutive MCP updates after a same-owner case-only rename, each with changed content | APFS default | allow both; the committed ledger holds one digest for the group |
| 50 | Recorded `guide~1.md` claim; package publishes absent `help.md` | APFS | allow through the regular probe |
| 51 | Probe of an empty ext4 command directory without `casefold`; recorded `Guide.md` claim whose file is deleted; operator enables `casefold` before the write; another package publishes `guide.md` | ext4 with casefold support | deny with `COMMAND_PROBE_UNCERTAIN` (`casefold`); no second owner recorded |
| 52 | First publish: `.pi/agent/prompts` missing, probe in `.pi/agent` | APFS; ext4 casefold parent | allow: created from the held ancestor, verified, published through the new handle |
| 53 | Explicit `gap pin` to a tree that adds `guide.md` while another package owns `Guide.md`; repeat with the tree already in the store | APFS default | deny before `gap.lock` changes in both runs; previous lock kept |
| 54 | A package adopts retired global `guide.md` with identical bytes (fast path), updates it in place, then renames it to `Guide.md` | APFS default | allow all three; the global-only `Guide.md` ledger entry is gone after the adoption |

Rows 10, 12, 25, 29, and 34 are the regression gates. Rows 10 and 12 must fail on `dc826dff` and pass on this design; rows 25, 29, and 34 must pass on this design and on master. Rows 22, 23, 23d, 24, 30, 31, 32, and 33 are the publication gates for rule 4. Rows 13, 14, and 19 guard the error propagation in rule 3. Rows 37 and 38 guard deleted claims and pre-design ledgers. Rows 39 to 54 guard hard links, probe containment, short-name claims, retargeted literal destinations, CLI pin order, global renames and takeovers, probe binding, the staged MCP ledger, the `casefold` recheck, first publication into a missing directory, and explicit pins. Rows 26 and 28 guard against new over-refusal. Publication gates run against the live destination path, not a store copy, and a stub that replaces `SameFile` does not count. A green unit test that replaces `SameFile` with a stub is not enough.

## Step plan

1. Review this spec. No code in that step.
2. Add the matrix as tests that skip on the wrong volume, including rows 10, 11, 12, 22, 23, 23d, 25, 26, 28, 29, 31, 32, 34, 37, 38, 43, 46, 48, and 50 as real MCP planning, rows 33 and 49 as real MCP applies (row 33 asserts the partial receipt after the store and lock land), rows 30, 37, 42, 51, 52, and 54 as a real CLI publish (30, 37, and 42 assert the ownership diagnostic), row 47 as a real CLI publish that asserts the `identity` diagnostic, row 53 through `gap pin`, and row 44 through `gap update`, comparing the lock and the store before and after the refusal, against a disposable home that is never a real `gap sync` against the user's HOME. Confirm rows 10 and 12 fail on `dc826dff` and still refuse on master. Rows 22, 23, 30, 33, 38, 42, 46, 47, 51, and 53 must refuse on this design. Row 37 must refuse on APFS default and allow on APFS case-sensitive.
3. Change the historical-claim filter to rule 1 only, orphan claims included. The CLI uses the rule 2 probe key wherever it writes.
4. Replace `commandNameKey`'s fold fallback with rule 2 and rule 3: probe the destinations where the plan writes a command or changes a claim, refuse when the probe cannot finish. The key returns `(key, error)` and every consumer returns the error; delete the "nil probe returns the raw name" path. Then add rule 4's owner-before-bytes check on MCP and CLI, the write-time partial receipt, the alias-group digest, the two typed error codes and their forwarding in `executeGapMutation`, with no new ledger field.
5. Re-run the matrix on Darwin and in the Linux fixture. Re-run `TestMCPServerPinOnlyCommandCase` and `TestMCPServerCommandDestinationEquivalence`.
6. Only then remove `foldedCommandName` and the 64-entry sampler, or leave them unused behind the refuse path until the next cleanup. Update `cmd/gap/AGENTS.md` in the same change.

## What this does not decide

- Whether skill folders use the same probe. They stay on today's checks.
- A new ledger spelling. Recorded paths stay as written.
- The CLI terminal prompt for an untracked file. It stays as on master. A foreign alias no longer reaches that prompt: rule 4's live check refuses it first, so a yes can no longer give one inode a second owner.
- An owner record for retired global command copies. They keep master behavior (see Retired global commands).
- Mounting NTFS or ExFAT in CI. Those rows run when a developer has the volume, and they skip cleanly otherwise. Skipping is not a pass on APFS.

## Todo

(D) 2026-12-02 Command-name case and Unicode equivalence across filesystems: master uses strict exact matching (safe, refuses before writes). Two attempts in PR213 (folding tables, destination probes) each introduced HIGH ownership regressions (symlinked HOME missing directory, denied probes missing APFS aliases). Needs a design spec before another attempt id:gap-command-name-folding report:.empryo/tmp/tabs/tab-mx409k9ar1e8/review213b-proof/REPORT.md +gap note:/Users/ed/Developer/Atlas/GAP/docs/plans/2026-12-04-command-name-folding-spec.md owner:Saga @crew branch:docs/command-name-folding-spec head:a1cf9188 roborev:934-open spec:docs/plans/2026-12-04-command-name-folding-spec.md @waiting Ed decides build or not
