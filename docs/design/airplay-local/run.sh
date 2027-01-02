#!/usr/bin/env bash
# run.sh classic|airplay2 FOLDER
#
# The tests of ../airplay-local.md, in a place of their own: a network that nobody else is on, no
# sound, no system service to ask, and a home in memory, which is gone when it ends, however it
# ends. They need Linux, unshare and nsenter (util-linux), ip and ss (iproute2) and ffmpeg, and no
# root. FOLDER has the programs, which that page says how to get. What the receiver heard is there
# afterwards, in classic.pcm or airplay2.pcm, and what both ends said beside it.
set -euo pipefail
umask 077
if [[ ! ${1:-} =~ ^(classic|airplay2)$ || ! -d ${2:-} ]]; then
    echo 'usage: run.sh classic|airplay2 FOLDER' >&2
    exit 2
fi
kind=$1 folder=$(cd "$2" && pwd)

if (($# == 2)); then
    programs=(cliairplay shairport-sync/shairport-sync)
    [[ $kind == classic ]] || programs=(cliairplay shairport2/shairport-sync nqptp/nqptp)
    for file in "${programs[@]}"; do
        if [[ ! -x $folder/$file ]]; then
            echo "run.sh: there is no program $folder/$file. airplay-local.md says how to get it" >&2
            exit 1
        fi
    done
    if ! unshare --user --map-root-user --net true; then
        echo 'run.sh: without root, this system gives a program no network of its own (see above)' >&2
        exit 1
    fi
    # Root in there is this user out here. All that it starts ends with its first process, which is
    # this script again, with a third word. unshare itself ends on no weaker signal than KILL.
    exec timeout --foreground --verbose --kill-after=2 180 \
        unshare --user --map-root-user --net --mount --ipc --pid --fork --kill-child --mount-proc \
        bash "$0" "$kind" "$folder" sealed
fi
if [[ $(ip -o link show | awk '{ print $2 }') != lo: ]]; then
    echo 'run.sh: this network is not its own. Leave out the third word' >&2
    exit 2
fi
memory=/dev/shm # NQPTP and the receiver share the time there, and the home fits in beside it
mount -t tmpfs tmpfs "$memory"
for service in /run/dbus /run/avahi-daemon /run/systemd/resolve; do
    [[ ! -d $service ]] || mount -t tmpfs tmpfs "$service"
done
ip link set lo up
export HOME="$memory/home" TMPDIR="$memory/tmp" XDG_RUNTIME_DIR="$memory/runtime" \
    XDG_CONFIG_HOME="$memory/config" XDG_DATA_HOME="$memory/data" XDG_STATE_HOME="$memory/state" XDG_CACHE_HOME="$memory/cache"
mkdir -m 700 "$HOME" "$TMPDIR" "$XDG_RUNTIME_DIR" "$XDG_CONFIG_HOME" "$XDG_DATA_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME"
export PULSE_SERVER="unix:$memory/none" DBUS_SESSION_BUS_ADDRESS="unix:path=$memory/none" DBUS_SYSTEM_BUS_ADDRESS="unix:path=$memory/none"
unset DISPLAY WAYLAND_DISPLAY PIPEWIRE_REMOTE
export LD_LIBRARY_PATH="$folder/libprefix/lib:$folder/libprefix/lib64"

# wait_for WHAT COMMAND...: until COMMAND says yes, for 20 seconds at most
wait_for() {
    local what=$1
    shift
    for ((i = 0; i < 200; i++)); do
        if "$@"; then return; fi
        sleep 0.1
    done
    echo "run.sh: no $what. $folder/$kind-sender.log and $kind-receiver.log may say why" >&2
    exit 1
}
here=127.0.0.1 there=() address=127.0.0.1 port=5000 program=shairport-sync settings=
listens() { [[ -n $("${there[@]}" ss -H -lntu "sport = :$1") ]]; }

if [[ $kind == airplay2 ]]; then
    # Each end has a clock that needs UDP 319 and 320. So the receiver gets one more network. A
    # cable joins the two, and there's nothing else on it. The addresses are meant for documents.
    here=192.0.2.1 address=192.0.2.2 port=7000 program=shairport2
    settings='service_type = "airplay2"; nqptp_shared_memory_interface_name = "/rimokon-lab";'
    unshare --net sleep infinity &
    other=$!
    apart() { [[ $(readlink "/proc/$other/ns/net") != $(readlink /proc/self/ns/net) ]]; }
    wait_for "second network" apart
    there=(nsenter "--net=/proc/$other/ns/net")
    ip link add sender type veth peer name receiver netns "$other"
    ip addr add "$here/30" dev sender
    ip link set sender up
    "${there[@]}" ip link set lo up
    "${there[@]}" ip addr add "$address/30" dev receiver
    "${there[@]}" ip link set receiver up
    "${there[@]}" "$folder/nqptp/nqptp" -v >"$folder/airplay2-clock.log" 2>&1 &
    wait_for "clock on port 319" listens 319
    wait_for "clock on port 320" listens 320
fi

cat >"$memory/receiver.conf" <<CONFIG
general = { name = "Rimokon lab"; output_backend = "stdout"; mdns_backend = "metadata";
  address = "$address"; port = $port; ignore_volume_control = "yes"; $settings };
stdout = { output_rate = 44100; output_format = "S16_LE"; output_channels = 2; };
metadata = { enabled = "yes"; pipe_name = "$memory/metadata"; };
CONFIG
mkfifo "$memory/metadata"
cat "$memory/metadata" >"$memory/metadata.xml" &
"${there[@]}" "$folder/$program/shairport-sync" -c "$memory/receiver.conf" -vv \
    >"$folder/$kind.pcm" 2>"$folder/$kind-receiver.log" &
receiver=$!
wait_for "receiver" listens "$port"

asks=(--protocol raop --et '0,1' --cn '0,1')
if [[ $kind == airplay2 ]]; then
    # A real receiver says by mDNS what it can do. This one writes the same to its metadata.
    says() {
        raop=$(awk '/<code>73767267<\/code>/ { getline; getline; sub(/<\/data>.*/, ""); print; exit }' "$memory/metadata.xml" | base64 -d)
        features=$(sed -n 's/^txt=ft=//p' <<<"$raop") model=$(sed -n 's/^txt=am=//p' <<<"$raop")
        [[ -n $features && -n $model ]]
    }
    wait_for "word of what the receiver can do" says
    asks=(--protocol airplay2 --ap2-native --timing ptp --name 'Rimokon lab' --txt "features=$features" --am "$model")
fi
ffmpeg -nostdin -hide_banner -loglevel error -f lavfi -i 'sine=frequency=997:sample_rate=44100:duration=4' \
    -ac 2 -f s16le "$memory/tone.raw"
log=$folder/$kind-sender.log
: >"$log"
"$folder/cliairplay" "${asks[@]}" --volume 100 --if "$here" --port "$port" --cmdpipe "$memory/commands" \
    "$address" <"$memory/tone.raw" >"$log" 2>&1 &
sender=$!
wait_for "connection" grep -Fq '[STATUS] connected' "$log"
wait_for "sound on its way" grep -Fq '[STATUS] audio buffered_ms=' "$log"
[[ $kind == classic ]] || wait_for "common time" grep -q 'clock_ready.*state=ready' "$log"
printf 'START_UNIX_MS=0\nACTION=START\n' >"$memory/commands"
wait_for "start" grep -Fq '[STATUS] started' "$log"
wait_for "end of the tone" grep -Fq '[STATUS] eof' "$log"
sleep 2 # for what the receiver still has to play
printf 'ACTION=STOP\n' >"$memory/commands"
wait_for "stop" grep -Fq '[STATUS] stopped' "$log"
wait "$sender"
kill "$receiver"
wait "$receiver" || true
echo "What the receiver heard is in $folder/$kind.pcm"
