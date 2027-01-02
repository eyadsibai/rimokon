#!/usr/bin/env bash
set -euo pipefail
# Never run the simulators without the isolated test network.
if [[ ${RIMOKON_NO_DISCOVERY:-} != 1 || ${RIMOKON_TEST_OWN_NETWORK:-} != 1 ]]; then
  echo 'Run through the sealed simulator test harness with discovery disabled and its own network.' >&2
  exit 2
fi
export RIMOKON_NO_DISCOVERY=1 RIMOKON_TEST_OWN_NETWORK=1
cd "$(dirname "$0")/../.."
repo=$PWD
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
cd core
for command in rimokon lg-sim denonavr-sim atv-sim; do
  go build -o "$build/$command" "./cmd/$command"
done
"$build/rimokon" --version >/dev/null
cd "$repo/raycast"
RIMOKON_RAYCAST_TEST_BIN=$build node --test tests/simulator.integration.mjs
