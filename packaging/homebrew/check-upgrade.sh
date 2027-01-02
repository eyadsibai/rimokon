#!/usr/bin/env bash
# Brings the packages that Homebrew has published to this checkout, as people do, by the steps of
# docs/install.md: beam-tv v0.12.0 and v0.13.0, which the new package takes the place of, and
# rimokon v0.13.0, which `brew upgrade` updates, or skips while the tap isn't trusted. On a Mac, the
# app too. It installs and removes packages and leaves its files behind, so it runs only on GitHub
# or in a container.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true || -e /run/.containerenv || -e /.dockerenv ]] ||
  { echo "check-upgrade.sh: only on GitHub or in a container" >&2; exit 1; }
cd "$(dirname "$0")/../.."
# The tap as it was when each was the latest release
v012=352eb3402be502dcef61558788f526089e1536b0
v013=89ee240406df03b4261290426893737340a524eb
version=0.14.0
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
# one_command WHEN: of all the names there were, only rimokon is left
one_command() {
  local old
  for old in beam cast dlna tv-screen; do
    [[ ! -e $(brew --prefix)/bin/$old && ! -L $(brew --prefix)/bin/$old ]] || fail "$1: $old is still there"
  done
}
# not_installed KIND NAME
not_installed() { if brew list "--$1" -1 | grep -Fx "$2"; then fail "$1 $2 is still installed"; fi; }
# doctor_says: whether rimokon doctor says that Homebrew skips it
doctor_says() { local said; said=$(rimokon doctor 2>&1) || true; [[ $said == *"brew upgrade skips Rimokon"* ]]; }

# The app: its processes, by the folder they run from
app_runs() { pgrep -fl '/Applications/(Beam|Rimokon)\.app/Contents/MacOS/' || true; }
login_items() { osascript -e 'tell application "System Events" to get the path of every login item' 2>&1 || true; }
one_rimokon_app() {
  installed cask rimokon "$version"
  [[ -d /Applications/Rimokon.app && ! -e /Applications/Beam.app ]] || fail "$1: Rimokon.app isn't the one app: $(ls -d /Applications/{Beam,Rimokon}.app 2>&1)"
  open /Applications/Rimokon.app
  sleep 10
  app_runs
  [[ $(app_runs | wc -l) -eq 1 && $(app_runs) == */Applications/Rimokon.app/* ]] || fail "$1: not one app, from Rimokon.app"
  [[ $(defaults read tv.beam.Beam upgradeCheck) == kept ]] || fail "$1: the app's settings are gone: $(defaults read tv.beam.Beam 2>&1)"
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

# publish: this checkout as v$version, as release.yml does. The old names' files stay as they are.
publish() {
  local file
  bash packaging/homebrew/tap.sh "$tap" "$version" "$(sha "$source")" "$(sha "$scratch/Rimokon-macOS.zip")"
  for file in "$tap/Formula/rimokon.rb" "$tap/Casks/rimokon.rb"; do
    sed -e "s|^  url \".*\.tar\.gz\"|  url \"file://$source\"|" \
      -e "s|^  url \".*\.zip\"|  url \"file://$scratch/Rimokon-macOS.zip\"|" "$file" >"$scratch/local.rb"
    cp "$scratch/local.rb" "$file"
    grep -Fq "  url \"file://$scratch/" "$file" || fail "$(basename "$file") would be downloaded"
  done
  git -C "$tap" add -A
  git -C "$tap" commit -qm "rimokon $version"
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

# guide NAME: run the commands that docs/install.md shows for whoever has the package NAME. The
# app's are for a Mac only.
guide() {
  sed -n '/^## Coming from 0\.13 or older$/,/^## /p' docs/install.md |
    sed -n "/brew-$1 -->\$/,/^ *\`\`\`\$/s/^ *brew /brew /p" >"$scratch/guide"
  [[ $mac ]] || { grep -v -- '--cask' "$scratch/guide" || true; } >"$scratch/commands"
  [[ ! $mac ]] || cp "$scratch/guide" "$scratch/commands"
  [[ $(wc -l <"$scratch/commands") -ge 2 ]] || fail "docs/install.md doesn't show the steps for $1, but: $(cat "$scratch/guide")"
  bash -euxo pipefail "$scratch/commands" </dev/null
}

upgraded() { # upgraded HOW
  installed formula rimokon "$version"
  says rimokon "$version"
  one_command "$1"
  [[ ! $mac ]] || one_rimokon_app "$1"
}

step "what the machine came with stays as it is: a plain upgrade would take all of it along"
for kind in formula ${mac:+cask}; do
  while read -r name; do
    brew pin "--$kind" "$name" >/dev/null 2>&1 || echo "not pinned: $name"
  done < <(brew list "--$kind" -1)
done
brew tap eyadsibai/tap "$tap"

step "this checkout's source, and its app"
# (Homebrew reads the version from this name)
source=$scratch/rimokon-$version.tar.gz
git archive --format=tar.gz --prefix="rimokon-$version/" -o "$source" HEAD
if [[ $mac ]]; then
  # as release.yml does it
  macos/build-app.sh
  ditto -c -k --keepParent macos/build/Rimokon.app "$scratch/Rimokon-macOS.zip"
else
  echo "no app on Linux" >"$scratch/Rimokon-macOS.zip"
fi

for old in "0.12.0 $v012" "0.13.0 $v013"; do
  step "beam-tv v${old% *}"
  tap_as "${old#* }"
  brew update
  install_old beam-tv beam "${old% *}"
  publish
  brew update
  if brew install --formula eyadsibai/tap/rimokon; then fail "rimokon went in beside beam-tv, which has the same command"; fi
  guide beam-tv
  not_installed formula beam-tv
  [[ ! $mac ]] || not_installed cask beam
  upgraded "the guide's steps from beam-tv v${old% *}"
  brew test eyadsibai/tap/rimokon
  [[ ! $mac ]] || brew uninstall --cask rimokon
  brew uninstall --formula --force rimokon
done

step "rimokon v0.13.0, from a tap that isn't trusted"
tap_as "$v013"
brew update
install_old rimokon rimokon 0.13.0
publish
brew untrust --formula eyadsibai/tap/rimokon
[[ ! $mac ]] || brew untrust --cask eyadsibai/tap/rimokon
if brew trust | grep -iF "$tap"; then fail "something of the tap is still trusted"; fi
brew update
brew upgrade
installed formula rimokon 0.13.0 # else Homebrew doesn't skip it now, and docs/install.md needn't say that it does
guide rimokon
upgraded "the guide's steps from rimokon v0.13.0"
if doctor_says; then fail "rimokon doctor says that a trusted tap isn't"; fi
brew untrust eyadsibai/tap
doctor_says || fail "rimokon doctor doesn't say that the tap isn't trusted: $(rimokon doctor 2>&1)"
printf '\nbeam-tv v0.12.0 and v0.13.0, and rimokon v0.13.0, all come to v%s\n' "$version"
