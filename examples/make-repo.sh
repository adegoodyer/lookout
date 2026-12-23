#!/usr/bin/env bash
# make-repo.sh <dir> - turn examples/repo into a real git repo at <dir>, with a linked worktree (.worktrees/feature-search)
# holding examples/worktree/feature-search's changes, and write <dir>/lookout.yaml for it. lookout reads git repos,
# and the example in this repository is only a folder, so the e2e tests, the screenshots and anyone trying lookout
# start here:
#
#   examples/make-repo.sh /tmp/lookout-example
#   LOOKOUT_CONFIG=/tmp/lookout-example/lookout.yaml go run ./cmd/lookout serve
set -euo pipefail
dest=${1:?usage: make-repo.sh <dir>}
here=$(cd "$(dirname "$0")" && pwd)
[ ! -e "$dest" ] || [ -z "$(ls -A "$dest")" ] || { echo "make-repo.sh: $dest isn't empty" >&2; exit 1; }
mkdir -p "$dest"
dest=$(cd "$dest" && pwd)
cp -R "$here/repo/." "$dest/"
git() { command git -C "$dest" -c user.name=example -c user.email=example@example.com -c init.defaultBranch=master "$@"; }
git init -q
git add .
git commit -q -m "The example repo"
git worktree add -q -b feature/search .worktrees/feature-search
cp -R "$here/worktree/feature-search/." "$dest/.worktrees/feature-search/"
cat > "$dest/lookout.yaml" <<YAML
# lookout's config for the example repo, written by examples/make-repo.sh
repos:
  - name: example
    path: $dest
    default_branch: master
    worktrees: .worktrees/*
    projects: apps/*
    links:
      file: https://example.com/you/example/blob/master/{path}#L{line}
footer: "An example lookout"
YAML
echo "example repo: $dest (config: $dest/lookout.yaml)"
