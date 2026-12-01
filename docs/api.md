# API

Everything is under `/api/v1`, per person: send a session cookie or `Authorization: Bearer pis_…` (Settings → API & shortcuts). Insights only reads other apps; nothing here changes them.

| Method | Path | What |
|---|---|---|
| GET | `/home` | Linked apps, the car-cost summary of the last 12 months, the latest notices |
| GET | `/sources` | Each linked app: Core link state (asked now), shown snapshot, last pull, inspection verdict |
| POST | `/sources/{app}/pull` | Pull one app now (background; 409 when the link is off) |
| GET | `/sources/{app}/inspection` | What crossed the link on the last pull: every field path, kept or dropped, and flags |
| GET | `/pulls?app=&limit=` | Pull history |
| GET | `/coverage?days=91&to=` | Records per app per day; each day `records`, `zero` (complete, nothing), `stale` (after the last complete pull) or `hidden` |
| GET | `/views/car-costs?from=&to=` | The car-cost view (below) |
| PUT | `/views/car-costs/review` | `{"pair":"garage:record:12|money:tx:346","outcome":"same"|"separate"|""}` |
| GET | `/queue` | Possible duplicates waiting, and those reviewed (all dates): car costs at the top level, work sessions under `work` |
| GET | `/views/projects?from=&to=` | Project economics (below) |
| PUT | `/views/projects/review` | `{"pair":"invoicing:time:7|time:entry:12","outcome":"same"|"separate"|""}` |
| PUT | `/views/projects/clients` | `{"project_id":1,"client_id":3}`: which Invoicing client a Pocket Time project is for (`0` = not client work, `-1` = undo) |
| GET | `/timeline?from=&to=&app=&q=` | Every linked app's records in time order, grouped by day; records that share an id are one item with `with` |
| GET | `/readiness` | Each analysis: `ready`, `thin` (shown, with notes) or `not_ready` (not shown; `missing` says why), and every need it checked |
| GET | `/measures` | The counting rule of every measure and what each analysis needs |
| GET | `/models?rebuild=1` | The current run of the built-in models: every source table and step, rows, checks, privacy tier |
| GET/PUT | `/privacy` | Each app's tier (`{"app":"time","tier":"C"}`; `""` = default), the tier of each view, the never-pulled list |
| GET | `/storage?app=&limit=` | Space used per app against the cap, kept snapshots, retention, recent change lists |
| GET | `/notices`, POST `/notices/read` | Notices |
| GET | `/export.json` | Your reviews, Time project → client choices, tiers and car categories |
| GET/PUT | `/settings` | `nightly_pull`, `car_categories` (Money category ids; empty = by name), `notify_url`, … |

## The car-cost view

```json
{ "available": true,
  "sources": [{ "app": "money", "as_of": "…", "stale": false, "state": "complete" }],
  "view": { "currency": "EUR", "confirmed": 8000, "unresolved": 8000, "left_out": 0,
    "lines":   [{ "key": "garage:record:12", "amount": 8000, "url": "https://garage…/vehicles/1/service",
                  "with": [{ "key": "money:tx:345", "url": "https://money…/transactions/345", "note": "same cost in Money (they share an id), counted once" }] }],
    "pending": [{ "key": "garage:record:12|money:tx:346", "amount": 8000, "garage": {…}, "money": {…}, "outcome": "" }],
    "decided": [], "excluded": [], "months": [], "by_vehicle": [], "by_kind": [], "parts": {…} } }
```

Amounts are minor units. `available: false` with `blocked` when either app is switched off, hidden by the restore gate, or Core does not answer.

## Project economics

```json
{ "available": true, "tier": "A",
  "readiness": { "state": "thin", "items": [{ "ok": false, "need": false, "text": "1 possible duplicate waiting for review; …" }] },
  "rules": [{ "id": "invoiced", "grain": "One invoice, its whole amount before tax …", "date": "…", "currency": "…", "joins": "…" }],
  "view": { "currency": "EUR", "minutes": 345, "unresolved_minutes": 45, "billed_minutes": 210, "unbilled_minutes": 135,
    "invoiced": 42000, "gross": 48000, "paid": 36000, "outstanding": 12000, "rate": 8571, "rate_minutes": 210, "left_out": 2,
    "clients":  [{ "name": "Harbor & Co", "minutes": 345, "invoiced": 30000, "rate": 8571, "projects": [{ "name": "Harbor app", "minutes": 345 }] }],
    "invoices": [{ "number": "INV-100", "net": 30000, "sessions": 3, "minutes": 210, "rate": 8571, "url": "https://invoicing…/invoices/100" }],
    "lines":    [{ "key": "invoicing:time:5", "minutes": 60, "with": [{ "key": "time:entry:10", "url": "https://time…/entries?week=2026-11-03" }] }],
    "pending":  [{ "key": "invoicing:time:7|time:entry:12", "minutes": 45, "time": {…}, "invoicing": {…}, "outcome": "" }],
    "decided": [], "excluded": [{ "note": "still running" }], "excluded_invoices": [{ "number": "INV-102", "note": "a draft, not sent yet" }],
    "projects": [{ "name": "Harbor app", "chosen": "", "suggested": "client:1", "suggested_why": "its time was sent there from Pocket Time" }] } }
```

Minutes are whole minutes; money is minor units of Invoicing's base currency. `available: false` (with `readiness.missing`) when Invoicing is not readable or a model check failed.
