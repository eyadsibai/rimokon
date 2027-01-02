#!/usr/bin/env bash
# check-windows.sh <amd64|arm64> <dist-dir>: opens the remote and the caster from the built .deb and .rpm in fresh
# containers, on a virtual X11 screen with a simulated TV. They have what the package recommends for the windows and
# nothing else of a desktop. Run build-and-check.sh first, which makes the packages.
# until_true is given the functions that ShellCheck finds no call of
# shellcheck disable=SC2329
set -euo pipefail

app=/usr/share/rimokon/apps/linux

# ---- in the container, with a network: what the package recommends for its windows, the screen and the package ----
if [[ ${1-} == --prepare ]]; then
    package=$2
    again() { "$@" || { sleep 10; "$@"; } || { sleep 30; "$@"; }; } # an archive that's busy
    case "$package" in
        *.deb)
            export DEBIAN_FRONTEND=noninteractive
            mapfile -t needs < <(dpkg-deb -f "$package" Recommends | tr -d ' ' | tr , '\n' | grep -E '^(qml|qt6)')
            again apt-get update -qq
            again apt-get install -qq -y --no-install-recommends "${needs[@]}" xvfb xdotool >/dev/null
            dpkg -i "$package"
            ;;
        *.rpm)
            mapfile -t needs < <(rpm -qp --recommends "$package" 2>/dev/null | grep -E '^quickshell')
            again dnf install -q -y --setopt=install_weak_deps=False "${needs[@]}" xorg-x11-server-Xvfb xdotool
            rpm -U --nosignature "$package"
            ;;
    esac
    exit 0
fi

# ---- in the container, without a network: the windows ----
if [[ ${1-} == --open ]]; then
    HOME=$(mktemp -d)
    export HOME XDG_RUNTIME_DIR="$HOME/run" LANG=C.UTF-8 RIMOKON_NO_DISCOVERY=1
    export DISPLAY=:7 QT_QUICK_BACKEND=software LIBGL_ALWAYS_SOFTWARE=1
    mkdir -m700 "$XDG_RUNTIME_DIR"
    mkdir -p "$HOME/.config/rimokon"
    printf '%s\n' 'default = "sim"' '[tv.sim]' 'kind = "lg"' 'host = "127.0.0.1"' > "$HOME/.config/rimokon/config.toml"
    fail() { echo "$*" >&2; tail -n 40 "$HOME"/*.log "$HOME"/.local/state/*/*.log >&2 || true; exit 1; }
    until_true() { # what, command...
        local what=$1
        shift
        for _ in $(seq 100); do "$@" && return; sleep 0.2; done
        fail "never: $what"
    }
    /verify/lg-sim --host 127.0.0.1 > "$HOME/sim.log" 2>&1 &
    Xvfb :7 -noreset -screen 0 1280x1024x24 > "$HOME/screen.log" 2>&1 &
    listens() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
    until_true "the simulated TV" listens 3001
    until_true "the screen" xdotool getdisplaygeometry
    # What the TV was told, by its own account
    tv() { exec 3<>/dev/tcp/127.0.0.1/1817 && printf 'GET /_sim/state HTTP/1.0\r\n\r\n' >&3 && cat <&3; }
    tv_has() { [[ $(tv) =~ $1 ]]; }
    window() { xdotool search --onlyvisible --name "$1"; }
    no_window() { ! window "$1" > /dev/null; }
    # The windows' own programs: theirs is the app's folder on the command line, or a command that only they run
    running() { cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\0' ' ' | grep -Eq "$app|tv pipe|cast watch"; }
    nothing_runs() { ! running; }

    rimokon tv vol 21
    rimokon remote --window
    until_true "the remote" window '^Rimokon remote' > /dev/null
    xdotool windowfocus "$(window '^Rimokon remote')"
    press() { xdotool key "$1"; sleep 0.3; tv_has "$2"; } # the first ones can come before the remote has its TV
    until_true "OK on the TV" press Return ENTER
    until_true "Up on the TV" press Up UP
    until_true "a louder TV" press plus '"volume": ?2[2-9]'
    rimokon cast --window
    until_true "the caster" window '^Rimokon Cast' > /dev/null
    # Escape closes a window. In a box for text the first one only leaves the box
    closes() { no_window "$1" || { xdotool key Escape; sleep 0.3; no_window "$1"; }; }
    for title in '^Rimokon Cast' '^Rimokon remote'; do
        xdotool windowfocus "$(window "$title")"
        sleep 0.2
        until_true "the end of $title" closes "$title"
    done
    until_true "the end of all that the windows ran" nothing_runs
    # shellcheck source=/dev/null
    . /etc/os-release
    echo "$PRETTY_NAME: the remote and the caster opened with $(rimokon remote --window --check | sed 's/.* with //'), and the keys reached the simulated TV"
    exit 0
fi

if (( $# != 2 )); then
    echo "usage: check-windows.sh <amd64|arm64> <dist-dir>" >&2
    exit 2
fi
arch=$1
dist=$(cd "$2" && pwd -P)
here=$(cd "$(dirname "$0")" && pwd -P)
scratch=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/rimokon-windows.XXXXXX")
container=rimokon-windows-$$ prepared=localhost/rimokon-windows:$$
clean_up() { docker rm --force "$container" && docker rmi --force "$prepared"; } > /dev/null 2>&1
trap 'clean_up || true; rm -- "$scratch"/*; rmdir -- "$scratch"' EXIT
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go -C "$here/../../core" build -trimpath -o "$scratch/lg-sim" ./cmd/lg-sim
cp "$here/check-windows.sh" "$scratch/"
chmod 755 "$scratch" # the container's root may be another user here
mounts=(--mount "type=bind,src=$dist,dst=/packages,readonly" --mount "type=bind,src=$scratch,dst=/verify,readonly")
for image in ubuntu:24.04 debian:stable fedora:latest; do
    case "$image" in
        ubuntu:*|debian:*) format=deb ;;
        fedora:*) format=rpm ;;
    esac
    docker run --name "$container" "${mounts[@]}" "$image" /bin/bash /verify/check-windows.sh --prepare "/packages/rimokon-linux-$arch.$format"
    docker commit "$container" "$prepared" > /dev/null
    docker run --rm --init --network none "${mounts[@]}" "$prepared" /bin/bash /verify/check-windows.sh --open
    clean_up || true
done
