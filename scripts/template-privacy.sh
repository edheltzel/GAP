#!/bin/sh
# Privacy gate for templates/personal-config. Run it before any push, PR or release that touches templates/.
#   scripts/template-privacy.sh           pre-review: manifest, digests, category scan, unpushed history, secret scan
#   scripts/template-privacy.sh --final   also needs a MANIFEST.tsv review row for the current payload tree,
#                                          and no template commit after the reviewed range
#   scripts/template-privacy.sh --record  CI: the manifest checks and the --final review binding, with git only
set -eu
GIT_NO_REPLACE_OBJECTS=1
export GIT_NO_REPLACE_OBJECTS
unset GIT_GRAFT_FILE
root=$(git rev-parse --show-toplevel)
cd "$root"
mode=${1:-}
dir=templates/personal-config
base=${TEMPLATE_PRIVACY_BASE:-origin/master}
check="go run ./internal/templatecheck/cmd"
fail=0
if ! git rev-parse -q --verify "$base^{commit}" >/dev/null; then
  echo "FAIL the base $base does not name a commit; fetch it or set TEMPLATE_PRIVACY_BASE"
  echo "template privacy: FAIL"
  exit 1
fi
if ! since=$(git rev-list --full-history "$base..HEAD" -- templates); then
  echo "FAIL could not list the template commits since $base"
  echo "template privacy: FAIL"
  exit 1
fi
grafts="$(git rev-parse --git-common-dir)/info/grafts"
if [ -e "$grafts" ]; then
  echo "FAIL this clone has a grafts file, which can hide history; remove $grafts first"
  echo "template privacy: FAIL"
  exit 1
fi
if [ "$(git rev-parse --is-shallow-repository)" != "false" ]; then
  echo "FAIL this clone has shallow history, so some template commits are missing; run git fetch --unshallow first"
  echo "template privacy: FAIL"
  exit 1
fi

if [ "$mode" != "--record" ]; then
echo "== category canaries and manifest checks (go test)"
go test -short -count=1 ./internal/templatecheck/... >/dev/null || { echo "FAIL the templatecheck tests, including the category canaries"; fail=1; }

echo "== every payload file resolves in the split ledger (go test)"
go test -count=1 -run 'TemplateManifestResolvesInLedger|SplitLedgerMatchesTree' ./cmd/gap >/dev/null || { echo "FAIL a MANIFEST.tsv ledger_id does not resolve to its public, active ledger instance"; fail=1; }

fi

echo "== manifest, digests and category scan"
if [ -n "$mode" ]; then $check check --final "$dir" || fail=1; else $check check "$dir" || fail=1; fi

if [ "$mode" != "--record" ]; then
echo "== every committed version of templates/ since $base (trees and raw blobs, no patch text)"
$check history "$base" || fail=1

echo "== secret scan"
if command -v gitleaks >/dev/null 2>&1; then
  gitleaks dir --no-banner --redact templates || fail=1
  leaks=$(gitleaks git --no-banner --redact --log-opts="--full-history --diff-merges=separate $base..HEAD -- templates" . 2>&1) || fail=1
  printf '%s\n' "$leaks"
  if printf '%s' "$leaks" | grep -q 'ERR' || { [ -n "$since" ] && ! printf '%s' "$leaks" | grep -Eq '[1-9][0-9]* commits scanned'; }; then
    echo "FAIL the history secret scan did not read the template commits"
    fail=1
  fi
else
  echo "FAIL gitleaks is not installed; the secret scan is part of the gate"
  fail=1
fi
fi

if [ -n "$mode" ]; then
  echo "== the review covers this exact candidate"
  if [ -n "$(git status --porcelain -- templates)" ]; then
    echo "FAIL templates/ has uncommitted changes; commit them and review the result"
    fail=1
  fi
  range=$($check review "$dir") || { echo "$range"; range=; fail=1; }
  if [ -n "$range" ] && [ -z "$since" ]; then
    echo "no template commits since $base: the review row's tree hash binds the payload, so the range may predate a squash merge"
  elif [ -n "$range" ]; then
    start=${range%%..*}; end=${range#*..}
    if ! git rev-parse -q --verify "$start^{commit}" >/dev/null || ! git rev-parse -q --verify "$end^{commit}" >/dev/null; then
      echo "FAIL the review range $range does not name two commits"
      fail=1
    elif ! git merge-base --is-ancestor "$start" "$end" || ! git merge-base --is-ancestor "$end" HEAD; then
      echo "FAIL the review range $range is not part of this branch's history"
      fail=1
    else
      all=$(git rev-list --full-history "$base..$end" -- templates)
      covered=$(git rev-list --full-history "$start..$end" -- templates)
      missing=
      for c in $all; do
        printf '%s\n' "$covered" | grep -qxF "$c" || missing="$missing $c"
      done
      if [ -z "$covered" ] || [ -n "$missing" ]; then
        echo "FAIL the review range $range does not cover every template commit since $base"
        fail=1
      fi
      late=$(git log --full-history --format=%h "$end..HEAD" -- templates ":(exclude)$dir/MANIFEST.tsv")
      if [ -n "$late" ]; then
        echo "FAIL template commits after the reviewed range $range: $late"
        fail=1
      fi
      reviewed=$(mktemp); later=$(mktemp); trap 'rm -f "$reviewed" "$later"' EXIT
      if git show "$end:$dir/MANIFEST.tsv" >"$reviewed" 2>/dev/null; then
        $check attested "$reviewed" "$dir/MANIFEST.tsv" || fail=1
        for c in $(git rev-list --full-history "$end..HEAD" -- "$dir/MANIFEST.tsv"); do
          if ! git show "$c:$dir/MANIFEST.tsv" >"$later" 2>/dev/null || ! $check attested "$reviewed" "$later" >/dev/null; then
            echo "FAIL MANIFEST.tsv at $(git rev-parse --short "$c") changed after the review beyond the review row and reviewed_by"
            fail=1
          fi
        done
      else
        echo "FAIL MANIFEST.tsv does not exist at the reviewed commit $end"
        fail=1
      fi
    fi
  fi
fi

if [ "$fail" -ne 0 ]; then echo "template privacy: FAIL"; exit 1; fi
echo "template privacy: PASS"
