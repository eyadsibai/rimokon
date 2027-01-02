#!/usr/bin/env bash
# The package() step of the AUR packages, rimokon and rimokon-bin, run from the top of Rimokon's
# source: install-files.sh <pkgdir> <program> <pkgname>
# <program> is the Go program, built (rimokon) or downloaded (rimokon-bin).
set -euo pipefail
pkgdir=$1 program=$2 pkgname=$3
install -Dm755 "$program" "$pkgdir/usr/lib/rimokon/bin/rimokon"
install -d "$pkgdir/usr/bin"
ln -s /usr/lib/rimokon/bin/rimokon "$pkgdir/usr/bin/rimokon"

# Tab completion, the remote app, the Omarchy plugin, the examples and the agent skill
bash packaging/install-shared.sh "$pkgdir/usr" aur

units="$pkgdir/usr/lib/systemd/user"
install -Dm644 -t "$units" examples/systemd/{rimokon-devmode-renew.{service,timer},rimokon-mpris.service}
sed -i 's|%h/.local/bin/rimokon|/usr/bin/rimokon|' "$units"/{rimokon-devmode-renew,rimokon-mpris}.service

install -Dm644 README.md "$pkgdir/usr/share/doc/rimokon/README.md"
install -Dm644 LICENSE "$pkgdir/usr/share/licenses/$pkgname/LICENSE"
