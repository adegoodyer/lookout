# 0002 - Imports from billing CSV files

- Status: proposed

## Context
Typing in every charge is the reason the last spreadsheet stopped being used.

## Decision
Import the CSV each provider exports, with a small parser per provider.

## Considered
- Each provider's billing API - another set of credentials to keep for every account.

## Consequences
A provider that changes its format breaks its import until the parser changes.
