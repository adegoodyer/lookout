# Specification

## Decisions
| Topic | Decision | Why |
| ----- | -------- | --- |
| Level | **server** - Postgres | [0001](adr/0001-server.md) |
| Sign-in | GitHub and Google, replacing Authentik | [0003](adr/0003-github-sign-in.md), superseding [0002](adr/0002-authentik.md) |
| Look | the house style | the factory default |

## Open Questions
| # | Question | Answer |
| - | -------- | ------ |
| 1 | ~~Which branch syncs?~~ | closed 2026-12-23: the default branch |
| 2 | Keep the map separate? | closed 2026-12-23: yes |
| 3 | Publish on 8686? | |
| 4 | ~~Move secrets into Vault?~~ Decided: Vault | |
