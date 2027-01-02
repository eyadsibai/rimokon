#!/usr/bin/env bash
# Puts the probe's two cases beside the app's own.
set -euo pipefail
cd "$(dirname "$0")/.."
tests=macos/Tests/AppTests
cp proof/Probe.swift "$tests/"
perl -0pi -e 's/("what goes on stdin", givenOnStdin\),\n)/$1        ("what the remote\x27s parts say", probeRemote),\n        ("what the Cast window\x27s parts say", probeCast),\n/' "$tests/AppTests.swift"
grep -c probe "$tests/AppTests.swift"
