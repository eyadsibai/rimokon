#!/usr/bin/env bash
# Brings the packages that Homebrew has published to this checkout, as people do, by the steps of
# docs/install.md: beam-tv v0.12.0 and v0.13.0, which the tap says are rimokon now, and rimokon
# v0.13.0. `brew upgrade` skips each of them while the tap isn't trusted. Then the release after
# this one comes by `brew upgrade` alone. On a Mac, the app too. It installs and removes packages
# and leaves its files behind, so it runs only on GitHub or in a container.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true || -e /run/.containerenv || -e /.dockerenv ]] ||
  { echo "check-upgrade.sh: only on GitHub or in a container" >&2; exit 1; }
cd "$(dirname "$0")/../.."
# The tap as it was when each was the latest release
v012=352eb3402be502dcef61558788f526089e1536b0
v013=89ee240406df03b4261290426893737340a524eb
version=0.14.0 next=0.15.0
mac=; [[ $(uname) != Darwin ]] || mac=1
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_AUTOREMOVE=1 RIMOKON_NO_DISCOVERY=1
# The harder case, which GitHub's Macs have anyway: the old version stays beside the new one
export HOMEBREW_NO_INSTALL_CLEANUP=1
unset HOMEBREW_NO_REQUIRE_TAP_TRUST
step() { printf '\n== %s\n' "$*"; }
fail() { echo "check-upgrade.sh: $*" >&2; exit 1; }
sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
# installed KIND NAME VERSION: it's there, and a formula's is the one in use. Older ones may be too.
installed() {
  local listed used
  listed=$(brew list "--$1" --versions "$2") || true
  [[ " $listed " == *" $3 "* ]] || fail "$1 $2 isn't at $3; brew lists: $listed"
  [[ $1 == formula ]] || return 0
  used=$(readlink "$(brew --prefix)/opt/$2") || true
  [[ ${used##*/} == "$3" ]] || fail "$2 $3 isn't the version in use: $used; brew lists: $listed"
}
says() { [[ $("$1" version) == *"v$2" ]] || fail "$1 isn't v$2: $("$1" version)"; }
# all_rimokon VERSION WHEN: the command and the app are at VERSION, and nothing has an old name
all_rimokon() {
  local old
  installed formula rimokon "$1"
  says rimokon "$1"
  for old in beam cast dlna tv-screen; do
    [[ ! -e $(brew --prefix)/bin/$old && ! -L $(brew --prefix)/bin/$old ]] || fail "$2: $old is still there"
  done
  [[ ! $mac ]] || one_rimokon_app "$1" "$2"
  if brew list --versions 2>&1 | grep -w beam; then fail "$2: Homebrew still has something by the old name"; fi
}
# doctor_says: whether rimokon doctor says that Homebrew skips it
doctor_says() { local said; said=$(rimokon doctor 2>&1) || true; [[ $said == *"brew upgrade skips Rimokon"* ]]; }

# The app: its processes, by the folder they run from
app_runs() { pgrep -fl '/Applications/(Beam|Rimokon)\.app/Contents/MacOS/' || true; }
login_items() { osascript -e 'tell application "System Events" to get the path of every login item' 2>&1 || true; }
one_rimokon_app() {
  installed cask rimokon "$1"
  [[ -d /Applications/Rimokon.app && ! -e /Applications/Beam.app ]] || fail "$2: Rimokon.app isn't the one app: $(ls -d /Applications/{Beam,Rimokon}.app 2>&1)"
  open /Applications/Rimokon.app
  sleep 10
  app_runs
  [[ $(app_runs | wc -l) -eq 1 && $(app_runs) == */Applications/Rimokon.app/* ]] || fail "$2: not one app, from Rimokon.app"
  [[ $(defaults read tv.beam.Beam upgradeCheck) == kept ]] || fail "$2: the app's settings are gone: $(defaults read tv.beam.Beam 2>&1)"
  # (only shown: a runner may not let us add one)
  echo "login items: $(login_items)"
}

scratch=$(mktemp -d)
tap=$scratch/tap
git clone -q https://github.com/eyadsibai/homebrew-tap.git "$tap"
git -C "$tap" checkout -q -B main "$v012"
git -C "$tap" config user.name test
git -C "$tap" config user.email test@example.invalid

# tap_as COMMIT: the tap has that commit's packages, in a new one, as `brew update` only goes on
tap_as() {
  local old
  git -C "$tap" read-tree -u --reset "$1"
  # An archive's folder has the repository's name, so renaming that gave v0.12.0's archive another
  # checksum than the one it was published with
  if [[ $1 == "$v012" ]]; then
    old=$tap/Formula/beam-tv.rb
    curl -fsSL --retry 5 -o "$scratch/published.tar.gz" "$(sed -n 's/^  url "\(.*\)"$/\1/p' "$old")"
    sed "s|^  sha256 \".*\"|  sha256 \"$(sha "$scratch/published.tar.gz")\"|" "$old" >"$scratch/local.rb"
    cp "$scratch/local.rb" "$old"
  fi
  git -C "$tap" add -A
  git -C "$tap" commit -q --allow-empty -m "as in $1"
}

# publish VERSION: this checkout as that release, as release.yml does
publish() {
  # (Homebrew reads the version from this name)
  local file source=$scratch/rimokon-$1.tar.gz
  git archive --format=tar.gz --prefix="rimokon-$1/" -o "$source" HEAD
  bash packaging/homebrew/tap.sh "$tap" "$1" "$(sha "$source")" "$(sha "$scratch/Rimokon-macOS.zip")"
  for file in "$tap/Formula/rimokon.rb" "$tap/Casks/rimokon.rb"; do
    sed -e "s|^  url \".*\.tar\.gz\"|  url \"file://$source\"|" \
      -e "s|^  url \".*\.zip\"|  url \"file://$scratch/Rimokon-macOS.zip\"|" "$file" >"$scratch/local.rb"
    cp "$scratch/local.rb" "$file"
    grep -Fq "  url \"file://$scratch/" "$file" || fail "$(basename "$file") would be downloaded"
  done
  git -C "$tap" add -A
  git -C "$tap" commit -qm "rimokon $1"
}

# install_old FORMULA CASK VERSION: by their full names, as the README had it
install_old() {
  brew install --formula "eyadsibai/tap/$1"
  installed formula "$1" "$3"
  says beam "$3"
  [[ $mac ]] || return 0
  brew install --cask "eyadsibai/tap/$2"
  installed cask "$2" "$3"
  launchctl setenv RIMOKON_NO_DISCOVERY 1
  # (v0.12.0's app knows only the old name, and v0.14.0 refuses it)
  launchctl setenv BEAM_NO_DISCOVERY 1
  defaults write tv.beam.Beam upgradeCheck kept
  osascript -e "tell application \"System Events\" to make login item at end with properties {path:\"$(old_app)\"}" || true
  open "$(old_app)"
  sleep 10
  app_runs
  [[ $(app_runs) == *"$(old_app)"/* ]] || fail "$(old_app) doesn't run"
  launchctl unsetenv BEAM_NO_DISCOVERY
}
old_app() { local app=/Applications/Rimokon.app; [[ -d $app ]] || app=/Applications/Beam.app; echo "$app"; }

# guide: run the commands that docs/install.md shows for Homebrew
guide() {
  sed -n '/^## Coming from 0\.13 or older$/,/^## /p' docs/install.md |
    sed -n '/<!-- brew -->$/,/^ *```$/s/^ *brew /brew /p' >"$scratch/commands"
  [[ $(wc -l <"$scratch/commands") -ge 2 ]] || fail "docs/install.md doesn't show the steps for Homebrew, but: $(cat "$scratch/commands")"
  bash -euxo pipefail "$scratch/commands" </dev/null
}

step "what the machine came with stays as it is: a plain upgrade would take all of it along"
for kind in formula ${mac:+cask}; do
  while read -r name; do
    brew pin "--$kind" "$name" >/dev/null 2>&1 || echo "not pinned: $name"
  done < <(brew list "--$kind" -1)
done
brew tap eyadsibai/tap "$tap"

step "this checkout's app"
if [[ $mac ]]; then
  # as release.yml does it
  macos/build-app.sh
  ditto -c -k --keepParent macos/build/Rimokon.app "$scratch/Rimokon-macOS.zip"
else
  echo "no app on Linux" >"$scratch/Rimokon-macOS.zip"
fi

# from VERSION COMMIT FORMULA CASK [updated [next]]: whoever has these, which the tap had at that
# commit, gets v$version by the guide. `updated`: Homebrew had updated by itself before they read it.
# `next`: and then v$next, as any release.
from() {
  local how="the guide's steps from $3 v$1"
  step "$3 v$1, from a tap that isn't trusted"
  tap_as "$2"
  brew update
  install_old "$3" "$4" "$1"
  # These two are trusted by now, as they were installed by their full names
  brew untrust --formula "eyadsibai/tap/$3"
  [[ ! $mac ]] || brew untrust --cask "eyadsibai/tap/$4"
  if brew trust | grep -iF "$tap"; then fail "something of the tap is still trusted"; fi
  publish "$version"
  if [[ ${5:-} == updated ]]; then
    brew update
    brew upgrade
    installed formula "$3" "$1" # else Homebrew doesn't skip it now, and docs/install.md needn't say that it does
  fi
  guide
  all_rimokon "$version" "$how"
  if [[ ${6:-} == next ]]; then
    publish "$next"
    brew update
    brew upgrade
    all_rimokon "$next" "v$next after $how"
  fi
  brew test eyadsibai/tap/rimokon
  if doctor_says; then fail "rimokon doctor says that a trusted tap isn't"; fi
  brew untrust eyadsibai/tap
  doctor_says || fail "rimokon doctor doesn't say that the tap isn't trusted: $(rimokon doctor 2>&1)"
  [[ ! $mac ]] || brew uninstall --cask rimokon
  brew uninstall --formula --force rimokon
}
from 0.12.0 "$v012" beam-tv beam
from 0.13.0 "$v013" beam-tv beam updated next
from 0.13.0 "$v013" rimokon rimokon updated
printf '\nbeam-tv v0.12.0 and v0.13.0, and rimokon v0.13.0, all come to v%s, and on to v%s\n' "$version" "$next"
