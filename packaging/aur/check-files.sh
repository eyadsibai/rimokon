#!/usr/bin/env bash
# The AUR and release jobs smoke-test the actual staged package, before publishing.
set -euo pipefail
pkgdir=$1
program="$pkgdir/usr/lib/rimokon/bin/rimokon"
[[ -x $program && ! -L $program ]]
# One command, and nothing with a name from before v0.14
[[ $(ls -A "$pkgdir/usr/bin") == rimokon && $(readlink "$pkgdir/usr/bin/rimokon") == /usr/lib/rimokon/bin/rimokon ]]
old=$(find "$pkgdir/usr" -name '*beam*' -o -name cast -o -name 'cast.*' -o -name 'dlna*' -o -name 'tv-screen*')
[[ -z $old ]] || { echo "old names in the package: $old" >&2; exit 1; }
examples="$pkgdir/usr/share/rimokon/examples"
[[ -f "$examples/config.toml" && ! -L "$examples/config.toml" ]]

home=$(mktemp -d)
trap 'rm -rf -- "$home"' EXIT
export HOME=$home XDG_CONFIG_HOME=$home/config XDG_STATE_HOME=$home/state
export XDG_DATA_HOME=$home/share XDG_CACHE_HOME=$home/cache XDG_RUNTIME_DIR=$home/run
export RIMOKON_NO_DISCOVERY=1
mkdir -m700 "$XDG_RUNTIME_DIR" "$home/tools"
# None of the test-only tools or optional downloaders may be needed for basic
# commands. FFmpeg remains the default runtime dependency.
for t in ffmpeg ffprobe; do
  ln -s "$(command -v "$t")" "$home/tools/$t"
done
run() { PATH="${program%/*}:$home/tools" "$program" "$@"; }
run --help >"$home/help"
grep -q 'rimokon help <command>' "$home/help"
for t in cast screen; do
  run "$t" --help >"$home/tool-help"
  test -s "$home/tool-help"
done
mkdir -p "$XDG_CONFIG_HOME/rimokon"
cp "$examples/config.toml" "$XDG_CONFIG_HOME/rimokon/config.toml"
run --complete tvs
run --complete speakers

run tvs
status=0
run youtube search rain >"$home/search-out" 2>"$home/search-err" || status=$?
[[ $status == 1 && ! -s "$home/search-out" ]]
grep -Fq 'YouTube search needs yt-dlp' "$home/search-err"
# An opt-in extractor on PATH still works. This fixture never makes a connection.
cat > "$home/tools/yt-dlp" <<'SH'
#!/bin/sh
IFS= read -r query
printf '%s\n' '{"entries":[{"id":"aaaaaaaaaaa","title":"Rain","channel":"C","duration":60}]}'
SH
chmod +x "$home/tools/yt-dlp"
run youtube search rain >"$home/search-out"
grep -Fq '"title": "Rain"' "$home/search-out"
cmp "$examples/config.toml" "$XDG_CONFIG_HOME/rimokon/config.toml"
