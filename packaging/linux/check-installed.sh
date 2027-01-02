#!/usr/bin/env bash
# This script must only run in a throwaway verification container.
set -euo pipefail
[[ -e /.dockerenv || -e /run/.containerenv ]]
tag=$1 arch=$2 format=$3
package="/packages/rimokon-linux-$arch.$format"
legacy="/verify/legacy.$format"

(cd /packages && sha256sum -c /verify/SHA256SUMS)

# Every package operation, even the first install and uninstall, uses a new
# home. The package owns only system files, never a user's settings.
export RIMOKON_NO_DISCOVERY=1
HOME=$(mktemp -d)
export HOME XDG_CONFIG_HOME="$HOME/config" XDG_DATA_HOME="$HOME/data" XDG_CACHE_HOME="$HOME/cache"
export XDG_STATE_HOME="$HOME/state" XDG_RUNTIME_DIR="$HOME/run"
mkdir -m700 "$XDG_CONFIG_HOME" "$XDG_DATA_HOME" "$XDG_CACHE_HOME" "$XDG_STATE_HOME" "$XDG_RUNTIME_DIR"
sim_pid=
cleanup() {
    if [[ -n $sim_pid ]]; then
        kill "$sim_pid" 2>/dev/null || true
        wait "$sim_pid" 2>/dev/null || true
    fi
    rm -rf -- "$HOME"
}
trap cleanup EXIT
export PATH=/usr/sbin:/usr/bin:/sbin:/bin

assert_empty_settings() {
    for name in beam rimokon; do
        if [[ -e $XDG_CONFIG_HOME/$name || -L $XDG_CONFIG_HOME/$name ]]; then
            echo "fresh installation created $name settings" >&2
            return 1
        fi
    done
}

assert_package_inventory() {
    # Both package managers list the package's owned paths, including empty
    # directories. Reject any home, skeleton or system-config payload.
    while IFS= read -r path; do
        case "$path" in /|/.|/usr|/usr/*) ;;
            *) echo "package owns an unexpected path: $path" >&2; return 1 ;;
        esac
    done
}

settings_snapshot() {
    (
        cd "$HOME"
        find config data cache state -type f -print0 | sort -z | xargs -0 -r sha256sum
        find config data cache state -printf '%y %m %p %l\n' | sort
    )
}

assert_same_snapshot() {
    local before after
    before=$(sha256sum < "$1")
    after=$(sha256sum < "$2")
    if [[ $before != "$after" ]]; then
        echo "package operation changed user settings, keys or state" >&2
        return 1
    fi
}

# A person's settings, under today's name and, as they may still have them, the old one
seed_settings() {
    for name in rimokon beam; do
        mkdir -m700 "$XDG_CONFIG_HOME/$name" "$XDG_CONFIG_HOME/$name/keys"
        (umask 077; mkdir -p "$XDG_STATE_HOME/$name" "$XDG_CACHE_HOME/$name" "$XDG_DATA_HOME/$name")
        printf '%s\n' 'default = "sim"' '[tv.sim]' 'kind = "lg"' 'host = "127.0.0.1"' > "$XDG_CONFIG_HOME/$name/config.toml"
        printf '# retained learned values\n' > "$XDG_STATE_HOME/$name/learned"
        printf 'fixture key\n' > "$XDG_CONFIG_HOME/$name/keys/retained.fixture"
        chmod 600 "$XDG_CONFIG_HOME/$name/keys/retained.fixture"
        printf 'retained state\n' > "$XDG_STATE_HOME/$name/retained.fixture"
        printf 'retained cache\n' > "$XDG_CACHE_HOME/$name/retained.fixture"
        printf 'retained data\n' > "$XDG_DATA_HOME/$name/retained.fixture"
    done
}

before_upgrade="$HOME/before-upgrade"
before_removal="$HOME/before-removal"
after_removal="$HOME/after-removal"
assert_empty_settings
case "$format" in
    deb)
        # First prove a fresh install, then an upgrade from v0.13.0's package. (It's a downgrade
        # to dpkg and rpm where the tag is only a check's.)
        dpkg -i "$package"
        [[ $(dpkg-query -W -f='${Package}' rimokon) == rimokon ]]
        [[ -x /usr/bin/rimokon ]]
        dpkg-query -L rimokon | assert_package_inventory
        rimokon --help >/dev/null
        rimokon version >/dev/null
        assert_empty_settings
        dpkg -r rimokon
        assert_empty_settings
        seed_settings
        settings_snapshot > "$before_upgrade"
        dpkg -i "$legacy"
        [[ -L /usr/bin/beam && -L /usr/share/beam-tv/skills/beam/SKILL.md ]]
        dpkg -i "$package"
        settings_snapshot > "$HOME/after-upgrade"
        assert_same_snapshot "$before_upgrade" "$HOME/after-upgrade"
        zsh_dir=/usr/share/zsh/vendor-completions
        [[ $(dpkg-query -W -f='${Architecture}' rimokon) == "$arch" ]]

        recommends=$(dpkg-query -W -f='${Recommends}' rimokon)
        for tool in ffmpeg yt-dlp qml-qt6 qml6-module-qtwebsockets; do
            [[ ", $recommends," == *", $tool,"* ]]
        done
        [[ -z $(dpkg-query -W -f='${Depends}' rimokon) ]]
        ;;
    rpm)
        # The release package is unsigned. RPM 6 requires a signature by
        # default; check the artifact SHA-256 above and keep RPM digest and
        # dependency checks enabled for this one package.
        find /usr/share -type d | sort > "$HOME/share-before"
        rpm -U --nosignature "$package"
        [[ $(rpm -q --qf '%{NAME}' rimokon) == rimokon ]]
        [[ -x /usr/bin/rimokon ]]
        rpm -ql rimokon | assert_package_inventory
        rimokon --help >/dev/null
        rimokon version >/dev/null
        assert_empty_settings
        rpm -e rimokon
        assert_empty_settings
        seed_settings
        settings_snapshot > "$before_upgrade"
        rpm -U --nosignature "$legacy"
        [[ -L /usr/bin/beam && -L /usr/share/beam-tv/skills/beam/SKILL.md ]]
        rpm -U --oldpackage --nosignature "$package"
        settings_snapshot > "$HOME/after-upgrade"
        assert_same_snapshot "$before_upgrade" "$HOME/after-upgrade"
        zsh_dir=/usr/share/zsh/site-functions
        case "$arch" in amd64) rpm_arch=x86_64 ;; arm64) rpm_arch=aarch64 ;; *) exit 1 ;; esac
        [[ $(rpm -q --qf '%{ARCH}' rimokon) == "$rpm_arch" ]]

        recommends=$(rpm -q --recommends rimokon)
        grep -Fxq ffmpeg <<<"$recommends"
        grep -Fxq yt-dlp <<<"$recommends"
        grep -Fxq quickshell <<<"$recommends"
        requires=$(rpm -q --requires rimokon)
        if grep -Eq '^(ffmpeg|yt-dlp|quickshell|python[^ ]*)( |$)' <<<"$requires"; then
            echo "Rimokon unexpectedly requires an optional runtime tool" >&2
            exit 1
        fi
        ;;
    *) exit 1 ;;
esac

[[ -x /usr/bin/rimokon && ! -L /usr/bin/rimokon ]]
# Fedora's base image need not include diffutils; SHA-256 is also the
# release's integrity check. Each read must succeed before comparing.
release_sum=$(sha256sum < "/packages/rimokon-linux-$arch")
installed_sum=$(sha256sum < /usr/bin/rimokon)
[[ $release_sum == "$installed_sum" ]]
units=/usr/lib/systemd/user
# One command, and nothing with a name from before v0.14
for path in /usr/bin/{beam,cast,dlna,tv-screen} /usr/share/beam-tv /usr/share/rimokon/skills/beam "$units/beam-mpris.service"; do
    if [[ -e $path || -L $path ]]; then
        echo "the package has $path, or the upgrade left it" >&2
        exit 1
    fi
done
test -s /usr/share/bash-completion/completions/rimokon
test -s /usr/share/fish/vendor_completions.d/rimokon.fish
test -s "$zsh_dir/_rimokon"
grep -Fxq 'ExecStart=/usr/bin/rimokon mpris' "$units/rimokon-mpris.service"

grep -Fxq 'ExecStart=/usr/bin/rimokon devmode renew --quiet' "$units/rimokon-devmode-renew.service"
test -s "$units/rimokon-devmode-renew.timer"
test -s /usr/share/rimokon/skills/rimokon/SKILL.md


rimokon --help > "$HOME/help"
grep -q 'rimokon help <command>' "$HOME/help"
[[ $(rimokon version) == "Rimokon $tag" ]]
for command in cast screen; do
    rimokon "$command" --help > "$HOME/$command-help"
    test -s "$HOME/$command-help"
done
# The remote and caster windows (#773): every file, and no other
(cd /usr/share/rimokon/apps/linux && sha256sum --quiet -c /verify/APP_SHA256SUMS)
[[ $(find /usr/share/rimokon/apps/linux -type f | wc -l) == "$(wc -l < /verify/APP_SHA256SUMS)" ]]
test -s /usr/share/applications/rimokon.desktop
# There's no Quickshell here and no Qt: the commands say how to get one, and with a stand-in they find the app.
# check-windows.sh opens the real windows.
mkdir "$HOME/quickshell"
printf '#!/bin/sh\nexit 9\n' > "$HOME/quickshell/qs"
chmod 755 "$HOME/quickshell/qs"
for window in remote cast; do
    code=0
    rimokon "$window" --window > "$HOME/window" 2>&1 || code=$?
    [[ $code == 4 ]]
    grep -Fq "needs Quickshell" "$HOME/window"
    PATH="$HOME/quickshell:$PATH" rimokon "$window" --window --check > "$HOME/window"
    grep -Fq "the $window window opens with $HOME/quickshell/qs" "$HOME/window"
done
rimokon web --help >/dev/null # which they name where there's neither
# No setup/discovery, and no TV outside the container's private loopback.
/verify/lg-sim --host 127.0.0.1 > "$HOME/lg-sim.log" 2>&1 &
sim_pid=$!
for _ in $(seq 120); do
    (exec 3<>/dev/tcp/127.0.0.1/3001) 2>/dev/null && break
    kill -0 "$sim_pid"
    sleep 1
done
(exec 3<>/dev/tcp/127.0.0.1/3001) 2>/dev/null
rimokon tv vol 21
rimokon tv status > "$HOME/status"
grep -q "volume:  21" "$HOME/status"
# Stop the simulator before checking that removal preserves the complete user
# directory set, including files created by the real installed CLI.
kill "$sim_pid"
wait "$sim_pid" 2>/dev/null || true
sim_pid=
settings_snapshot > "$before_removal"
case "$format" in
    deb) dpkg -r rimokon ;;
    rpm)
        rpm -e rimokon
        find /usr/share -type d | sort > "$HOME/share-after"
        if [[ $(sha256sum < "$HOME/share-before") != "$(sha256sum < "$HOME/share-after")" ]]; then
            echo "RPM removal left (or took) directories under /usr/share:" >&2
            comm -3 "$HOME/share-before" "$HOME/share-after" >&2
            exit 1
        fi
        ;;
esac
settings_snapshot > "$after_removal"
assert_same_snapshot "$before_removal" "$after_removal"
for path in /usr/bin/rimokon /usr/share/rimokon /usr/share/applications/rimokon.desktop; do
    if [[ -e $path || -L $path ]]; then
        echo "removal left $path" >&2
        exit 1
    fi
done
echo "Installed $format on $(uname -m): help, release version, loopback LG volume and retained settings after removal verified."
