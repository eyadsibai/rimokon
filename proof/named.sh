#!/usr/bin/env bash
# named-tests has to fail for a test that skips itself, and for one that has another name now.
set -euo pipefail
cd "$(dirname "$0")/../core"
test=internal/shared/youtube/links_test.go
said=$(mktemp)
while IFS='|' read -r wants plant; do
    perl -0pi -e "$plant" "$test"
    if git diff --quiet "$test"; then
        echo "nothing was planted for: $wants"
        exit 1
    fi
    status=0
    go run ./cmd/named-tests mac-2 > "$said" 2>&1 < /dev/null || status=$?
    git checkout -q "$test"
    if [[ $status == 0 ]] || ! grep -F "TestLinkCases $wants" "$said"; then
        cat "$said"
        echo "exit $status: it doesn't say that TestLinkCases $wants"
        exit 1
    fi
done <<'END'
was skipped|s/func TestLinkCases\(t \*testing\.T\) \{/$&\n\tt.Skip("planted")/
didn't run|s/func TestLinkCases\(/func TestCasesOfLinks(/
END
echo "a planted skip and a renamed test are both found"
