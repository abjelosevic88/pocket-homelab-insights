# Stage 2: models and project economics (2026-12-01)

## What is in

| Plan item | Where |
|---|---|
| Built-in models and checks | `internal/model`: SQL steps in DuckDB, in order (`links_car`, `links_work`, `links`, `clients`, `projects`, `work_sessions`, `invoices_base`, `timeline`, `days`), checks after every step and on every clean table (unique ids, dates, YYYY-MM-DD, whole minor units, one row per invoice, one-to-one links, no negative durations). A failed check stops that step and every step reading it, sends a notice once, and the views that need it say what is missing. Runs are cached by a fingerprint of their inputs (snapshot ids, tombstones, corrections, model version) and rebuilt after every publish; only the newest run is kept. Settings → Models & checks. |
| Counting rules | `internal/measure`: car cost, hours worked, invoiced, paid, effective rate; each declares grain, date, currency, trace, joins and what confirmed / to review / left out mean. `GET /measures`; "How this is counted" on each view. |
| Durable state in SQLite | migration `0002_models.sql`: `app_tiers`, `project_clients` (the person's corrections), `model_runs`, `changes` (compact per-pull change lists). Reviews of work sessions use the existing `decisions` table. |
| Retention, compaction, disk cap | `RETAIN_DAILY_DAYS` (30), `RETAIN_MONTHS` (24), `CHANGE_LIST_DAYS` (400), `DISK_CAP_BYTES` (1 GB per person: notice at 80 %, thin old snapshots past it, then refuse the pull). Compaction now rewrites every record table of a snapshot; derived results are dropped at once when records are deleted. Settings → Storage & history. |
| Table-level tiers | `internal/tier`, `model.Tier`: each app A / B / C (person's choice, default per the plan), every table and view the strictest tier of what it reads along the graph. Vault and Wallet are never pulled and have no adapter (tested). Settings → Privacy; a tier badge on every view. |
| Time + Invoicing adapters | `internal/intake/adapters_work.go`: Pocket Time (`projects`, `entries`; notes and tags dropped, collected mirrors skipped) and Pocket Invoicing (`clients` name and currency only, `invoices` in minor units, `lines`, `payments`, `time`; addresses, e-mails, notes, templates and attachments walked past). Money with more than two decimals is refused. Contract fixtures from both apps' demo data; both exports inspect clean. |
| Shared-id links and the timeline | `links_*` steps: Garage ↔ Money (`booked_as`), Time ↔ Invoicing (`sent_to`: Time's `remote_id`, Invoicing's `external_id "time:<entry>"`), session → invoice (`billed_on`), payment → invoice (`pays`). `/timeline` shows linked records as one item with both originals. |
| Readiness check | `measure.Evaluate`: apps linked and readable, checks passed, enough rows, history length, freshness, pending reviews. `not_ready` hides the numbers and says what is missing; `thin` shows them with notes. On the Overview and every view. |

## Project economics, reconciled by hand

**Fixture** (`internal/server/projects_test.go`, the same documents as the model tests), worked out on paper:

| | By hand | Insights |
|---|---|---|
| Hours confirmed | Invoicing 60 (also in Time) + 120 + 30 + 45, Time-only 90 = **345 min** | 345 |
| To review | Time entry 12 and Invoicing entry 7: same day, 45 min, no shared id = **45 min** | 45 |
| Left out | running timer, draft INV-102 = **2** | 2 |
| Not client work | Guitar, 30 min | 30 |
| Invoiced before tax | INV-100 €300 + INV-101 £100 × 1.2 = **€420** (draft out) | 42000 |
| With tax / paid / open | €480 / €360 / €120 | 48000 / 36000 / 12000 |
| Effective rate | INV-100: €300 over its three sessions (60 + 120 + 30 = 210 min) = **€85.71/h**: the invoice counted once, not three times | 8571 |
| Reviewed "same" / "separate" | 345 / 390 min | 345 / 390 |

**Demo data** (`DEMO_DATA=true`, six months, 3 clients, 20 invoices, 131 Invoicing and 157 Time entries): recomputed from the raw invented exports with separate code (Python, not Insights), all dates:

| | Independent | Insights |
|---|---|---|
| Invoiced / gross / paid / open (minor units) | 2891925 / 3343950 / 2798100 / 545850 | same |
| Minutes confirmed / to review / possible duplicates | 17355 / 915 / 11 | same |
| Effective rate over billed minutes | 8144 over 16650 | same |

The invented rates come back exactly: Harbor & Co €85/h, Northwind Traders €70/h; the fixed-fee GBP retainer has no sessions and stays out of the rate.

**Real data** (the owner's own Invoicing and Time, first pull 2026-12-01, Insights 0.2.0): Insights' figures were checked against Pocket Invoicing's own invoice list (read through Pocket, not through Insights) and recomputed with separate code. The amounts stay out of this repository. Invoices counted, invoiced, paid and open, in total and for each of the two clients, matched to the cent across all invoices. That covers foreign-currency invoices converted with each invoice's own historical rate, a fixed discount, and one invoice sent but not yet paid. Neither app held work sessions for this person (billing is by the day or a flat amount), so hours and the rate are empty there. Since 0.2.1 that is a readiness note, not a hidden view: invoiced and paid are complete without sessions. Session counting is reconciled on the fixture and the demo above.
