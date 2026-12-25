# Security policy

## Supported versions
- nothing is released yet; once it is, only the latest release gets security fixes

## Reporting a vulnerability
- report it privately through [GitHub security advisories](https://github.com/adegoodyer/overwatch/security/advisories/new), not as a public issue
- include the version (`overwatch version`), how you run it and steps to reproduce
- leave out your own paths, repo names, tokens and anything else about real systems - made-up names (`/home/you/src/example`) are fine
- expect a reply within 7 days

Problems in the design count too.

## In scope
- a web page you visit reading or changing Overwatch through your browser: DNS rebinding, a cross-site request or anything that gets round the host check
- a doc in a repo that makes a page run script, load something from another origin or get round the Content Security Policy
- reading or serving a file outside the configured doc patterns, outside a repo, through a symlink or a file on the built-in never-read list (such as `.env` or a key)
- Overwatch writing to a repo or a board-sync request sent anywhere the config doesn't name
- tokens, doc contents or search text reaching the logs or metrics
- getting past the access token or making a signed-in browser submit a form Overwatch didn't serve

## Out of scope
- what your own docs say or what a board-sync receiver does with the data you choose to send it
- vulnerabilities in the receiving app or in a reverse proxy in front of overwatch: report those to whoever makes them
- running Overwatch on a network you don't trust without TLS in front of it, which the docs advise against
