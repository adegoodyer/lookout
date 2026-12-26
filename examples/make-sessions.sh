#!/usr/bin/env bash
# make-sessions.sh <example repo> <dir> - made-up Claude Code sessions at work in the example repo, as the hook writes
# them (docs/sessions.md). Point OVERWATCH_SESSIONS_DIR at <dir>.
set -euo pipefail
repo=$(cd "${1:?usage: make-sessions.sh <example repo> <dir>}" && pwd)
dir=${2:?usage: make-sessions.sh <example repo> <dir>}
mkdir -p "$dir"
python3 - "$repo" "$dir" <<'PY'
import json, sys, time
repo, out = sys.argv[1:]
for sid, name, state, ago, path, more, trail in [
    ("a", "Second provider format", "idle", 42, ".worktrees/feature-search/apps/ledger/docs/03-roadmap.md", {"last": "Which columns should I keep?", "asks": True}, [("busy", 130), ("waiting", 96), ("busy", 88), ("waiting", 42)]),
    ("b", "Stuck rollouts", "waiting", 6, "apps/rollouts", {"for": "permission"}, [("busy", 200), ("idle", 150), ("busy", 95), ("waiting", 6)]),
    ("c", "On-call panel", "busy", 11, "apps/wallboard/README.md", {}, [("busy", 55), ("waiting", 19), ("busy", 11)]),
]:
    at = lambda minutes: time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() - minutes * 60))
    with open(f"{out}/{sid}.json", "w", encoding="utf-8") as f:
        json.dump({"id": sid, "name": name, "state": state, "since": at(ago), "trail": [[what, at(m)] for what, m in trail], "path": f"{repo}/{path}", "window": "VS Code: example", "link": "vscode://file/home/you/src/example/", **more}, f)
PY
