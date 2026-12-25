# Developing Overwatch
- [Layout](#layout)
- [Tasks](#tasks)
- [Rules](#rules)
- [Releasing](#releasing)
- [Dependencies](#dependencies)

## Layout
```
cmd/overwatch/         the entry point: wiring only -> internal/cli
cmd/build/           the asset build: Tailwind's CSS and esbuild's JavaScript, fingerprinted into web/static/dist
cmd/vendorjs/        makes the map's vendored libraries from their npm packages (task vendor:map)
internal/
  cli/               the commands: serve, check, healthcheck, version
  board/             what the pages show: every project's versions, docs parsed and rendered, summaries - rebuilt when stale
  config/            settings from environment variables, checked at start-up
  docs/              the parsers: README, specification, acceptance tests, roadmap and decision records
  hosts/             the Host allow-list that stops DNS rebinding
  repoconfig/        overwatch.yaml: checked against the schema, then the rules a schema can't express
  repos/             finding checkouts, worktrees, projects and docs; the reader that never leaves a checkout
  selfcheck/         overwatch check's view of the setup: repos, mounts, file events, sync targets
  http/              the server: routes, the Host guard, the security headers and CSP, the image route, metrics, logging
  render/            a doc to safe HTML: goldmark, links and pictures rewritten, then bluemonday's allow-list
  boardsync/         board sync: the board a project's docs make, the client and the service that keeps it in step. Its tests have a small receiver, put through examples/board-sync
  version/           the release and commit stamped in at build time
web/
  templates/         the pages (html/template): layout.html, _partials shared by pages, then one file per page
  tailwind.css       the styles' source - colours are variables, so the dark theme only redefines them
  ts/                the page script and the map's (TypeScript, bundled by esbuild), with the libraries they use in vendor/
  static/            fonts and dist/ - the built CSS and JavaScript (git-ignored), all embedded
scripts/             the docs check
schema/              the JSON Schemas: the config's (embedded for overwatch check, published for editors) and board-sync's
tools/               go.mod of its own that pins govulncheck
e2e/                 the Playwright tests (scripts/e2e.sh runs them against the example repo)
examples/            a made-up repo with six projects and a worktree's changes; make-repo.sh makes it a git repo. board-sync/ has requests to test a receiver with
.goreleaser.yaml     the release: tarballs, Linux packages, checksums
.github/workflows/   CI and Image (every push and pull request), Vulnerabilities (daily too), Release and Image (on a v* tag)
Dockerfile           the container image
```

## Tasks
Needs [mise](https://mise.jdx.dev), which installs Go, Task, golangci-lint, gitleaks and GoReleaser at the versions in [mise.toml](mise.toml) (`mise install`), plus Python 3 for the docs check.

```bash
task check     # everything CI runs - before pushing
task test      # the tests, with the race detector
task lint      # formatting, go vet, golangci-lint and a tidy go.mod
task docs      # links between the docs; every picture has a light and a dark file
task vuln      # govulncheck, pinned in tools/go.mod
task secrets   # gitleaks over every commit
task assets    # the CSS and JavaScript into web/static/dist (task run and task build do it first)
task build     # bin/overwatch
task e2e       # the browser tests against the example repo (needs Node and: cd e2e && npx playwright install chromium)
task screenshots  # retake the README's screenshots and its animated map from the example repo
task release:snapshot   # the release files in dist/, without publishing
task run       # serve this checkout on http://127.0.0.1:8080
```

## Rules
- write the test first and name the acceptance criterion it covers where there is one (`// UAT 1.4`)
- the live browser tests in `e2e/tests/live.spec.js` run an Overwatch of their own, edit its example repo and stop and start it. A save must show in an open page within 1,000 ms; on a busy machine `LIVE_WITHIN=5000` allows longer
- the parsers' tests use made-up docs in `internal/docs/testdata`. To check them against a real repo's docs, run `OVERWATCH_FIXTURES=/path/to/repo go test -run TestFixtures -v ./internal/docs` - every row with a tick mark must be parsed or reported and problems in the docs themselves are logged
- the tests use a stand-in build (`testWeb` in `internal/http`), so `go test ./...` needs neither `task assets` nor its download - `task check` runs the real build as well
- the Tailwind CLI is pinned in `cmd/build` with a checksum for each platform; to update it, change the version and copy the new lines from that release's `sha256sums.txt`
- every inline script in a template is allowed by its hash, which the server works out at start-up; an inline script must be static text, so pass values through `data-` attributes
- nothing personal in logs: the route, the method and the status, never a query string, a doc's contents, a path from your repos or a client's address
- settings are environment variables, checked at start-up; a bad one stops the start and names the variable
- results go to standard output, messages to standard error
- Overwatch never writes to a repo and never opens a file outside the configured doc patterns
- test data and examples are made up - `/home/you/src/example`, invented project names. Never commit a real path, hostname, token or config

## Releasing
1. rename `[Unreleased]` in the changelog to the version, such as `## [0.1.0] - 2027-01-31`, then start a new `[Unreleased]` above it
2. merge, then tag `v0.1.0` and push the tag. Two workflows run:
   - **Release** runs `task check`, then GoReleaser: tarballs for Linux and macOS (amd64, arm64), `.deb`, `.rpm` and `.apk` packages and `checksums.txt`, with that changelog section as the notes. The checksums are attested, so the downloads can be checked
   - **Image** builds `ghcr.io/adegoodyer/overwatch` for amd64 and arm64, tagged `0.1.0`, `0.1` and `latest`, signed with cosign and attested
3. check a download: `gh attestation verify <file> -R adegoodyer/overwatch`; check the image: `gh attestation verify oci://ghcr.io/adegoodyer/overwatch:0.1.0 -R adegoodyer/overwatch`

`task release:snapshot` builds the same files into `dist/` without publishing anything and CI runs it on every push, so a broken release config shows before a tag does. A pull request or a push to `master` builds the image too, without pushing it.

## Dependencies
- [renovate.json](renovate.json) covers Go modules, `tools/go.mod`, `mise.toml`, the Dockerfile's base images and the GitHub Actions
- updates merge once CI passes, 3 days after the upstream release. Majors are merged by hand
- the scripts in [web/ts/vendor](web/ts/vendor/README.md) are upgraded by hand, as its README says
- GitHub Actions are pinned to a commit, not a tag
