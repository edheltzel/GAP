#!/bin/sh
# Run scripts/install.sh against a local fake release and repo in a throwaway HOME.
# Usage: sh scripts/install_test.sh
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
installer="$here/install.sh"
work="$(mktemp -d)"
release_repo=https://github.com/edheltzel/GAP.git
trap 'rm -rf "$work"' EXIT
fails=0

pass() { echo "ok - $1"; }
fail() { echo "not ok - $1"; fails=$((fails + 1)); }

case "$(uname -s)" in Darwin) os=darwin ;; *) os=linux ;; esac
case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; *) arch=arm64 ;; esac
archive="gap_${os}_${arch}.tar.gz"

g() { git -c user.name=test -c user.email=test@example.com -c init.defaultBranch=master "$@"; }

src="$work/src"
mkdir -p "$src/global" "$src/cmd/gap"
echo policy > "$src/global/AGENTS.md"
echo "package main" > "$src/cmd/gap/main.go"
g init --quiet "$src"
g -C "$src" add -A
g -C "$src" commit --quiet -m one
g -C "$src" update-ref refs/tags/v0.10.0 HEAD

rel="$work/release"
mkdir -p "$rel/stage"
cat > "$rel/stage/gap" <<'GAP'
#!/bin/sh
if [ "$1" = completion ]; then
	echo "$*" >> "$HOME/completion.log"
	[ -z "${FAKE_COMPLETION_FAIL:-}" ]
	exit
fi
if [ "$1" = tldr ]; then
	echo "$*" >> "$HOME/tldr.log"
	[ -z "${FAKE_TLDR_FAIL:-}" ]
	exit
fi
if [ "$1" = man ]; then
	[ -z "${FAKE_MAN_FAIL:-}" ] || exit 1
	echo '.TH GAP 1'
	exit
fi
if [ "$1" = --version ]; then
	echo "gap v0.11.0"
	exit
fi
echo fake-gap
GAP
chmod 755 "$rel/stage/gap"
tar -czf "$rel/$archive" -C "$rel/stage" gap
if command -v shasum >/dev/null 2>&1; then
	sum="$(shasum -a 256 "$rel/$archive" | awk '{print $1}')"
else
	sum="$(sha256sum "$rel/$archive" | awk '{print $1}')"
fi

tools="$work/tools"
mkdir -p "$tools"
for tool in awk chmod cp dirname git gzip mkdir mktemp mv rm sh sleep tar uname; do
	ln -s "$(command -v "$tool")" "$tools/$tool"
done
if command -v shasum >/dev/null 2>&1; then
	ln -s "$(command -v shasum)" "$tools/shasum"
else
	ln -s "$(command -v sha256sum)" "$tools/sha256sum"
fi
cat > "$tools/curl" <<'CURL'
#!/bin/sh
case "$2" in
https://github.com/edheltzel/GAP/releases/latest/download/*)
	cp "$RELEASE_FIXTURE/${2##*/}" "$4"
	;;
*) exit 1 ;;
esac
CURL
chmod 755 "$tools/curl"

mkdir -p "$work/tmp"
run_install() {
	env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh \
		XDG_DATA_HOME="$work/home/.local/share" XDG_CONFIG_HOME="$work/home/.config" \
		GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.$src.insteadOf" \
		GIT_CONFIG_VALUE_0="$release_repo" PATH="${install_path:-$tools}" \
		sh "$installer" "$@" > "$work/out" 2>&1
}

mkdir -p "$work/home"
echo "0000000000000000000000000000000000000000000000000000000000000000  $archive" > "$rel/checksums.txt"
if run_install; then
	fail "bad checksum aborts"
else
	if grep -q "Checksum mismatch" "$work/out"; then pass "bad checksum aborts"; else fail "bad checksum message"; cat "$work/out"; fi
fi
if [ -e "$work/home/.local/bin/gap" ] || [ -e "$work/home/.gap/checkout" ]; then fail "bad checksum installs nothing"; else pass "bad checksum installs nothing"; fi

echo "other  gap_plan9_mips.tar.gz" > "$rel/checksums.txt"
if run_install; then fail "missing checksum entry aborts"; else pass "missing checksum entry aborts"; fi

echo "$sum  $archive" > "$rel/checksums.txt"
if run_install; then pass "good checksum installs"; else fail "good checksum installs"; cat "$work/out"; fi
if [ -x "$work/home/.local/bin/gap" ] && [ "$("$work/home/.local/bin/gap")" = fake-gap ]; then pass "binary installed"; else fail "binary installed"; fi
if [ "$(cat "$work/home/completion.log" 2>/dev/null)" = "completion --install" ]; then pass "completions installed"; else fail "completions installed"; cat "$work/out"; fi
if [ "$(cat "$work/home/.local/share/man/man1/gap.1" 2>/dev/null)" = ".TH GAP 1" ]; then pass "man page installed"; else fail "man page installed"; cat "$work/out"; fi
if [ "$(cat "$work/home/tldr.log" 2>/dev/null)" = "tldr --install" ]; then pass "tldr page installed"; else fail "tldr page installed"; cat "$work/out"; fi
if [ -z "$(ls -A "$work/tmp")" ]; then pass "release download removed"; else fail "release download removed"; ls -A "$work/tmp"; fi
if [ -f "$work/home/.gap/checkout/global/AGENTS.md" ] && [ "$(git -C "$work/home/.gap/checkout" symbolic-ref HEAD)" = refs/heads/master ]; then pass "checkout cloned on master"; else fail "checkout cloned on master"; fi
if git -C "$work/home/.gap/checkout" rev-parse --verify --quiet refs/remotes/origin/HEAD >/dev/null; then pass "origin/HEAD set"; else fail "origin/HEAD set"; fi
if grep -q 'export PATH=' "$work/out"; then pass "PATH hint printed"; else fail "PATH hint printed"; cat "$work/out"; fi

old="$work/home/go/bin"
new="$work/home/.local/bin"
mkdir -p "$old"
printf '#!/bin/sh\nif [ "$1" = --version ]; then echo "gap v0.10.0 (devel+abc1234)"; exit; fi\necho old\n' > "$old/gap"
chmod 755 "$old/gap"
if install_path="$tools:$old:$new" run_install && grep -Fq "$old/gap" "$work/out" && grep -q 'export PATH=' "$work/out" && [ "$("$old/gap")" = old ]; then
	pass "warns about an earlier Go binary without replacing it"
else
	fail "shadowed release"; cat "$work/out"
fi
printf '#!/bin/sh\nif [ "$1" = --version ]; then while :; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; done; fi\necho old\n' > "$old/gap"
if install_path="$tools:$old:$new" run_install && grep -Fq "($old/gap" "$work/out" || grep -Fq "$old/gap (version unknown)" "$work/out"; then
	pass "a flooding shadow gap ends as version unknown"
else
	fail "a flooding shadow gap ends as version unknown"; tail -c 600 "$work/out"
fi
printf '#!/bin/sh\nif [ "$1" = --version ]; then echo "gap v0.10.0 (devel+abc1234)"; exit; fi\necho old\n' > "$old/gap"
install_path="$tools:$old:$new" run_install || :
last="$(tail -n 1 "$work/out")"
if case "$last" in *"gap v0.10.0 (devel+abc1234)"*) true ;; *) false ;; esac && case "$last" in *"$old/gap"*) true ;; *) false ;; esac && case "$last" in *"$new"*"before"*) true ;; *) false ;; esac; then
	pass "shadow warning is the last line, names the path, version and fix"
else
	fail "shadow warning is the last line"; cat "$work/out"
fi
if install_path="$tools:$new:$old" run_install && grep -q 'Your shell can find it' "$work/out"; then
	pass "release first on PATH"
else
	fail "release first on PATH"; cat "$work/out"
fi

unset install_path
echo two > "$src/global/AGENTS.md"
g -C "$src" commit --quiet -am two
g -C "$src" update-ref refs/tags/v0.11.0 HEAD
g -C "$src" update-ref refs/tags/master HEAD
if run_install && [ "$(cat "$work/home/.gap/checkout/global/AGENTS.md")" = two ]; then pass "rerun fast-forwards checkout"; else fail "rerun fast-forwards checkout"; cat "$work/out"; fi
if [ "$(git -C "$work/home/.gap/checkout" describe --tags)" = v0.11.0 ] && [ -z "$(git -C "$work/home/.gap/checkout" tag --list master)" ]; then pass "rerun fetches the new release tag"; else fail "rerun fetches the new release tag"; fi

export FAKE_COMPLETION_FAIL=1
if run_install && grep -q "No shell completions" "$work/out" && [ -x "$work/home/.local/bin/gap" ]; then pass "completion failure keeps the install"; else fail "completion failure keeps the install"; cat "$work/out"; fi
unset FAKE_COMPLETION_FAIL

export FAKE_TLDR_FAIL=1
if run_install && [ -x "$work/home/.local/bin/gap" ]; then pass "tldr failure keeps the install"; else fail "tldr failure keeps the install"; cat "$work/out"; fi
unset FAKE_TLDR_FAIL

rm -f "$work/home/.local/share/man/man1/gap.1"
export FAKE_MAN_FAIL=1
if run_install && grep -q "No manual installed" "$work/out" && [ ! -e "$work/home/.local/share/man/man1/gap.1" ] && [ ! -e "$work/home/.local/share/man/man1/gap.1.tmp" ]; then pass "man failure keeps the install"; else fail "man failure keeps the install"; cat "$work/out"; fi
unset FAKE_MAN_FAIL

rm -rf "$work/home" "$work/real"
mkdir -p "$work/home/.local" "$work/real/bin"
ln -s "$work/real/bin" "$work/home/.local/bin"
if run_install && [ "$(cat "$work/real/share/man/man1/gap.1" 2>/dev/null)" = ".TH GAP 1" ] && grep -q 'export PATH=' "$work/out"; then pass "symlinked bin installs the manual"; else fail "symlinked bin installs the manual"; cat "$work/out"; fi

rm -rf "$work/home" "$work/pages"
mkdir -p "$work/home/.local/share/man" "$work/pages"
ln -s "$work/pages" "$work/home/.local/share/man/man1"
printf '#!/bin/sh\necho "$MAN_FOUND"\n' > "$tools/man"
chmod 755 "$tools/man"
export MAN_FOUND="$work/pages/gap.1"
if run_install && [ -f "$work/pages/gap.1" ] && ! grep -q MANPATH "$work/out"; then pass "man finding the page prints no hint"; else fail "man finding the page prints no hint"; cat "$work/out"; fi
export MAN_FOUND="/usr/share/man/man1/other.1"
if run_install && grep -qF "export MANPATH='$(cd -P "$work/home/.local/share/man" && pwd -P)':\"\$MANPATH\"" "$work/out"; then pass "man missing the page prints the hint"; else fail "man missing the page prints the hint"; cat "$work/out"; fi
unset MAN_FOUND
rm -f "$tools/man"

if command -v go >/dev/null 2>&1; then
	rm -rf "$work/home" "$rel/stage"
	mkdir -p "$work/home" "$rel/stage"
	(cd "$here/.." && go build -o "$rel/stage/gap" ./cmd/gap)
	tar -czf "$rel/$archive" -C "$rel/stage" gap
	if command -v shasum >/dev/null 2>&1; then
		sum="$(shasum -a 256 "$rel/$archive" | awk '{print $1}')"
	else
		sum="$(sha256sum "$rel/$archive" | awk '{print $1}')"
	fi
	echo "$sum  $archive" > "$rel/checksums.txt"
	cat > "$tools/tldr" <<'TLDR'
#!/bin/sh
[ "$1" = --version ] && { echo "tealdeer 1.9.1"; exit; }
[ "$1" = --show-paths ] || exit 2
echo "Config dir:       $HOME/.config/tealdeer/ (OS convention)"
echo "Cache dir:        $HOME/.cache/tealdeer (OS convention)"
echo "Custom pages dir: $HOME/tldr custom/ (OS convention)"
TLDR
	chmod 755 "$tools/tldr"
	page="$work/home/tldr custom/gap.page.md"
	if run_install && cmp -s "$page" "$here/../docs/tldr/gap.md" && grep -q "Installed the tldr page" "$work/out" && grep -q "run tldr --update once, then tldr gap" "$work/out"; then pass "real gap installs the tldr page where tldr --show-paths says and asks for a first tldr --update"; else fail "real gap installs the tldr page where tldr --show-paths says and asks for a first tldr --update"; cat "$work/out"; fi
	echo "# my gap notes" > "$page"
	if run_install && [ "$(cat "$page")" = "# my gap notes" ] && grep -q "could not be verified as written by gap; kept it" "$work/out"; then pass "real gap keeps a hand-edited tldr page and says so"; else fail "real gap keeps a hand-edited tldr page and says so"; cat "$work/out"; fi
	if [ "$(head -n 1 "$work/home/.local/share/man/man1/gap.1" | cut -c1-10)" = ".TH GAP 1 " ]; then pass "real gap installs its manual"; else fail "real gap installs its manual"; cat "$work/out"; fi
	rm -f "$tools/tldr"
fi

rm -rf "$work/home" "$work/go"
mkdir -p "$work/home" "$work/go/bin"
cat > "$work/go/bin/go" <<'GO'
#!/bin/sh
echo "$*" >> "$HOME/go.log"
case "$1" in
env) echo "$GO_ENV_OUT" ;;
version) echo "$GO_VERSION_OUT" ;;
*) exit 0 ;;
esac
GO
chmod 755 "$work/go/bin/go"
tools_go="$work/tools-go"
rm -rf "$tools_go"
mkdir -p "$tools_go"
for tool in "$tools"/*; do ln -s "$tool" "$tools_go/$(basename "$tool")"; done
ln -sf "$work/go/bin/go" "$tools_go/go"

touch "$work/home/go.log"
if env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh PATH="$tools_go" \
	GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.$src.insteadOf" GIT_CONFIG_VALUE_0="$release_repo" \
	sh "$installer" > "$work/out" 2>&1 && ! grep -q '^install ' "$work/home/go.log" && [ -x "$work/home/.local/bin/gap" ]; then
	pass "go present still installs the release"
else
	fail "go present still installs the release"; cat "$work/out"; cat "$work/home/go.log" 2>/dev/null
fi

rm -rf "$work/home"
mkdir -p "$work/home"
if env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh PATH="$tools_go" \
	GO_ENV_OUT="$work/home/gopath/bin" GO_VERSION_OUT="go version go1.26.7 darwin/arm64" \
	sh "$installer" --source > "$work/out" 2>&1 && grep -q '^install ./cmd/gap$' "$work/home/go.log"; then
	pass "--source builds from source"
else
	fail "--source builds from source"; cat "$work/out"; cat "$work/home/go.log" 2>/dev/null
fi

rm -rf "$work/home"
mkdir -p "$work/home"
if env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh PATH="$tools_go" \
	GAP_FROM_SOURCE=1 GO_ENV_OUT="$work/home/gopath/bin" GO_VERSION_OUT="go version go1.26.7 darwin/arm64" \
	sh "$installer" > "$work/out" 2>&1 && grep -q '^install ./cmd/gap$' "$work/home/go.log"; then
	pass "GAP_FROM_SOURCE=1 builds from source"
else
	fail "GAP_FROM_SOURCE=1 builds from source"; cat "$work/out"; cat "$work/home/go.log" 2>/dev/null
fi

rm -rf "$work/home"
mkdir -p "$work/home"
if env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh PATH="$tools_go" \
	GO_ENV_OUT="$work/home/gopath/bin" GO_VERSION_OUT="go version go1.26.7 darwin/arm64" \
	GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.file://$src.insteadOf" GIT_CONFIG_VALUE_0="$release_repo" \
	sh -s -- --source < "$installer" > "$work/out" 2>&1 && grep -q '^install ./cmd/gap$' "$work/home/go.log"; then
	pass "sh -s -- --source builds from source"
else
	fail "sh -s -- --source builds from source"; cat "$work/out"; cat "$work/home/go.log" 2>/dev/null
fi

if git -C "$work"/home/.gap/checkouts/gap.* describe --tags --match v0.10.0 >/dev/null; then
	pass "source checkout retains the previous release"
else
	fail "source checkout lacks release history"
fi

if git -C "$(ls -d "$work"/home/.gap/checkouts/gap.* | head -n 1)" rev-parse --verify --quiet refs/remotes/origin/HEAD >/dev/null; then pass "source checkout has origin/HEAD set"; else fail "source checkout has origin/HEAD set"; fi

rm -rf "$work/home"
mkdir -p "$work/home"
if env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh PATH="$tools" \
	sh "$installer" --source > "$work/out" 2>&1; then
	fail "source without go refuses"
elif grep -q "Go is not installed" "$work/out" && [ ! -e "$work/home/.local/bin/gap" ] && [ ! -d "$work/home/.gap/checkouts" ]; then
	pass "source without go refuses"
else
	fail "source without go refuses"; cat "$work/out"
fi

rm -rf "$work/home"
mkdir -p "$work/home"
if env HOME="$work/home" RELEASE_FIXTURE="$rel" TMPDIR="$work/tmp" SHELL=/bin/zsh PATH="$tools_go" \
	GO_VERSION_OUT="go version go1.25.0 darwin/arm64" sh "$installer" --source > "$work/out" 2>&1; then
	fail "source with old go refuses"
elif grep -q "go 1.26.7" "$work/out" && [ ! -e "$work/home/.local/bin/gap" ]; then
	pass "source with old go refuses"
else
	fail "source with old go refuses"; cat "$work/out"
fi

if [ "$fails" -ne 0 ]; then
	echo "$fails failed"
	exit 1
fi
echo "all passed"
