#!/bin/sh
# Install gap and say whether the shell can find it.
set -eu

repo="https://github.com/edheltzel/GAP.git"

need() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "$1 is not installed. Install $1, then run this again." >&2
		exit 1
	fi
}

probe_version() {
	case "$1:$PATH" in
	/*) ;;
	*) return 0 ;;
	esac
	case ":$PATH:" in
	*::*|*:[!/]*) return 0 ;;
	esac
	vfile="$(mktemp)" || return 0
	(ulimit -f 8; GAP_FORMAT=human exec "$1" --version > "$vfile" 2>/dev/null < /dev/null) &
	vpid=$!
	(sleep 3; kill -9 "$vpid") > /dev/null 2>&1 &
	vkiller=$!
	vline=""
	if wait "$vpid" > /dev/null 2>&1; then
		IFS= read -r vline < "$vfile" || :
	fi
	kill "$vkiller" > /dev/null 2>&1 || :
	rm -f "$vfile"
	printf '%s' "$vline"
}

path_hint() {
	found="$(command -v gap 2>/dev/null || true)"
	if [ -n "$found" ] && [ "$found" -ef "$1/gap" ]; then
		echo "Your shell can find it. Next: gap search, then gap add"
		return
	fi
	if [ -z "$found" ]; then
		echo "Your shell cannot find it yet."
	fi
	echo "Add this line to your shell config, then open a new terminal:"
	printf '  export PATH=%s:"$PATH"\n' "$(squote "$1")"
	if [ -n "$found" ]; then
		other="$(probe_version "$found")"
		other="${other%%
*}"
		printf '%s\n' "Warning: typing gap runs $found (${other:-version unknown}), not $1/gap. Put $1 before $(dirname "$found") in PATH (the line above). Delete $found only after that works and you no longer want it." >&2
	fi
}

install_completions() {
	if ! "$1" completion --install 2>/dev/null; then
		echo "No shell completions for ${SHELL:-this shell}. Run gap completion --install bash, zsh, or fish to add them."
	fi
}

squote() {
	rest=$1 quoted="" q="'"
	while :; do
		case "$rest" in
		*"$q"*) quoted="$quoted${rest%%"$q"*}$q\\$q$q"; rest=${rest#*"$q"} ;;
		*) printf "'%s%s'" "$quoted" "$rest"; return ;;
		esac
	done
}

install_man() (
	man1="${1%/*}/../share/man/man1"
	page=""
	if mkdir -p "$man1" && page="$(mktemp "$man1/gap.1.XXXXXX")" && GAP_FORMAT=human "$1" man > "$page" 2>/dev/null && chmod 644 "$page" && mv -f "$page" "$man1/gap.1"; then
		echo "Installed the manual: man gap"
		pages="$(cd -P "$man1" 2>/dev/null && pwd -P)" || exit 0
		mandir="$(cd -P "${1%/*}/../share/man" 2>/dev/null && pwd -P)" || exit 0
		found="$(man -w gap 2>/dev/null || true)"
		if command -v man >/dev/null 2>&1 && [ "$(cd -P "${found%/*}" 2>/dev/null && pwd -P)/${found##*/}" != "$pages/gap.1" ]; then
			echo "man cannot find it yet. Add this line to your shell config, then open a new terminal:"
			printf '  export MANPATH=%s:"$MANPATH"\n' "$(squote "$mandir")"
		fi
	else
		[ -z "$page" ] || rm -f "$page" 2>/dev/null || :
		echo "No manual installed. Run gap --help or gap <command> --help instead."
	fi
)

install_tldr() {
	"$1" tldr --install 2>/dev/null || :
}

sha256() {
	if command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	elif command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | awk '{print $1}'
	else
		echo "Neither shasum nor sha256sum is installed; cannot verify the download." >&2
		exit 1
	fi
}

install_release() {
	need curl
	need git
	need tar
	case "$(uname -s)" in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	*)
		echo "No gap release for $(uname -s). Releases cover macOS and Linux only." >&2
		exit 1
		;;
	esac
	case "$(uname -m)" in
	x86_64|amd64) arch=amd64 ;;
	arm64|aarch64) arch=arm64 ;;
	*)
		echo "No gap release for $(uname -m). Releases cover amd64 and arm64 only." >&2
		exit 1
		;;
	esac
	base="https://github.com/edheltzel/GAP/releases/latest/download"
	archive="gap_${os}_${arch}.tar.gz"
	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	echo "Downloading $base/$archive"
	curl -fsSL "$base/$archive" -o "$tmp/$archive"
	curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
	want="$(awk -v f="$archive" '$2 == f || $2 == "*" f {print $1}' "$tmp/checksums.txt")"
	if [ -z "$want" ]; then
		echo "checksums.txt has no entry for $archive; nothing installed." >&2
		exit 1
	fi
	got="$(sha256 "$tmp/$archive")"
	if [ "$got" != "$want" ]; then
		echo "Checksum mismatch for $archive (want $want, got $got); nothing installed." >&2
		exit 1
	fi
	mkdir -p "$tmp/x"
	tar -xzf "$tmp/$archive" -C "$tmp/x"
	if [ ! -f "$tmp/x/gap" ]; then
		echo "$archive has no gap binary; nothing installed." >&2
		exit 1
	fi

	gap_home="$HOME/.gap"
	checkout="$gap_home/checkout"
	if [ -d "$checkout/.git" ]; then
		git -C "$checkout" update-ref -d refs/tags/master > /dev/null 2>&1 || :
		branch="$(git -C "$checkout" symbolic-ref --short HEAD 2>/dev/null || true)"
		if [ "$branch" != master ]; then
			echo "$checkout is on '$branch', not master. Switch it to master, then run this again." >&2
			exit 1
		fi
		git -C "$checkout" fetch --quiet --no-tags origin master
		git -C "$checkout" merge --ff-only --quiet FETCH_HEAD
	elif [ -e "$checkout" ]; then
		echo "$checkout exists and is not a git checkout. Move it aside, then run this again." >&2
		exit 1
	else
		mkdir -p "$gap_home"
		git clone --quiet --no-tags --branch master "$repo" "$checkout"
	fi
	ensure_origin_head_for_gap_sync "$checkout"
	git -C "$checkout" update-ref -d refs/tags/master > /dev/null 2>&1 || :
	git -C "$checkout" fetch --quiet --no-tags --no-prune --refmap= origin "refs/tags/*:refs/tags/*" "^refs/tags/master" || :

	bin="$HOME/.local/bin"
	mkdir -p "$bin"
	cp "$tmp/x/gap" "$bin/.gap.$$"
	chmod 755 "$bin/.gap.$$"
	mv -f "$bin/.gap.$$" "$bin/gap"

	echo "Installed $bin/gap"
	echo "Keep the checkout at $checkout; gap reads it when it runs."
	install_completions "$bin/gap"
	install_man "$bin/gap"
	install_tldr "$bin/gap"
	path_hint "$bin"
}

go_version() {
	set -- $(go version 2>/dev/null)
	case "$3" in
	go*) printf '%s\n' "${3#go}" ;;
	esac
}

go_new_enough() {
	have="$(go_version)"
	need="$1"
	[ -n "$have" ] || return 1
	old="$IFS"
	IFS=.
	set -- $need
	n1=$1 n2=$2 n3=$3
	set -- $have
	h1=$1 h2=$2 h3=$3
	IFS="$old"
	[ "${h1:-0}" -gt "${n1:-0}" ] && return 0
	[ "${h1:-0}" -lt "${n1:-0}" ] && return 1
	[ "${h2:-0}" -gt "${n2:-0}" ] && return 0
	[ "${h2:-0}" -lt "${n2:-0}" ] && return 1
	[ "${h3:-0}" -ge "${n3:-0}" ]
}

ensure_origin_head_for_gap_sync() {
	git -C "$1" remote set-head origin master >/dev/null
}

install_source() {
	if ! command -v go >/dev/null 2>&1; then
		echo "Go is not installed. A source build needs Go 1.26.7 or newer (see go.mod), plus git. Install Go, then run this again with --source." >&2
		exit 1
	fi
	if ! go_new_enough 1.26.7; then
		echo "Go $(go_version) is older than go 1.26.7, the version go.mod requires. Install Go 1.26.7 or newer, then run this again with --source." >&2
		exit 1
	fi
	need git
	local_copy=0
	case "$0" in
	*/install.sh|install.sh) local_copy=1 ;;
	esac
	if [ "$local_copy" = 1 ]; then
		cd "$(dirname "$0")/.." || exit 1
	else
		mkdir -p "$HOME/.gap/checkouts"
		dir="$(mktemp -d "$HOME/.gap/checkouts/gap.XXXXXX")"
		git clone --single-branch --branch master "$repo" "$dir" >/dev/null
		ensure_origin_head_for_gap_sync "$dir"
		cd "$dir" || exit 1
	fi

	go install ./cmd/gap

	bin="$(go env GOBIN)"
	if [ -z "$bin" ]; then
		bin="$(go env GOPATH)/bin"
	fi

	echo "Installed $bin/gap"
	echo "Keep the source checkout at $PWD; gap reads it when it runs."
	install_completions "$bin/gap"
	install_man "$bin/gap"
	install_tldr "$bin/gap"
	path_hint "$bin"
}

from_source=0
if [ "${GAP_FROM_SOURCE:-}" = 1 ]; then
	from_source=1
fi
for arg in "$@"; do
	case "$arg" in
	--source) from_source=1 ;;
	*)
		echo "Unknown option $arg. The installer takes only --source, or GAP_FROM_SOURCE=1, to build from source." >&2
		exit 1
		;;
	esac
done

if [ "$from_source" = 1 ]; then
	install_source
else
	install_release
fi
