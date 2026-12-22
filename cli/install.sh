#!/bin/sh
# Installs the Privatize CLI on macOS or Linux.
#
# It downloads the release archive and checksums.txt, checks the archive's SHA-256 against checksums.txt, and only
# then unpacks and installs it. Nothing downloaded is run before it is checked, and nothing is piped into a shell.
# When cosign is installed and the release carries a signature, the checksums file is verified too.
#
# Read it first, then run it:
#   sh install.sh                  # newest release into ~/.local/bin
#   PRIVATIZE_VERSION=0.1.0 sh install.sh
#   PRIVATIZE_BIN_DIR=/usr/local/bin sudo -E sh install.sh
#
# Windows: download the zip from https://privatize.net/install (winget and Scoop aren't set up yet).
set -eu

RELEASES="${PRIVATIZE_RELEASES:-https://github.com/theokayco/privatize/releases}"
VERSION="${PRIVATIZE_VERSION:-latest}"
BIN_DIR="${PRIVATIZE_BIN_DIR:-$HOME/.local/bin}"

say() { printf '%s\n' "$*"; }
fail() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || fail "curl is needed."
command -v tar >/dev/null 2>&1 || fail "tar is needed."

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "this script is for macOS and Linux. On Windows, download the zip from https://privatize.net/install" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "no build for $(uname -m)." ;;
esac

if [ "$VERSION" = "latest" ]; then
  # The releases page redirects /latest to /tag/v<version>.
  tag_url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$RELEASES/latest") || fail "couldn't find the newest release."
  tag=${tag_url##*/}
else
  tag="v${VERSION#v}"
fi
version=${tag#v}
case "$version" in
  *[!0-9A-Za-z.+-]* | "") fail "unexpected version \"$version\"." ;;
esac

archive="privatize_${version}_${os}_${arch}.tar.gz"
base="$RELEASES/download/$tag"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

say "Downloading Privatize CLI $version for $os/$arch"
curl -fsSL -o "$tmp/$archive" "$base/$archive" || fail "couldn't download $archive."
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || fail "couldn't download checksums.txt."

if command -v cosign >/dev/null 2>&1 &&
  curl -fsSL -o "$tmp/checksums.txt.sigstore.json" "$base/checksums.txt.sigstore.json" 2>/dev/null; then
  cosign verify-blob --bundle "$tmp/checksums.txt.sigstore.json" \
    --certificate-identity-regexp '^https://github.com/theokayco/privatize/' \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    "$tmp/checksums.txt" >/dev/null 2>&1 || fail "the signature on checksums.txt doesn't verify. Nothing was installed."
  say "Signature on checksums.txt verified."
else
  say "Signature not checked (install cosign to check it too). The checksum is still checked."
fi

expected=$(awk -v f="$archive" '$2 == f || $2 == "*"f { print $1 }' "$tmp/checksums.txt")
[ -n "$expected" ] || fail "$archive isn't listed in checksums.txt."
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | awk '{ print $1 }')
elif command -v shasum >/dev/null 2>&1; then
  actual=$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')
else
  fail "sha256sum or shasum is needed to check the download."
fi
[ "$expected" = "$actual" ] || fail "checksum mismatch for $archive. Nothing was installed."
say "Checksum verified."

tar -xzf "$tmp/$archive" -C "$tmp" privatize || fail "couldn't unpack $archive."
mkdir -p "$BIN_DIR"
install -m 0755 "$tmp/privatize" "$BIN_DIR/privatize" 2>/dev/null || { cp "$tmp/privatize" "$BIN_DIR/privatize" && chmod 0755 "$BIN_DIR/privatize"; }

say "Installed $BIN_DIR/privatize"
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) say "Add $BIN_DIR to your PATH, for example: export PATH=\"$BIN_DIR:\$PATH\"" ;;
esac
say "Try: privatize who graph.facebook.com"
