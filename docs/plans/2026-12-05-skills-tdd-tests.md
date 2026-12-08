# Skills TDD tests (2026-12-05)

Junior audit: [2026-12-05-skills-junior-audit.md](2026-12-05-skills-junior-audit.md). These tests cover the findings whose check is about help text, error text, CLI output, or docs. Each one fails today, and the failure message is the one `go test` printed. Line numbers are the `t.Fatalf` line.

Run: `go test -count=1 -run '<name>' .` from `cmd/gap`.

## Failing tests

All 21 passed on 2026-12-06. The failure messages below are what each test printed before the fix.

| test | file:line | finding | failure message |
| --- | --- | --- | --- |
| TestSearchHelpAndResultsNameSkills/help | cmd/gap/skills_tdd_test.go:225 | S1 | gap search --help must say it searches skills.sh. Help says `Search the package catalog`. |
| TestSearchHelpAndResultsNameSkills | cmd/gap/skills_tdd_test.go:248 | S1 | The stub now answers `searchSkills` for `web design` with `vercel-labs/agent-skills` / `web-design-guidelines`, which the test checks first. `gap search "web design"` still exits 1 with `No package matches "web design".` and never prints `gap add vercel-labs/agent-skills --skill web-design-guidelines`, because `runSearch` reads `catalog.toml` and never calls `searchSkills`. |
| TestSkillsShURLPrintsAddCommand | cmd/gap/skills_tdd_test.go:258 | S2 | Error is `... is a well-known source`, missing `gap add vercel-labs/agent-skills --skill web-design`. |
| TestAddUnknownFlagNamesSkill | cmd/gap/skills_tdd_test.go:469 | S4 | `gap add --skil foo owner/repo` exits 1, but its output is `Source: foo` and never contains `--skill`. The run uses a throwaway HOME and working directory, and still resolves `foo` as the source. |
| TestFirstScreenNamesAddBeforeSync | cmd/gap/skills_tdd_test.go:268 | S5 | `gap add` is at byte 2340 and `gap sync` at 485, so sync comes first. |
| TestInstallScriptNamesAdd | cmd/gap/manifest_test.go:73 | S5 | The installer runs with stubbed go, git, curl, tar, and shasum. Its final output is `Installed .../gap`, `Keep the source checkout...`, `Installed the manual: man gap`, and `Your shell can find it. Next: gap sync`, with no `gap add`. |
| TestAddHelpAndDriftNameSkillsSh/help | cmd/gap/skills_tdd_test.go:278 | S6 | `gap add --help` never says `skills.sh`. |
| TestAddHelpAndDriftNameSkillsSh | cmd/gap/skills_tdd_test.go:290 | S6 | Drift line is `Skill do-todo was installed by skills.sh from owner/tools; take source moves it to tools`, with no `gap restore`. |
| TestAddHelpListsSkillFolders | cmd/gap/skills_tdd_test.go:300 | S7 | `gap add --help` lists `~/.agents/skills` and `claude-code` but not `~/.claude/skills`. The test requires all three. |
| TestDriftPromptAndStatusHelp/help | cmd/gap/skills_tdd_test.go:311 | S9 | `gap status --help` says `skill drift` and never `differs from the locked version`. |
| TestDriftPromptAndStatusHelp | cmd/gap/skills_tdd_test.go:334 | S9 | Prompt is `Skill drifted from its source or is incomplete: do-todo`, then the diff. Neither the destination path nor `gap restore` is in it. |
| TestRemoveHelpAndUnknownID/help | cmd/gap/skills_tdd_test.go:344 | S10 | `gap remove --help` is one line and never says `every project`. |
| TestRemoveHelpAndUnknownID | cmd/gap/skills_tdd_test.go:353 | S10 | `gap remove nosuch` prints `package nosuch is not added` and no `gap list`. |
| TestAddHelpAndLocalFolder/help | cmd/gap/skills_tdd_test.go:363 | S11 | `gap add --help` says `local folder` and never `current commit`. |
| TestFindNoIndexAndHelp/help | cmd/gap/skills_tdd_test.go:389 | S12 | `gap --help` does not list `reindex`. |
| TestFindNoIndexAndHelp | cmd/gap/skills_tdd_test.go:402 | S12 | No index prints `No search index yet. Run gap reindex to build it.` and never `gap search`. |
| TestConceptsJoinsFileWords | cmd/gap/skills_tdd_test.go:412 | S13 | `gap help concepts` has no legend saying ``components` and `utilities` mean package``. |
| TestMissingSkillPrintsAddLine/help | cmd/gap/skills_tdd_test.go:430 | S14 | The `-y, --yes` line itself says `install without prompts` and never says `-y` installs every skill. `--all` saying `every skill` no longer satisfies the check. |
| TestMissingSkillPrintsAddLine | cmd/gap/skills_tdd_test.go:444 | S14 | Error is `No matching skills found for: web-design` plus `Available skills: - web-design-guidelines`, with no `gap add <source> --skill web-design-guidelines`. |
| TestHumanSearchPrintsHint | cmd/gap/skills_tdd_test.go:454 | S15 | `gap search revieew` prints `No package matches "revieew".` and no hint to run `gap search` with no query. |
| TestAddRefusesAmbiguousSkillName | cmd/gap/skills_tdd_test.go:164 | — | A manifest-free repo holds `Web Design` and `web-design`. `gap add --skill web-design` installs `~/.agents/skills/web-design` instead of stopping and naming both. |

## Skipped

| finding | reason |
| --- | --- |
| S3 | Originally skipped because it checks five exit codes. Now covered below. |
| S4 | Covered by TestAddUnknownFlagNamesSkill. `cmd/gap/add_test.go:25` still pins the parser accepting `--bogus`. |
| S8 | Originally skipped because it needs a successful add. Now covered below. |
| S11, git half | TestAddHelpAndLocalFolder/git passes. With a throwaway HOME and working directory, `gap add` on an empty temp dir exits non-zero, names `git`, and writes nothing under that home. Only the help half is red. |
| S14, whole-page match | The check now reads the `-y, --yes` line only. `--all` saying `every skill to every agent, without prompts` no longer passes it. |
| S15, other commands | Search and remove already had tests. Update, restore, and pin are now covered below. |

## CLI contract follow-up: test/skills-cli-contracts

Base: `989ffbe6` (`origin/master` when the worktree was created). The subprocess runs CLI `main` through the existing test executable, with a throwaway home and GAP checkout. Git permits only the file protocol; the unknown GitHub source is rewritten to a missing local path. The focused suite runs no `gap sync`.

| Finding and test case | Red or mutation output | Green |
| --- | --- | --- |
| S3 `FailureExits/unknown-repo` | Forcing human exits to 0: `want exit 1 ... got exit 0`; Git still reported `missing.git` was not a repository. | Exit 1, local Git failure. |
| S3 `FailureExits/unknown-flag` | `want exit 1 ... got exit 0` | Exit 1, suggests `--skill`. |
| S3 `FailureExits/find-no-index` | `want exit 1 and "No search index yet", got exit 0` | Exit 1, no-index diagnostic. |
| S3 `FailureExits/find-no-query` | `want exit 1 and "accepts 1 arg(s), received 0", got exit 0` | Exit 1, argument diagnostic. |
| S3 `FailureExits/tui-no-terminal` | `want exit 2 and "gap tui needs a terminal", got exit 0` | Exit 2, terminal diagnostic. |
| S8 `AddThenUpdateByExactSkillName` | Before either fix: `add stdout must name the package update command: gap update remote`; `the exact skill name must point to gap update remote without changing the installation`. | Add prints the command. Only the exact skill name points to its package. Running the suggested command moves the lock and installs the second fixture commit. |
| S15 `HumanUnknownPackageHints/update` | With human hints suppressed, exit still 1; stderr ended after `run gap add owner/repo`. | Exit 1, stderr names `gap list`. |
| S15 `HumanUnknownPackageHints/restore` | With human hints suppressed, exit still 1; stderr ended after `package nosuch is not in gap.toml`. | Exit 1, stderr names `gap list`. |
| S15 `HumanUnknownPackageHints/pin` | With human hints suppressed, exit still 1; stderr ended after the `gap update nosuch` advice. | Exit 1, stderr names `gap list`. |

Test names above have the `TestSkillsCLI` prefix. Temporary mutations were reverted. S3 and S15 needed no product change. S8 keeps update operands as package IDs, as proposed in the audit's not-added error, rather than running a mutation on an inferred package.

Verification:

- `go test -count=1 -v -run '^TestSkillsCLI' ./cmd/gap`: passed.
- `go test -count=3 -timeout=90s -run '^(TestSkillsCLI.*|TestTUIEntryNeedsATerminal|TestUpdateDoesNotInstallDisabledPackage|TestAddUnknownFlagNamesSkill|TestFindNoIndexAndHelp|TestHumanSearchPrintsHint|TestRemoveHelpAndUnknownID)$' ./cmd/gap`: passed three times.
- `go test ./...`: timed out at the 10-minute command limit without a result. Diagnostic rerun (`go test -timeout=90s ./...`): `cmd/gap` timed out during `TestGlobalReaddManifestOnlyHomeOwner/both-missing-no-lock`; `internal/find` passed. The complete package suite was not verified three times.

## Todo

x 2026-12-06 Make the 21 failing tests above pass, one finding at a time +gap id:skills-tdd-red note:/Users/ed/Developer/Atlas/GAP/.worktrees/tdd-skills/docs/plans/2026-12-05-skills-tdd-tests.md
