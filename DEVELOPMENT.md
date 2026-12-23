# Developing lookout
- [Layout](#layout)
- [Tasks](#tasks)
- [Rules](#rules)
- [Dependencies](#dependencies)

## Layout
```
cmd/lookout/         the entry point: wiring only -> internal/cli
internal/
  cli/               the commands: serve, check, healthcheck, version
  config/            settings from environment variables, checked at start-up
  hosts/             the Host allow-list that stops DNS rebinding
  http/              the server: routes, the Host guard, the security headers and CSP, metrics, logging
  version/           the release and commit stamped in at build time
web/
  templates/         the pages (html/template): layout.html, then one file per page
  static/            the stylesheet, embedded in the binary
scripts/             the docs check
tools/               go.mod of its own that pins govulncheck
.github/workflows/   CI (every push and pull request) and Vulnerabilities (daily too)
Dockerfile           the container image
```

## Tasks
Needs [mise](https://mise.jdx.dev), which installs Go, Task, golangci-lint and gitleaks at the versions in [mise.toml](mise.toml) (`mise install`), plus Python 3 for the docs check.

```bash
task check     # everything CI runs - before pushing
task test      # the tests, with the race detector
task lint      # formatting, go vet, golangci-lint and a tidy go.mod
task docs      # links between the docs; every picture has a light and a dark file
task vuln      # govulncheck, pinned in tools/go.mod
task secrets   # gitleaks over every commit
task build     # bin/lookout
task run       # serve this checkout on http://127.0.0.1:8080
```

## Rules
- write the test first and name the acceptance criterion it covers where there is one (`// UAT 1.4`)
- every inline script in a template is allowed by its hash, which the server works out at start-up; an inline script must be static text, so pass values through `data-` attributes
- nothing personal in logs: the route, the method and the status, never a query string, a doc's contents, a path from your repos or a client's address
- settings are environment variables, checked at start-up; a bad one stops the start and names the variable
- results go to standard output, messages to standard error
- lookout never writes to a repo and never opens a file outside the configured doc patterns
- test data and examples are made up - `/home/you/src/example`, invented project names. Never commit a real path, hostname, token or config

## Dependencies
- [renovate.json](renovate.json) covers Go modules, `tools/go.mod`, `mise.toml`, the Dockerfile's base images and the GitHub Actions
- updates merge once CI passes, 3 days after the upstream release. Majors are merged by hand
- GitHub Actions are pinned to a commit, not a tag
