#!/usr/bin/env bash
# Only a proof. faults.sh FAULT TEST...: the Mac app's tests with the app as it was before, or with a mistake in it.
# Each TEST has to fail
set -uo pipefail
fault=$1; shift
git checkout -q HEAD -- macos core || exit 1
if [ "$fault" = as-it-was ]; then
  git checkout "$BEFORE" -- macos/Sources/Beam || exit 1
  perl -ni -e 's/ && !store\.pressing//; print unless /store\.pressLasts = /' macos/Tests/AppTests/AppTests.swift
  git diff --stat HEAD
else
  bash proof/plant.sh "$fault" || exit 1
fi
if go -C core test -count=1 -timeout 20m -run '^TestMacApp$' -v ./internal/contract/frontend > faults.log 2>&1; then
  cat faults.log; echo "nothing failed"; exit 1
fi
cat faults.log
bad=0
for name in "$@"; do grep -qF "FAIL $name: " faults.log || { echo "NOTE not caught: $name"; bad=1; }; done
exit $bad
