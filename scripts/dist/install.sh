#!/bin/sh
# Install marmot from a GitHub release.
#
#   curl -fsSL https://marmot.gaurav.zip/install.sh | sh                 the newest release
#   curl -fsSL https://marmot.gaurav.zip/install.sh | sh -s -- v0.1.0    a given release
#
# The release goes to ~/.marmot/VERSION, and ~/.marmot/current points to it. The command is
# ~/.marmot/bin/marmot. MARMOT_HOME changes ~/.marmot. With MARMOT_ATTEST=1, the GitHub CLI
# (gh) also verifies the build provenance of the tarball.
#
# The install needs curl, tar, xz (Linux) and sha256sum or shasum. marmot needs Go 1.27 or
# newer, and on macOS the Xcode command line tools.
{ # The braces make sh read the whole script before it runs, so a cut download does nothing.
set -eu
REPO=Gaurav-Gosain/marmot
HOME_DIR=${MARMOT_HOME:-$HOME/.marmot}
version=${1:-${MARMOT_VERSION:-latest}}

say() { printf '%s\n' "$*"; }
die() { printf 'marmot install: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "$1 is not installed. $2"; }

need curl "Install curl, then run the installer again."
need tar "Install tar, then run the installer again."

os=$(uname -s)
arch=$(uname -m)
case $os/$arch in
Linux/x86_64 | Linux/amd64) target=linux-amd64 ;;
Linux/aarch64 | Linux/arm64) target=linux-arm64 ;;
Darwin/arm64) target=darwin-arm64 ;;
Darwin/x86_64)
	# A shell under Rosetta on Apple silicon reports x86_64.
	if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || echo 0)" = 1 ]; then
		target=darwin-arm64
	else
		die "there is no release for Intel Macs. Build marmot from source: https://github.com/$REPO"
	fi
	;;
*) die "there is no release for $os/$arch. Build marmot from source: https://github.com/$REPO" ;;
esac
if [ "$os" = Linux ]; then need xz "Install xz (the xz-utils package), then run the installer again."; fi
if command -v sha256sum >/dev/null 2>&1; then sum="sha256sum"
elif command -v shasum >/dev/null 2>&1; then sum="shasum -a 256"
else die "sha256sum or shasum is not installed. Install one of them, then run the installer again."
fi

# MARMOT_RELEASE_BASE (for tests) replaces the release download URL, and may be a file:// URL.
proto='=https'
if [ -n "${MARMOT_RELEASE_BASE:-}" ]; then proto='=https,file'; fi
get() { curl -fsSL --proto "$proto" --tlsv1.2 --retry 3 "$@"; }

if [ "$version" = latest ] && [ -n "${MARMOT_RELEASE_BASE:-}" ]; then
	die "give the version with MARMOT_RELEASE_BASE"
elif [ "$version" = latest ]; then
	# The newest release, from the redirect of releases/latest (no API rate limit).
	url=$(get -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest") ||
		die "cannot reach github.com. Check the network, then run the installer again."
	version=${url##*/}
	case $version in v[0-9]*) ;; *) die "there is no marmot release yet. Build marmot from source: https://github.com/$REPO" ;; esac
fi
case $version in
v[0-9]*.[0-9]*.[0-9]*) ;;
*) die "$version is not a release version. Give a version like v0.1.0." ;;
esac

# A source install (make install) uses ~/.marmot as its own directory and replaces it.
if [ -e "$HOME_DIR/build/bin/marmot" ]; then
	die "$HOME_DIR has a source install (make install). Remove it, or set MARMOT_HOME to another directory."
fi

name=marmot-$version-$target
base=${MARMOT_RELEASE_BASE:-https://github.com/$REPO/releases/download/$version}
mkdir -p "$HOME_DIR"
tmp=$(mktemp -d "$HOME_DIR/.install.XXXXXX")
trap 'rm -rf "$tmp"' EXIT INT TERM

say "Downloading marmot $version for $target"
get -o "$tmp/$name.tar.xz" "$base/$name.tar.xz" || die "cannot download $base/$name.tar.xz"
get -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || die "cannot download $base/SHA256SUMS"

want=$(awk -v f="$name.tar.xz" '$2 == f || $2 == "*" f { print $1 }' "$tmp/SHA256SUMS")
[ -n "$want" ] || die "SHA256SUMS has no line for $name.tar.xz"
got=$(cd "$tmp" && $sum "$name.tar.xz" | awk '{ print $1 }')
[ "$got" = "$want" ] || die "the SHA-256 of $name.tar.xz is $got, but SHA256SUMS says $want. The download is not used."
say "SHA-256 checked: $got"

if [ "${MARMOT_ATTEST:-}" = 1 ]; then
	need gh "Install the GitHub CLI, or run the installer without MARMOT_ATTEST=1."
	gh attestation verify "$tmp/$name.tar.xz" -R "$REPO" >/dev/null || die "the build provenance of $name.tar.xz does not verify"
	say "Build provenance checked"
fi

(cd "$tmp" && tar -xJf "$name.tar.xz") || die "cannot unpack $name.tar.xz"
[ -x "$tmp/$name/build/bin/marmot" ] || die "$name.tar.xz has no build/bin/marmot"
rm -rf "${HOME_DIR:?}/$version"
mv "$tmp/$name" "$HOME_DIR/$version"
ln -sfn "$version" "$HOME_DIR/current"
mkdir -p "$HOME_DIR/bin"
ln -sf ../current/build/bin/marmot "$HOME_DIR/bin/marmot"

# MARMOT_OUTPUT=plain: under a coding agent marmot version writes JSON.
say "Installed $(MARMOT_OUTPUT=plain "$HOME_DIR/bin/marmot" version 2>/dev/null || echo "marmot $version") in $HOME_DIR/$version"
say ""
case ":$PATH:" in
*":$HOME_DIR/bin:"*) ;;
*)
	say "Add marmot to your PATH:"
	shell=${SHELL:-sh}
	case ${shell##*/} in
	fish) say "  fish_add_path $HOME_DIR/bin" ;;
	zsh) say "  echo 'export PATH=\"$HOME_DIR/bin:\$PATH\"' >> ~/.zshrc && export PATH=\"$HOME_DIR/bin:\$PATH\"" ;;
	bash) say "  echo 'export PATH=\"$HOME_DIR/bin:\$PATH\"' >> ~/.bashrc && export PATH=\"$HOME_DIR/bin:\$PATH\"" ;;
	*) say "  export PATH=\"$HOME_DIR/bin:\$PATH\"" ;;
	esac
	say ""
	;;
esac
say "Check the install with: marmot doctor"
exit 0
}
