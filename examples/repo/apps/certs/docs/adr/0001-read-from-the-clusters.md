# 0001 - Read from the clusters, not typed in

- Status: accepted (2026-02-20)

## Context
A list kept by hand missed the certificate that expired.

## Decision
Read every certificate from the clusters once an hour.

## Considered
- A spreadsheet - nobody updates it after a renewal.

## Consequences
A certificate outside the clusters isn't on the list.
