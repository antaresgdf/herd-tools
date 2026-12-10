#!/bin/sh
# Installs herdr-tools from a dist folder or an https URL: picks the archive
# for this computer, checks it against SHA256SUMS, unpacks it and runs its
# herdr-tools install. Needs sh, tar, and shasum or sha256sum (curl for a URL).
#
#   sh install.sh [DIST|URL] [SUMS_SHA256]
#
# DIST defaults to the folder this script is in. A SHA256SUMS that comes from
# DIST proves the release arrived whole, not where it came from. Two ways to
# prove that too, with what you got from somewhere you trust apart from DIST:
#   HERDR_TOOLS_SIGNERS=FILE  an ssh allowed_signers file ("herdr-tools <key>"):
#                             SHA256SUMS.sig must be a good ssh-keygen -Y signature
#                             (namespace herdr-tools) by that key;
#   SUMS_SHA256               the SHA-256 SHA256SUMS must have.
set -eu

say() { printf 'herdr-tools: %s\n' "$*" >&2; }
die() { say "$*"; exit 1; }

src=${1:-$(dirname "$0")}
case "$src" in
  https://*) ;;
  http://*) die "refusing plain http: give an https URL or a folder" ;;
  *) [ -d "$src" ] || die "$src is not a folder"; src=$(cd "$src" && pwd -P) ;;
esac

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) die "$(uname -s) is not supported" ;;
esac
case "$(uname -m)" in
  arm64 | aarch64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) die "$(uname -m) is not supported" ;;
esac

data="${XDG_DATA_HOME:-$HOME/.local/share}/herdr-tools"
mkdir -p "$data/staging"
work=$(mktemp -d "$data/staging/install-XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM

fetch() {
  case "$src" in
    https://*) curl -fsSL --proto '=https' --tlsv1.2 -o "$work/$1" "${src%/}/$1" || die "cannot download ${src%/}/$1" ;;
    *) cp "$src/$1" "$work/$1" || die "$src has no $1" ;;
  esac
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  else shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

fetch SHA256SUMS
if [ -n "${HERDR_TOOLS_SIGNERS:-}" ]; then
  [ -f "$HERDR_TOOLS_SIGNERS" ] || die "HERDR_TOOLS_SIGNERS: $HERDR_TOOLS_SIGNERS is not a file"
  command -v ssh-keygen >/dev/null 2>&1 || die "checking the signature needs ssh-keygen (OpenSSH 8 or later)"
  fetch SHA256SUMS.sig
  ssh-keygen -Y verify -f "$HERDR_TOOLS_SIGNERS" -I herdr-tools -n herdr-tools -s "$work/SHA256SUMS.sig" \
    < "$work/SHA256SUMS" >/dev/null 2>&1 || die "SHA256SUMS.sig is not a good signature by a key in $HERDR_TOOLS_SIGNERS"
fi
if [ -n "${2:-}" ]; then
  sums=$(sha256 "$work/SHA256SUMS")
  [ "$sums" = "$2" ] || die "SHA256SUMS has SHA-256 $sums, not the $2 you gave"
fi
suffix="-$os-$arch.tar.gz"
name=$(awk -v s="$suffix" '{ n = $2; sub(/^\*/, "", n)
  if (n ~ /^herdr-tools-[0-9]/ && substr(n, length(n) - length(s) + 1) == s) print n }' "$work/SHA256SUMS")
[ -n "$name" ] || die "no herdr-tools archive for $os/$arch in $src"
[ "$(printf '%s\n' "$name" | wc -l | tr -d ' ')" = 1 ] || die "several herdr-tools archives for $os/$arch in $src"
want=$(awk -v n="$name" '{ m = $2; sub(/^\*/, "", m); if (m == n) print $1 }' "$work/SHA256SUMS")

fetch "$name"
got=$(sha256 "$work/$name")
[ "$got" = "$want" ] || die "$name: SHA-256 is $got, SHA256SUMS says $want"

tar -xzf "$work/$name" -C "$work"
top=${name%.tar.gz}
"$work/$top/bin/herdr-tools" install -from "$work/$top" -source "$src"
