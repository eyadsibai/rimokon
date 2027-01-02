#!/usr/bin/env bash
# Writes a release's formula and cask, the files beside this one, into a checkout of the tap, which
# also says that beam-tv and beam, as they were called until v0.13.0, are rimokon now:
#
#   packaging/homebrew/tap.sh TAP VERSION SOURCE_SHA256 APP_SHA256
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
die() { echo "tap.sh: $*" >&2; exit 1; }

[[ $# == 4 ]] || die "usage: tap.sh TAP VERSION SOURCE_SHA256 APP_SHA256"
tap=$1 version=$2 source_sha=$3 app_sha=$4
[[ -d $tap ]] || die "no folder $tap"
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$ ]] || die "not a version: $version"
for sha in "$source_sha" "$app_sha"; do
  # (the second is the hash of nothing: a download that failed)
  [[ $sha =~ ^[0-9a-f]{64}$ && $sha != e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 ]] ||
    die "not a file's sha256: $sha"
done
mkdir -p "$tap/Formula" "$tap/Casks"

# put FILE OLD NEW: OLD is in FILE exactly once, and becomes NEW
put() {
  local text rest
  text=$(<"$1")
  rest=${text#*"$2"}
  [[ $rest != "$text" && $rest != *"$2"* ]] || die "$(basename "$1") must have this once: $2"
  printf '%s\n' "${text%%"$2"*}$3$rest" > "$1"
}

none=$(printf '%064d' 0)
formula=$tap/Formula/rimokon.rb cask=$tap/Casks/rimokon.rb
cp "$here/Formula/rimokon.rb" "$formula"
put "$formula" "refs/tags/v0.0.0.tar.gz" "refs/tags/v$version.tar.gz"
put "$formula" "sha256 \"$none\"" "sha256 \"$source_sha\""
cp "$here/Casks/rimokon.rb" "$cask"
put "$cask" 'version "0.0.0"' "version \"$version\""
put "$cask" "sha256 \"$none\"" "sha256 \"$app_sha\""

# The old names go only when what they're called now is in the tap, both of this release
[[ -f $formula && $(<"$formula") == *"/v$version.tar.gz\""* ]] ||
  die "Formula/rimokon.rb isn't v$version's, so nothing is taken out of the tap"
[[ -f $cask && $(<"$cask") == *"version \"$version\""* ]] ||
  die "Casks/rimokon.rb isn't v$version's, so nothing is taken out of the tap"
cp "$here/formula_renames.json" "$here/cask_renames.json" "$tap/"
rm -f "$tap/Formula/beam-tv.rb" "$tap/Casks/beam.rb"
