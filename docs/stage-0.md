# Stage 0 and stage 1: what was checked (2026-11-30)

## Build

- A cgo, glibc, amd64-only image (`golang:1.26-trixie` → `debian:trixie-slim`) with DuckDB v2.0.1 (`github.com/duckdb/duckdb-go/v2`) builds and runs. CI builds it and runs it on every push (`.github/workflows/ci.yml`, job `docker`); the release ships `linux/amd64` only.
- DuckDB runs in memory with `allowed_directories` set to the lake folder, `enable_external_access=false`, no extension install or load, a memory and thread limit, and `lock_configuration=true`. Reading a file outside the lake fails, and so does switching the settings back.

## What crosses the link: Garage and Money

Both apps were run with their own demo data (no person's data) and their `KindPocket` exports were streamed through the adapters and the inspector (`pocket-insights inspect`). Those exports are kept as contract fixtures in `internal/intake/testdata/`.

| | Pocket Garage `GET /api/v1/export.json` | Pocket Money `GET /api/v1/export/money.json` |
|---|---|---|
| Verdict | clean | clean |
| Longest string | 67 bytes (a vehicle note) | 30 bytes |
| File contents | none: documents are not exported (only a count), vehicle photos only as `has_image` | none: attachments are metadata only (`name`, `mime`, `size`; the path is never serialised) and the list export does not include them |
| Kept | 28 field paths: costs, dates, vehicle name and currency, `money_tx_id` | 22 field paths: transactions (no notes), categories, home currency |
| Dropped at intake | notes, parts, vendor, odometer, reminders, plans, location days, … | notes, receipts and their items, rules, budgets, goals, accounts, … |

From reading the apps' export code: neither export carries file blobs, so **no source-filtered route is needed for Garage or Money before stage 1**. The plan's open question (should they move to such a route anyway for production) stays open.

## Gaps in the apps' exports (handled in Insights for now)

- **No completeness flag and no date range.** Insights treats an export as complete only when it gets HTTP 200, parses to the end with nothing after it, and stays under the size cap. It works out the date range itself. Better: each export states `complete` and `date_min`/`date_max`.
- **No `schema_version`.** An export without one is read as contract 1; any other number is refused with a notice. Better: Garage and Money add `"schema_version": 1` to their export and a contract test in their own CI.
- **Money builds its whole export in memory** on the sender's side (receipts included). That is fine at today's sizes; measure it in stage 3 ("export cost").

## Unattended, per person, stops at once

- Every pull asks Core for a fresh `pcx_` token as the person (`ActAs`, by email, no session needed), so the nightly pulls run without the person.
- Every read asks Core whether the link is on (`LinkStatus`). Off means the data is hidden at once and deleted, and a pull under way is not published (`TestCarCostAcceptance` step 6, `TestRevokedDuringPull`).
- **Not yet done against the live box**: the same checks through the real Core with real links. That needs Insights deployed and the two links switched on (see the README).

## Stage 1 acceptance test (plan 9.0)

All seven steps are automated against a fake Core and fake Garage and Money that serve exports in the real shapes:

1. €80 linked by a shared id → €80 confirmed, counted once (`TestCarCostAcceptance`)
2. an unlinked €80 the same day → €80 to review beside the total
3. reviewed as the same → €80; reviewed as separate → €160 (and it survives a rebuild)
4. both originals open from the view
5. a failed Money pull with a valid grant → the previous total, with its date
6. the Money link off → the view hidden at once, Money's snapshots deleted, a notice
7. a restore from before a deletion → the deleted record stays deleted (`TestRestoreBeforeDeletion`, plus `TestRestoreGateRevokedLink` and `TestRestoreByHeartbeatGap`)
