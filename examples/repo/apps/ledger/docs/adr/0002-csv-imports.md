# 0002 - Imports from bank CSV files

- Status: proposed

## Context
Typing every transaction is the reason the last spreadsheet stopped being used.

## Decision
Import the CSV each bank exports, with a small parser per bank.

## Considered
- An open-banking service - an account with a third party for a household tool.

## Consequences
A bank that changes its format breaks its import until the parser changes.
