#!/bin/sh
# Installs the Privatize CLI on macOS or Linux.
#
# It downloads the release archive and checksums.txt, checks the archive's SHA-256 against checksums.txt, and only
# then unpacks and installs it. Nothing downloaded is run before it is checked, and nothing is piped into a shell.
# When cosign is installed and the release carries a signature, the checksums file is verified too.
# If the install folder isn't on your PATH, one line is added to your shell's startup file so new terminal windows
# find `privatize` (PRIVATIZE_NO_MODIFY_PATH=1 leaves every file alone).
#
# At the end it offers to open Privatize, when a person is at the terminal (PRIVATIZE_NO_OPEN=1 leaves that out).
# It needs curl or wget, and tar.
#
# Read it first, then run it:
#   sh install.sh                  # newest release into ~/.local/bin
#   PRIVATIZE_VERSION=0.1.0 sh install.sh
#   PRIVATIZE_BIN_DIR=/usr/local/bin sudo -E sh install.sh
#   PRIVATIZE_NO_MODIFY_PATH=1 sh install.sh
#
# Windows: download the zip from https://privatize.net/install (winget and Scoop aren't set up yet).
set -eu

RELEASES="${PRIVATIZE_RELEASES:-https://github.com/theokayco/privatize/releases}"
VERSION="${PRIVATIZE_VERSION:-latest}"
BIN_DIR="${PRIVATIZE_BIN_DIR:-$HOME/.local/bin}"

# Colour only on a terminal, and never when NO_COLOR is set.
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
  green=$(printf '\033[32m'); red=$(printf '\033[31m'); yellow=$(printf '\033[33m'); dim=$(printf '\033[2m'); bold=$(printf '\033[1m'); off=$(printf '\033[0m')
else
  green=""; red=""; yellow=""; dim=""; bold=""; off=""
fi
say() { printf '%s\n' "$*"; }
ok() { printf '  %s✓%s %s\n' "$green" "$off" "$*"; }
note() { printf '    %s%s%s\n' "$dim" "$*" "$off"; }
fail() { printf '  %s✗%s %s\n' "$red" "$off" "$*" >&2; exit 1; }
cmd() { printf '    %-37s %s%s%s\n' "$1" "$dim" "$2" "$off"; }
shown() { case "$1" in "$HOME"/*) printf '~%s' "${1#"$HOME"}" ;; *) printf '%s' "$1" ;; esac; }

# A fresh Ubuntu has wget and no curl; a Mac has curl and no wget.
if command -v curl >/dev/null 2>&1; then
  get() { curl -fsSL -o "$2" "$1"; }
  # Where the releases page sends /latest: to /tag/v<version>.
  latest() { curl -fsSLI -o /dev/null -w '%{url_effective}' "$RELEASES/latest"; }
elif command -v wget >/dev/null 2>&1; then
  get() { wget -q -O "$2" "$1"; }
  latest() { wget -S --spider "$RELEASES/latest" 2>&1 | sed -n 's|^ *[Ll]ocation: *\([^ ]*/tag/[^ ]*\).*|\1|p' | tr -d '\r' | tail -n 1; }
else
  fail "curl or wget is needed to download Privatize."
fi
command -v tar >/dev/null 2>&1 || fail "tar is needed to unpack Privatize."

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "This installer is for Mac and Linux. On Windows, download the zip from https://privatize.net/install" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "There's no Privatize build for $(uname -m) yet." ;;
esac
case "$os/$arch" in
  darwin/arm64) machine="Mac (Apple silicon)" ;;
  darwin/amd64) machine="Mac (Intel)" ;;
  linux/arm64) machine="Linux (ARM)" ;;
  *) machine="Linux (x86-64)" ;;
esac

if [ "$VERSION" = "latest" ]; then
  tag_url=$(latest) || tag_url=""
  [ -n "$tag_url" ] || fail "Couldn't find the newest release. Check your internet connection and try again."
  tag=${tag_url##*/}
else
  tag="v${VERSION#v}"
fi
version=${tag#v}
case "$version" in
  *[!0-9A-Za-z.+-]* | "") fail "Unexpected version \"$version\"." ;;
esac

archive="privatize_${version}_${os}_${arch}.tar.gz"
base="$RELEASES/download/$tag"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

say ""
say "Installing Privatize CLI $version for $machine"
say ""

get "$base/$archive" "$tmp/$archive" || fail "Couldn't download $archive."
get "$base/checksums.txt" "$tmp/checksums.txt" || fail "Couldn't download checksums.txt."
ok "Downloaded"

signed=no
if command -v cosign >/dev/null 2>&1 &&
  get "$base/checksums.txt.sigstore.json" "$tmp/checksums.txt.sigstore.json" 2>/dev/null; then
  cosign verify-blob --bundle "$tmp/checksums.txt.sigstore.json" \
    --certificate-identity-regexp '^https://github.com/theokayco/privatize/' \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    "$tmp/checksums.txt" >/dev/null 2>&1 || fail "The release's signature doesn't check out. Nothing was installed."
  signed=yes
fi

expected=$(awk -v f="$archive" '$2 == f || $2 == "*"f { print $1 }' "$tmp/checksums.txt")
[ -n "$expected" ] || fail "$archive isn't listed in checksums.txt. Nothing was installed."
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | awk '{ print $1 }')
elif command -v shasum >/dev/null 2>&1; then
  actual=$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')
else
  fail "sha256sum or shasum is needed to check the download."
fi
[ "$expected" = "$actual" ] || fail "The download doesn't match the release's checksum. Nothing was installed."
if [ "$signed" = yes ]; then
  ok "Checked: the release is signed by theokayco/privatize and the download matches it"
else
  ok "Checked: the download matches the release's checksum"
  note "Install cosign and the release's signature is checked too."
fi

tar -xzf "$tmp/$archive" -C "$tmp" privatize || fail "Couldn't unpack $archive."
mkdir -p "$BIN_DIR" || fail "Couldn't make $BIN_DIR."
install -m 0755 "$tmp/privatize" "$BIN_DIR/privatize" 2>/dev/null ||
  { cp "$tmp/privatize" "$BIN_DIR/privatize" && chmod 0755 "$BIN_DIR/privatize"; } ||
  fail "Couldn't write to $BIN_DIR."
ok "Installed $(shown "$BIN_DIR/privatize")"

# ~/.local/bin isn't on the PATH on many Macs, so new users would get "command not found". Add it to the shell's
# startup file once; new terminal windows pick it up.
on_path=no
case ":$PATH:" in *":$BIN_DIR:"*) on_path=yes ;; esac
profile=""
path_added=no
if [ "$on_path" = no ] && [ "${PRIVATIZE_NO_MODIFY_PATH:-}" != 1 ] && [ "$(id -u)" != 0 ]; then
  case "${SHELL##*/}" in
    zsh) profile="${ZDOTDIR:-$HOME}/.zshrc" ;;
    bash)
      if [ "$os" = linux ]; then profile="$HOME/.bashrc"
      # A login bash reads only the first of these that exists, so never create one that hides another.
      elif [ -f "$HOME/.bash_profile" ]; then profile="$HOME/.bash_profile"
      elif [ -f "$HOME/.bash_login" ]; then profile="$HOME/.bash_login"
      elif [ -f "$HOME/.profile" ]; then profile="$HOME/.profile"
      else profile="$HOME/.bash_profile"; fi ;;
    fish) profile="${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/privatize.fish" ;;
    *) profile="$HOME/.profile" ;;
  esac
  # Written as $HOME/... when it's in the home folder, so the line still works if the home folder moves.
  case "$BIN_DIR" in "$HOME"/*) dir_text="\$HOME${BIN_DIR#"$HOME"}" ;; *) dir_text="$BIN_DIR" ;; esac
  case "$profile" in
    *.fish) line="fish_add_path -g \"$dir_text\"" ;;
    *) line="export PATH=\"$dir_text:\$PATH\"" ;;
  esac
  if [ -f "$profile" ] && { grep -qF "$BIN_DIR" "$profile" || grep -qF "$dir_text" "$profile"; } 2>/dev/null; then
    ok "$(shown "$BIN_DIR") is already on your PATH in $(shown "$profile")"
    path_added=yes
  elif { mkdir -p "${profile%/*}" &&
    { if [ -s "$profile" ]; then [ -z "$(tail -c 1 "$profile")" ] || printf '\n'; printf '\n'; fi
      printf '# Added by the Privatize CLI installer\n%s\n' "$line"; } >>"$profile"; } 2>/dev/null; then
    ok "Added $(shown "$BIN_DIR") to your PATH in $(shown "$profile")"
    path_added=yes
  fi
fi

say ""
say "${green}${bold}Privatize CLI $version is installed.${off}"

# With `curl … | sh` the script itself comes in on stdin, so the answer is read from the terminal.
open=no
if [ "${PRIVATIZE_NO_OPEN:-}" != 1 ] && [ -z "${CI:-}" ] && [ -z "${SUDO_USER:-}" ] && [ "${TERM:-dumb}" != dumb ] &&
  [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
  say ""
  printf '  %sPress Enter to open it now%s (or n for later) ' "$bold" "$off"
  answer=n
  read -r answer </dev/tty || { answer=n; say ""; }
  case "$answer" in [Nn]* | [Qq]*) ;; *) open=yes ;; esac
fi
if [ "$open" = yes ]; then
  rm -rf "$tmp"
  "$BIN_DIR/privatize" </dev/tty || true
fi

say ""
say "  To open it any time, type ${bold}privatize${off}. Or try:"
say ""
cmd "privatize who graph.facebook.com" "Who's behind an address"
cmd "privatize live" "Watch data collectors as it happens"
cmd "privatize block on" "Block them on this whole computer"
say ""
say "  Help: privatize help    ·    https://privatize.net"
say ""
# Last, so it's what people read: an installer can't change the PATH of the window it was started from.
if [ "$on_path" = no ]; then
  if [ "$path_added" = yes ]; then
    say "  ${yellow}${bold}! In this window${off}, run this once first. New windows don't need it:"
    say ""
    say "      ${bold}source $(shown "$profile")${off}"
  else
    say "  ${yellow}${bold}! One more step:${off} $(shown "$BIN_DIR") isn't on your PATH. To use privatize, run:"
    say ""
    say "      ${bold}export PATH=\"$BIN_DIR:\$PATH\"${off}"
    say ""
    say "    and add that line to your shell's startup file so new windows find it too."
  fi
  say ""
fi
