#!/bin/bash
# Runs the Go tests in several processes at the same time: every test once, each part with a
# database of its own. With the race detector one process needs more than half an hour.
#
#   cd remote-manager && ../tools/test-parts.sh 3 -race
#
# The first argument is the number of parts (about one for each CPU core), the rest goes to
# "go test" when it builds. WRM_TEST_DB_URL works as with "go test".
set -euo pipefail

parts=$1
shift
here=$PWD
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

go test "$@" -c -o "$dir/wrm.test" .
"$dir/wrm.test" -test.list '.*' | grep -E '^(Test|Fuzz|Example)' >"$dir/names"
split -n "r/$parts" -a 2 "$dir/names" "$dir/part."

pids=()
for part in "$dir"/part.??; do
  pattern="^($(paste -sd'|' "$part"))\$"
  (cd "$here" && exec "$dir/wrm.test" -test.timeout 40m -test.run "$pattern") >"$part.log" 2>&1 &
  pids+=($!)
done

failed=0
i=0
for part in "$dir"/part.??; do
  if wait "${pids[i]}"; then
    echo "ok    part $((i + 1)), $(wc -l <"$part") tests, ${SECONDS}s"
  else
    echo "FAIL  part $((i + 1)):"
    cat "$part.log"
    grep -E '^(--- FAIL|panic:|WARNING: DATA RACE)' "$part.log" | sort | uniq -c || true
    failed=1
  fi
  i=$((i + 1))
done

# the other packages
mapfile -t others < <(go list ./... | grep -vxF "$(go list .)")
go test "$@" -count=1 "${others[@]}" || failed=1
exit $failed
