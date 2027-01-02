#!/usr/bin/env bash
# What people who have an older package from the AUR go through, in a disposable Arch container
# only: check-upgrade.sh <the new rimokon-bin package>, run from the checkout.
#
# From beam-tv-bin 0.10.1, 0.12.0 and 0.13.0 it's a move to another package, with one yes. From
# rimokon-bin 0.13.0 it's an ordinary update, which asks nothing. After each, the new package is
# all there is, and no folder or setting of the person's has changed.
#
# The old packages are made by their own recipes from their own files. Only the program in them
# is a stand-in, as nothing here needs the old one.
set -euo pipefail
[[ -e /.dockerenv || -e /run/.containerenv ]]
new=$1
[[ -f $new ]]
scratch=$(mktemp -d)
# The checkout may belong to another user, as on GitHub. What lets git read it then is in the settings of the home folder
# this was started with, which the next line leaves.
export GIT_CONFIG_GLOBAL="${GIT_CONFIG_GLOBAL:-$HOME/.gitconfig}"
export HOME="$scratch/home" XDG_CONFIG_HOME="$scratch/home/.config" XDG_STATE_HOME="$scratch/home/.local/state" RIMOKON_NO_DISCOVERY=1

fail() {
  echo "check-upgrade.sh, from $package $version: $*" >&2
  exit 1
}

build() { # the old package, as its release published it
  local recipe program archive
  dir="$scratch/$package-$version"
  mkdir "$dir"
  recipe="$dir/PKGBUILD"
  # Each source is the file beside the recipe, in place of the download of that name
  git show "v$version:packaging/aur/$package/PKGBUILD" |
    sed -e "s/^pkgver=.*/pkgver=$version/" -e '/^source/s/::[^"]*"/"/' >"$recipe"
  # shellcheck disable=SC1090,SC2154
  archive=$(source "$recipe" && echo "${source[0]}")
  # shellcheck disable=SC1090,SC2154
  program=$(source "$recipe" && echo "${source_x86_64[0]}")
  git archive --prefix="${archive%.tar.gz}/" -o "$dir/$archive" "v$version"
  printf '#!/bin/sh\necho "v%s"\n' "$version" >"$dir/$program"
  git show "v$version:packaging/aur/${package%-bin}.install" >"$dir/${package%-bin}.install"
  chown -R builder: "$scratch"
  su builder -c "cd '$dir' && makepkg --nodeps --noconfirm"
  old=("$dir/$package-$version"-*.pkg.tar.zst)
  [[ ${#old[@]} == 1 && -f ${old[0]} ]] || fail "no package: ${old[*]}"
}

settings() { find "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" -printf '%y %m %P %l\n' -type f -exec sha256sum {} + | sort; }

for from in beam-tv-bin:0.10.1 beam-tv-bin:0.12.0 beam-tv-bin:0.13.0 rimokon-bin:0.13.0; do
  package=${from%:*} version=${from#*:}
  build
  pacman -U --noconfirm "${old[@]}"
  [[ $(beam version) == "v$version" ]] || fail "the old package isn't installed"
  mkdir -p "$XDG_CONFIG_HOME/beam/keys" "$XDG_STATE_HOME/beam"
  echo paired >"$XDG_CONFIG_HOME/beam/keys/sentinel"
  echo learned >"$XDG_STATE_HOME/beam/learned"
  before=$(settings)

  if [[ $package == rimokon-bin ]]; then
    pacman -U --noconfirm "$new" || fail "an update that asks nothing fails"
  else
    printf 'y\n\n' | pacman -U "$new" 2>&1 | tee "$scratch/said" || fail "pacman refuses the new package"
    [[ $(grep -oF '[y/N]' "$scratch/said" | wc -l) == 1 ]] || fail "not one question that needs a yes"
    grep -Fq "Remove $package?" "$scratch/said" || fail "it doesn't ask about $package"
  fi

  # (before anything runs the program, which may write its log)
  [[ $(settings) == "$before" ]] || fail "the settings, keys or state changed: $(diff <(echo "$before") <(settings))"

  installed=$(pacman -Qq | grep -E '^(rimokon|beam-tv)' || true)
  [[ $installed == rimokon-bin ]] || fail "installed: ${installed//$'\n'/, }; want only rimokon-bin"
  pacman -Qk rimokon-bin || fail "files of the new package are missing"
  [[ $(readlink -f /usr/bin/rimokon) == /usr/lib/rimokon/bin/rimokon ]] || fail "rimokon isn't the program"
  [[ $(rimokon version) == Rimokon* ]] || fail "rimokon doesn't run"
  for command in beam cast dlna tv-screen; do
    [[ ! -e /usr/bin/$command && ! -L /usr/bin/$command ]] || fail "there's still a $command command"
  done
  for folder in lib share; do
    [[ -d /usr/$folder/rimokon && ! -L /usr/$folder/rimokon ]] || fail "/usr/$folder/rimokon isn't a folder"
    [[ ! -e /usr/$folder/beam-tv && ! -L /usr/$folder/beam-tv ]] || fail "/usr/$folder/beam-tv is still there"
  done
  pacman -R --noconfirm rimokon-bin
done
echo "beam-tv-bin 0.10.1, 0.12.0 and 0.13.0 and rimokon-bin 0.13.0 become this rimokon-bin, and nothing of them stays"
