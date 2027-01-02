#!/usr/bin/env bash
# Only a proof: without the limit on a connection, a key comes late. The tests have to see that
set -uo pipefail
bash proof/plant.sh no-limit || exit 1
cd core || exit 1
bad=0
caught() { # PACKAGE TEST CASE...: each of the cases has to fail
  local package=$1 run=$2 name
  shift 2
  go test -count=1 -timeout 15m -v "$package" -run "$run" > planted.log 2>&1
  grep -E '^ *--- |^ +[a-z_]+\.go:|build failed' planted.log
  ! grep -E 'address already in use|build failed' planted.log || bad=1
  for name in "$@"; do grep -qF -- "--- FAIL: $name (" planted.log || { echo "NOTE not caught: $name"; bad=1; }; done
}
caught ./internal/shared/netdial '^(TestAnsweredWithin|TestLimited)$' TestAnsweredWithin/tcp TestAnsweredWithin/tls TestLimited/tcp TestLimited/tls
caught ./internal/shared/keypress '^TestLink$' TestLink/a_key_the_network_holds_back_never_comes TestLink/a_key_that_takes_a_moment_to_be_written_is_limited_too \
  "TestLink/text_that's_lost_is_known" TestLink/sound_waits_for_the_network_a_moment,_and_no_longer
# (A Roku's key has a connection of its own, which doesn't open without a network: no limit is needed there)
caught ./internal/drivers/lostnet '^TestKeyNeverComesLate$/^(lg_pipe_soon|androidtv_pipe|samsung_pipe_soon)$' \
  TestKeyNeverComesLate/lg_pipe_soon TestKeyNeverComesLate/androidtv_pipe TestKeyNeverComesLate/samsung_pipe_soon
exit $bad
