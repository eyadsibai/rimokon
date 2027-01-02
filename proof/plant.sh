#!/usr/bin/env bash
# plant.sh FAULT: changes the Mac app, or the Mac's limit on a connection, as a mistake would
set -euo pipefail
session=macos/Sources/Beam/RemoteSession.swift
case $1 in
  no-second-try) perl -0pi -e 's/again = Timer\.scheduledTimer\(withTimeInterval: Self\.tryAgainAfter.*?\n        \}\n//s' $session ;;
  each-pipe-asks) perl -pi -e 's/environment: asks \? \[:\] : \["RIMOKON_NO_PAIRING": "1"\]/environment: asks ? [:] : [:]/' $session ;;
  closed-goes-on) perl -0pi -e 's/(func stop\(\) \{\n        discardInput\(\)\n)        wanted = false\n        again\?\.invalidate\(\)\n        again = nil\n/$1/' $session ;;
  no-limit) perl -pi -e 's/return syscall\.SetsockoptInt\(fd, syscall\.IPPROTO_TCP, tcpRxtConnDropTime, int\(secs\)\)/_ = secs; return nil/' core/internal/shared/netdial/answered_darwin.go ;;
  *) echo "no fault named $1"; exit 2 ;;
esac
git diff --quiet && { echo "nothing planted: $1"; exit 1; }
git diff
