#!/usr/bin/env bash
# run.sh [--pure-loopback] [--smoke | --high-fps] [--repeat]
# run.sh --unit
#
# The experiment of ../webrtc-278-measurements.md, in a place of its own: a network that nobody
# else is on, no desktop, no sound, no system service to ask, and a home with a browser profile
# in memory, which is gone when it ends, however it ends. It needs Linux, Node, unshare
# (util-linux), ip (iproute2) and Chrome or Chromium (CHROME says which one), and no root.
# --unit runs its helpers' tests, which need only Node.
set -euo pipefail
cd "$(dirname "$0")"
if [[ ${1:-} == --unit ]]; then
    exec node --test measure.test.mjs stun.test.mjs
fi
# Chrome offers another peer no address while a loopback one is all it has. So there's an
# interface that leads nowhere, with an address that's meant for documents.
address=192.0.2.1
if [[ ${1:-} == --pure-loopback ]]; then
    shift
    address=
fi
for name in google-chrome-stable google-chrome chromium chromium-browser; do
    : "${CHROME:=$(command -v "$name" || true)}"
done
if [[ -z $CHROME ]]; then
    echo 'run.sh: there is no Chrome or Chromium here. CHROME=/path/to/one names it' >&2
    exit 1
fi
export CHROME
# A version manager's `node` looks in the home for the one to run, and the home is another one in there
node=$(node -p process.execPath)
if ! unshare --user --map-root-user --net true; then
    echo 'run.sh: without root, this system gives a program no network of its own (see above)' >&2
    exit 1
fi
scratch=$(mktemp -d)
trap 'rmdir "$scratch"' EXIT
# Root in there is this user out here. All that it starts ends with its first process, which is
# the shell and not Node: as the first one, Node wouldn't end on Ctrl-C.
# shellcheck disable=SC2016 # (the inner shell expands them)
unshare --user --map-root-user --net --mount --pid --fork --kill-child --mount-proc bash -euo pipefail -c '
    scratch=$1 address=$2 node=$3
    shift 3
    mount -t tmpfs tmpfs "$scratch"
    for service in /run/dbus /run/avahi-daemon /run/systemd/resolve; do
        [[ ! -d $service ]] || mount -t tmpfs tmpfs "$service"
    done
    ip link set lo up
    if [[ -n $address ]]; then
        ip link add webrtc-lab type dummy
        ip link set webrtc-lab addrgenmode none
        ip addr add "$address/24" dev webrtc-lab
        ip link set webrtc-lab up
    fi
    export HOME="$scratch/home" TMPDIR="$scratch/tmp" XDG_RUNTIME_DIR="$scratch/runtime" \
        XDG_CONFIG_HOME="$scratch/config" XDG_DATA_HOME="$scratch/data" XDG_STATE_HOME="$scratch/state" XDG_CACHE_HOME="$scratch/cache"
    mkdir -m 700 "$HOME" "$TMPDIR" "$XDG_RUNTIME_DIR" "$XDG_CONFIG_HOME" "$XDG_DATA_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME"
    export PULSE_SERVER="unix:$scratch/none" DBUS_SESSION_BUS_ADDRESS="unix:path=$scratch/none" DBUS_SYSTEM_BUS_ADDRESS="unix:path=$scratch/none"
    unset DISPLAY WAYLAND_DISPLAY PIPEWIRE_REMOTE
    export RIMOKON_WEBRTC_SCRATCH="$scratch" RIMOKON_WEBRTC_ADDRESS="$address"
    "$node" run.mjs "$@" || exit
' run.sh "$scratch" "$address" "$node" "$@"
