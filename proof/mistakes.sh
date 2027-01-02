#!/usr/bin/env bash
# Only a proof. mistakes.sh WHICH TEST...: the Mac's tests with mistakes in the app (plant.pl). Each TEST has to fail.
set -uo pipefail
which=$1
shift
git checkout -q HEAD -- macos core || exit 1
perl proof/plant.pl "$which" || exit 1
git diff HEAD -- macos
tests() {
  if [ "$which" = sound ]; then
    swiftc -o soundtests macos/Sources/Sound/{Session,Ear,Converter}.swift macos/Tests/SoundTests/main.swift && ./soundtests
  else
    # A test that waits for what never comes takes its 10 seconds
    perl -pi -e 's/Within\(6\*time\.Minute, "the Mac app/Within(12*time.Minute, "the Mac app/' core/internal/contract/frontend/mac_app_darwin_test.go
    go -C core test -count=1 -timeout 20m -run '^TestMacApp$' -v ./internal/contract/frontend
  fi
}
if tests > mistakes.log 2>&1; then
  cat mistakes.log; echo "nothing failed"; exit 1
fi
cat mistakes.log
bad=0
for name in "$@"; do grep -qF "FAIL $name: " mistakes.log || { echo "NOTE not caught: $name"; bad=1; }; done
exit $bad
