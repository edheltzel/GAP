# Installer Checks

Run `sh scripts/install_test.sh` from the repo root. It redirects release downloads and Git clones to local fixtures and tests both the default release and explicit source installs.

# Template privacy gate

Run `scripts/template-privacy.sh` from the repo root before any push, PR or release that touches `templates/`. `--final` is the check before a push; the plain run is the check before a review.

What it checks, with `internal/templatecheck`:

- **Manifest.** `templates/personal-config/MANIFEST.tsv` lists every payload file (`*.example`) with its sha256, ledger id, provenance and reviewer, plus one `review` row. Every cell is typed: `reviewed_by`, `reviewer` and `family` are each one lowercase name, and free text gets the same structure checks as the starter. The ids resolve in the split ledger.
- **Plain text only.** The starter, its README, `templates/AGENTS.md` and the manifest are printable ASCII with no URL of any kind, no raw HTML, no Markdown reference definition, no HTML entity, backslash or `%XX` code, and no link target but a plain relative path. A `<placeholder>` is lowercase words that are not HTML names, and in Markdown it sits inside a backtick code span. A task tag such as `id:<slug>` is not a URL.
- **Closed vocabulary.** Every word in the starter, its README, `templates/AGENTS.md` and the manifest's file rows must be listed in `internal/templatecheck/words.txt`; any other word fails, and so does any number of more than one digit or any dotted number such as `1.1`. In Markdown a code span opens and closes on one line. No braces anywhere and no `=` outside TOML; in TOML each line, commented or not, is parsed with gap's own TOML reader (`internal/tomlsubset`), and may only set one bare key the starter uses (`overlay`, `repo`, `description`, `tags`) or open `[policy]` or `[utilities.<id>]`; a line that does not parse may not hold `=`, open a table or start with a quote. A new word needs a line in that list, which the privacy review reads. A test fails if the list holds a word no template file uses.
- **No private values.** Every `/` must separate parts of a relative path (after a name character, a `<placeholder>`, `~/.config/gap`, or the starter's own `$(git rev-parse --git-common-dir)` before `/info/exclude`), so no absolute path can start anywhere. IP addresses, absolute paths, secret assignments, account names, and long high-entropy or hex strings fail. Emails, hostnames, handles and home paths are closed out by vocabulary: the only dotted names are the starter's own file names, the only `~` is `~/.config/gap` with no `..`, and the only `@` is the exact todo.txt tag `@waiting`. A value assigned to a key naming a user, host, home, mail or secret fails unless it is a `<placeholder>`.
- **History.** Every committed version of every file under `templates` since the base is scanned the same way, read from trees as raw files, never from patch text. Older manifests' digests and provenance must match their own commit. A shallow clone or a grafts file is refused, and replace refs are ignored.
- **Secrets.** gitleaks runs over the folder and that history, and the gate fails if it reads no history commits.
- **`--final`.** One `review` row must match the current payload, name a commit range on this branch that covers every template commit since the base, and be followed by no template commit; later manifest versions may differ from the reviewed one only in the review row and `reviewed_by`; nothing under `templates/` may be uncommitted.

The scanner judges form, not meaning: an approved word used as a name ("ask Mark") passes it. The different-family review of the exact payload bytes, bound by `--final`, is the check for meaning.

`TEMPLATE_PRIVACY_BASE` changes the base (default `origin/master`). CI (`.github/workflows/templates.yml`) runs `--record`: the manifest checks and the `--final` review binding and range coverage, with git only, against the pull request base or the commit before the push. The scans and gitleaks run on the reviewer's machine before any push.
