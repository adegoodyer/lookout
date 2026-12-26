#!/usr/bin/env bash
# e2e.sh - overwatch's browser tests from start to end: build overwatch, make the example repo, start overwatch on it with its
# log in a file, run the Playwright tests in e2e/, then search the log for what must never be in it (UAT X.3): words
# from the example's docs, the search text a test puts in a URL and the repo's path. task e2e and CI run it.
#
# Needs Go, Node and Playwright's Chromium (npx playwright install chromium). PORT picks the port (default 18080).
set -euo pipefail
cd "$(dirname "$0")/.."
port=${PORT:-18080}
work=$(mktemp -d)
trap 'kill "${pid:-}" 2>/dev/null || true; rm -rf "$work"' EXIT

go run ./cmd/build >/dev/null
go build -o "$work/overwatch" ./cmd/overwatch
examples/make-repo.sh "$work/example" >/dev/null
# the live tests edit a repo and stop and start an overwatch of their own, so the other tests' pages stay still
examples/make-repo.sh "$work/live" >/dev/null
export LIVE_DIR="$work/live" LIVE_BIN="$work/overwatch" LIVE_PORT=$((port + 1))
# and so do the board-sync tests, which also run a receiver on the port after
examples/make-repo.sh "$work/sync" >/dev/null
export SYNC_DIR="$work/sync" SYNC_PORT=$((port + 2))
examples/make-sessions.sh "$work/example" "$work/sessions"
OVERWATCH_SESSIONS_DIR="$work/sessions" OVERWATCH_CONFIG="$work/example/overwatch.yaml" OVERWATCH_LISTEN="127.0.0.1:$port" "$work/overwatch" serve >"$work/overwatch.log" 2>&1 &
pid=$!
for _ in $(seq 1 50); do curl -sf -o /dev/null "http://127.0.0.1:$port/readyz" && break; sleep 0.2; done
curl -sf -o /dev/null "http://127.0.0.1:$port/readyz" || { echo "e2e: overwatch didn't start:"; cat "$work/overwatch.log"; exit 1; }

(cd e2e && { [ -d node_modules ] || npm ci --no-audit --no-fund; } && BASE_URL="http://127.0.0.1:$port" npx playwright test "$@")

# the log holds routes and statuses, never what the docs say, what was searched for or where the repos are
for never in "cloud cost" "billing CSV" "Postgres" "secret-search-text" "zzzznothing" "Which columns" "Stuck rollouts" "$work/example"; do
  if grep -qF "$never" "$work/overwatch.log"; then
    echo "e2e: the log holds something it never should (\"$never\")"
    exit 1
  fi
done
echo "e2e: the log holds nothing it shouldn't ($(wc -l <"$work/overwatch.log") lines checked)"
