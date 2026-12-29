#!/bin/bash
# Installs or updates the Cot desktop app on a Mac (macOS 13+). No sudo.
#
#   curl -fsSL https://raw.githubusercontent.com/tuanna-hsp/cot/main/scripts/install-mac.sh | bash
#
# It downloads the app, checks it, quits a running Cot, puts the new one in
# Applications and opens it. The app keeps the servers it knows. Run it again
# at any time to update. Pass options after `bash -s --`:
#
#   --version vX.Y.Z   a given release instead of the latest
#
# This is only the app. scripts/install.sh installs Cot itself, on Linux.
#
# Macs have bash 3.2, so use nothing newer here.
set -euo pipefail

REPO=tuanna-hsp/cot

say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { printf 'install-mac.sh: %s\n' "$*" >&2; exit 1; }

TMP="" NEW="" OLD="" APP=""
cleanup() {
  # Stopped halfway through the swap: the old app goes back.
  if [ -n "$OLD" ] && [ -e "$OLD" ] && ! [ -e "$APP" ]; then mv "$OLD" "$APP" || true; fi
  [ -z "$NEW" ] || rm -rf "$NEW"
  [ -z "$TMP" ] || rm -rf "$TMP"
}

running() { pgrep -u "$(id -u)" -f "^$APP/Contents/MacOS/" >/dev/null; }

# In a function, so that a download of this script that breaks off runs nothing.
main() {
  local version=latest url dir installed
  while [ $# -gt 0 ]; do
    case "$1" in
      --version)
        case "${2:-}" in ""|-*) die "--version needs a value, such as v0.3.1" ;; esac
        version="$2"; shift ;;
      -h|--help)
        echo "Installs or updates the Cot desktop app. Option: --version vX.Y.Z (default: the latest release)"
        exit 0 ;;
      *) die "unknown option $1 (the only one is --version vX.Y.Z)" ;;
    esac
    shift
  done

  [ "$(uname -s)" = Darwin ] || die "this installs the Mac app. For Cot itself, on Linux, see https://github.com/$REPO/blob/main/docs/install.md"
  [ "$(id -u)" != 0 ] || die "run it without sudo, or the app belongs to root and cannot be updated later"
  [ "$(sw_vers -productVersion | cut -d. -f1)" -ge 13 ] || die "Cot needs macOS 13 or later; this Mac has $(sw_vers -productVersion)"

  # Update the app where it is. Only administrators can write to /Applications.
  dir=/Applications
  if ! [ -w "$dir" ] || { [ -e "$HOME/Applications/Cot.app" ] && ! [ -e "$dir/Cot.app" ]; }; then
    dir="$HOME/Applications"
    mkdir -p "$dir"
  fi
  APP="$dir/Cot.app"

  if [ "$version" = latest ]; then
    url="https://github.com/$REPO/releases/latest/download/Cot-macos.zip"
  else
    url="https://github.com/$REPO/releases/download/$version/Cot-macos.zip"
  fi
  trap cleanup EXIT
  trap 'exit 1' INT TERM HUP
  TMP="$(mktemp -d)"
  say "Downloading Cot ($version)"
  curl -fsSL -o "$TMP/Cot.zip" "$url" ||
    die "could not download $url; check the version and your network. The app of a new release comes a few minutes after the rest"
  ditto -xk "$TMP/Cot.zip" "$TMP" || die "could not unpack the download; try again"
  # The signature names no developer, but it does show a damaged app.
  codesign --verify --deep --strict "$TMP/Cot.app" || die "the downloaded app is damaged; try again"
  installed="$(plutil -extract CFBundleShortVersionString raw "$TMP/Cot.app/Contents/Info.plist")"

  # Next to the old one first, so that the swap is two renames.
  NEW="$dir/.Cot.app.new.$$"
  ditto "$TMP/Cot.app" "$NEW" || die "could not write to $dir"

  if running; then
    say "Quitting Cot"
    osascript -e "tell application \"$APP\" to quit" >/dev/null || true
    # It pauses the sessions on this Mac first.
    for _ in $(seq 1 20); do running || break; sleep 1; done
    ! running || die "Cot is still open. Quit it (Cmd-Q), then run this again"
  fi

  if [ -e "$APP" ]; then
    OLD="$dir/.Cot.app.old.$$"
    mv "$APP" "$OLD" ||
      die "could not replace $APP. Allow your terminal in System Settings > Privacy & Security > App Management, or move the old app to the Trash, then run this again"
  fi
  mv "$NEW" "$APP" || die "could not write $APP"
  [ -z "$OLD" ] || rm -rf "$OLD" || say "Could not delete the old app; it is in $OLD"

  say "Installed Cot $installed in $dir"
  open "$APP" || die "could not open $APP; open it yourself"
}

main "$@"
