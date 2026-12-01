# Stage 6: only what changed (2026-12-01)

Plan phase 7, "Faster sync".

## What is in

| Plan item | Where |
|---|---|
| "Only what changed" feed in the SDK | Pocket Core `sdk/changes.go` and `docs/changes.md` (commits bb67c83, 73c67ab). `GET /api/v1/pocket/changes?since=<cursor>` under the same link scope as the export (`move:export`), as the person the link acts for, records in the export's own shape. SQLite triggers write every insert, update and delete of the listed tables into a journal (`pocket_changes`) in the same transaction, so no code path is missed. A child table journals its parent (an invoice line is a change of the invoice); a `Rows` source fans one row out to many records (a calendar renamed or deleted names all its events; its delete trigger runs before a cascade); `Columns` limits an update trigger to the columns that change the exported element. `full=1` lists every record (a complete inventory). Pages of 5,000 journal rows. |
| Including deletions | The feed reads the journal, asks the app for those records as they are now, and lists the ones it no longer returns as deletions: a delete, a cascade, a soft delete, a record moved to another person (the old owner gets a deletion). |
| A cursor that can be vouched for | A cursor names the journal's identity, the last row seen and that row's time. Missing, from another database, older than the journal keeps (35 days, pruned on reads and at every start), ahead of the journal, or naming a row that is now another change (the app's database restored from a backup): `"reset": true` and the head cursor; the reader lists everything. |
| Migrations | `DropChangeTriggers` before an app's pending migrations (a table rebuild fails while another table's trigger names it), `Install` after, at every start. |
| Built for the connected apps | Garage (vehicles, records, fill-ups), Money (categories, transactions), Time (projects, entries), Invoicing (clients, invoices with items, payments, time entries), Calendar (events, as their VEVENTs), Places (places, visits), Weather (places, diary days). Each app's `Load` is built from the code its export uses, and each app has a contract test: the full listing equals the export, element by element. |
| Insights reads it | `internal/intake/feed.go`, `internal/server/feed.go`. Insights keeps a **mirror** of each app's records next to its snapshots (`lake/<person>/<app>/feed-mirror.json.gz`), cut down to the fields the adapter keeps (nothing else is written to disk). A pull asks for what changed since the mirror's cursor (following pages), merges upserts and deletions into a copy, builds a document in the export's shape from it and runs **the same adapter** over it. So the batch is the one a full export gives, and everything after intake is unchanged: the inspection of what crossed the link (each feed record is inspected under its export path), the checks, the grant check, atomic publish, tombstones for what is gone, compaction. The mirror and cursor are kept only once the snapshot is published; a pull that fails leaves them as they were. |
| A full listing when needed | With no mirror, after a restore (the gate pulls everything), while a source is hidden, when the app answers `reset`, and at least every `FEED_FULL_DAYS` (7). |
| Fallback | An app without a feed (404), or a feed that fails, is read through its export as before (what crossed the link before the failure still counts for the inspection). `CHANGE_FEED=false` always reads the export. |
| Revocation | The mirror lives in the app's lake folder, so switching a link off deletes it with everything else; it is written under the same file lock and epoch check as a publish, so a pull in flight cannot leave one behind. |
| What each export costs | Every pull records how it read the app (`mode`: export, full, changes; migration `0006`). The cost table measures the reads of everything (export or full listing) and shows the nightly "only what changed" read beside it. |

## Checked

- **Same batch.** `TestFeedMatchesExport`: for each of the seven apps, the contract fixture read as an export and the same records listed through the feed (mirror → document → adapter) give identical batches, also after the mirror is cut down to the kept fields, saved and loaded again. The mirror holds none of the fields the adapter skips (notes, receipts, addresses, alarms, descriptions…) and is smaller than the export.
- **Merging.** `TestFeedChangesMerge`, `TestFeedGarageVehicleGone`, `TestReadFeedInspects` (a body in a change is flagged; a cut-off answer and the size cap are refused).
- **Pulls.** `TestFeedPulls`: first pull full, then only what changed (an update, a deletion tombstoned, an insert), smaller over the link, and the same snapshot as the export. `TestFeedPages`, `TestFeedFullListings` (reset, the weekly listing, the gate, a failing feed falls back to the export and keeps the mirror), `TestFeedRevokeAndFailure` (forbidden content is not published and does not move the cursor; the mirror is deleted when the link goes off). Every earlier test runs with the feed switched on.
- **SDK.** `sdk/changes_test.go`: the flow with updates, child rows, soft deletes, cascades, another person's changes and an owner move; pages; resets after garbage, another database, a restored database (a cursor ahead, a seq reused) and pruning; re-installing after a table rebuild; a table-rebuild migration with `DropChangeTriggers`; fan-out and `Columns`; the link scope.
- **Apps.** Each app's own tests: the full listing equals its export; an update, insert, delete, a parent deleted or renamed, another person's change not listed; `move:export` reaches the route and other scopes do not.

## Settings

`CHANGE_FEED` (true), `FEED_FULL_DAYS` (7). See [configuration.md](configuration.md).
