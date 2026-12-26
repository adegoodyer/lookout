# Specification

## Purpose
Track what each cloud account costs, month by month.

## Architecture
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/architecture-dark.svg">
  <img alt="The browser talks to the ledger server, which keeps its data in Postgres" src="diagrams/architecture-light.svg">
</picture>

## Decisions
| Topic | Decision | Why |
| ----- | -------- | --- |
| Level | **server** - Postgres | [0001](adr/0001-server-with-postgres.md) |
| Imports | billing CSV files, one format per provider | [0002](adr/0002-csv-imports.md) |
| Look | the house style | the default |

## Open Questions
| # | Question | Answer |
| - | -------- | ------ |
| 1 | ~~Which providers first?~~ | closed: the two we use |
| 2 | Keep invoices as PDFs? | |
