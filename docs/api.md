# API

Everything is under `/api/v1`, per person: send a session cookie or `Authorization: Bearer pis_…` (Settings → API & shortcuts). Insights only reads other apps; nothing here changes them.

| Method | Path | What |
|---|---|---|
| GET | `/home` | Linked apps, the car-cost summary of the last 12 months, the latest notices |
| GET | `/sources` | Each linked app: Core link state (asked now), shown snapshot, last pull, inspection verdict |
| POST | `/sources/{app}/pull` | Pull one app now (background; 409 when the link is off) |
| GET | `/sources/{app}/inspection` | What crossed the link on the last pull: every field path, kept or dropped, and flags |
| GET | `/pulls?app=&limit=` | Pull history; `mode` says how each pull read the app: `export`, `full` (the change feed listing everything) or `changes` (only what changed) |
| GET | `/coverage?days=91&to=` | Records per app per day; each day `records`, `zero` (complete, nothing), `stale` (after the last complete pull) or `hidden` |
| GET | `/views/car-costs?from=&to=` | The car-cost view (below) |
| PUT | `/views/car-costs/review` | `{"pair":"garage:record:12|money:tx:346","outcome":"same"|"separate"|""}` |
| GET | `/queue` | Possible duplicates waiting, and those reviewed (all dates): car costs at the top level, work sessions under `work` |
| GET | `/views/projects?from=&to=` | Project economics (below) |
| PUT | `/views/projects/review` | `{"pair":"invoicing:time:7|time:entry:12","outcome":"same"|"separate"|""}` |
| PUT | `/views/projects/clients` | `{"project_id":1,"client_id":3}`: which Invoicing client a Pocket Time project is for (`0` = not client work, `-1` = undo) |
| GET | `/views/cash-flow` | The cash-flow forecast (below) |
| GET | `/views/spending?from=&to=` | Unusual spending (below) |
| PUT | `/views/spending/review` | `{"pair":"money:tx:12|money:tx:13","outcome":"same"|"separate"|""}`: a Money transaction typed twice (also settles the car-cost review when the first was booked by Garage) |
| GET | `/views` | Every ready-made view: one per app (`apps`) and the ones across apps (`combined`, with readiness) |
| GET | `/views/app/{app}?from=&to=` | One app's view: `parts` (confirmed, unresolved, left out), `months`, `groups`, `stats`, `records`, `unresolved`, `left_out` |
| GET | `/export-cost` | Each linked app's export cost from its pulls (bytes, records, `wait_ms` until the app answers, `read_ms`, `heap_bytes`, `stored_bytes`, a `verdict`), measured on the reads of everything; `mode` of the latest pull and the nightly `change_bytes` for apps with the change feed; admins add `?all=1` for every person |
| GET/POST | `/demo` | `{"on":true}` gives you the invented demo person (only with no real data); `{"on":false}` deletes it |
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

## Cash flow

```json
{ "available": true, "tier": "A",
  "view": { "currency": "EUR",
    "forecast": { "available": true, "made_on": "2026-12-01", "window": ["2026-06", "…", "2026-11"],
      "categories": [{ "kind": "expense", "category": "Groceries", "window": [25476, 53521, 37329, 38786, 46229, 69106], "median": 42508 }],
      "months": [{ "month": "2026-12", "income": 320000, "expense": 178340, "net": 141660, "yearly": [],
                   "last_month": { "net": 104131 }, "last_year": { "net": 136804 }, "actual": null, "partial": true }] },
    "backtest": { "available": false, "why": "Backtesting is not available yet. …", "first_on": "2027-02-01", "rows": [], "scores": [] },
    "history": [{ "month": "2026-11", "income": 320000, "expense": 215869, "net": 104131, "unresolved": 0, "left_out": 0 }],
    "pending": [], "decided": [], "left_out": [], "transfers": 26 } }
```

A backtest row is `{month, snapshot, snapshot_at, forecast, actual, last_month, last_year, err_forecast, err_last_month, err_last_year}`; `scores` give each method's mean absolute error on money in minus money out.

## Unusual spending

```json
{ "available": true, "currency": "EUR",
  "view": { "spent": 2492000, "count": 341, "unresolved": 12730, "floor": 11153,
    "items": [{ "key": "money:tx:1874", "date": "2026-11-18", "title": "Dveri", "amount": 18500, "rule": "category",
                "median": 2860, "spread": 786, "threshold": 6004, "history": 66, "why": "Eating out is usually about 28.60 …",
                "signals": ["Paid at Dveri, Sarajevo (a Places visit with the same id)", "All day: Anniversary", "Weather in Sarajevo: -2–6 °C, 2 mm rain"],
                "url": "https://money…/transactions/1874", "place_url": "https://places…/places/3", "day_url": "https://calendar…/day/2026-11-18" }],
    "months": [{ "month": "2026-11", "category": "Eating out", "total": 37551, "median": 12909, "window": […], "why": "…" }],
    "pending": [], "left_out": [], "context": { "calendar": true, "places": true, "weather": true, "travel": false } } }
```

## Pocket AI

AI connections call through Pocket Core only (`pocket_insights_status`, `pocket_insights_measure`), with Core's one-minute `pcu_mcp_` token; Insights answers only when the person switched AI on and allowed that connection (see [stage-4.md](stage-4.md)). Refusals are `409` with `error` saying why and where to change it.

- `GET /ai/status` (AI token): AI on/off, this connection's consent, each measure with its mode (`details`, `totals`, `unavailable` + why), groups and filters, the months each allowed app covers.
- `GET /ai/measure?measure=&from=&to=&group=&filter=&records=&limit=` (AI token): one measure. `from`/`to` are `YYYY-MM` or `YYYY-MM-DD` (`from` alone = since then; neither = the last 12 finished months). Answer: `mode`, `tier`, `currency`, `result` (`range`, `total` {confirmed, unresolved, left_out}, `groups`, `records` at Tier A, `suppressed` at Tier B), `view_url`, `sources`, `counting_rule`.

For the person (session or API token; an AI token is refused):

- `GET /ai`, `PUT /ai {enabled}`: the switch, consents (with `stale` apps whose tier loosened), waiting connections, measures, the log.
- `POST /ai/consents {client_id, provider, location: outside|server, tiers: A|AB, apps: [...], min_group}`; `DELETE /ai/consents/{client}`; `DELETE /ai/pending/{client}`.
- `GET /ai/view?measure&from&to&group&k`: the approved aggregate view a Tier B answer links to.

## Notebooks

- `GET /notebooks`, `POST /notebooks {title, cells}` (or `{example: true}`), `GET|PUT|DELETE /notebooks/{id}`. A cell is `{id, type: sql|chart|text, source, chart: {cell, kind: bar|line|hbar|scatter, x, y}}`.
- `GET /notebooks/tables`: the tables in the person's notebook database now (`name`, `rows`, `columns`, `layer`, `doc`, `apps`, `tier`), the apps not in it and why, the limits.
- `POST /notebooks/query {sql}`: one SELECT in the person's read-only sandbox. Answer: `columns` [{name, type, numeric}], `rows`, `truncated`, `ms`, `reads` {tables, all}, `tier`, `apps`, `sources`. Refused or failed: `400` with DuckDB's message; no data of one's own yet: `409`.

## Weekly review and the quality loop

- `GET /weekly`: the approval (`output`: schedule, apps with their tier at approval, enabled, next run), the Notes link (`destination.on`, `why`), what it may read app by app (`scope`), what was written (`sends`).
- `PUT /weekly {day, time, apps, enabled}`: approve or approve again (Tier A apps only). `PUT /weekly {enabled}` alone switches it on or off without widening it. `DELETE /weekly` withdraws it.
- `GET /weekly/preview?end=YYYY-MM-DD`: the note as it would be written (`title`, `markdown`, `apps` it carries, `tier`, `scope`).
- `POST /weekly/send`: write this week's now (`409` with why when it was skipped).
- `GET /quality`: `cleanup` (up to ten items: `kind` car|money|work|project_client, `key`, amounts, links, what deciding does), `waiting`, `resolved` (last 7 days), `field` (one field worth logging) and `also`.

## Places, people and things (fuzzy links)

- `GET /matches?class=place|person|thing` (all three without `class`): per class `available` (or `why` not), `tier`, `mentions` (names found), `pending` (to confirm), `linked` (automatically or by the person), `rejected` (kept apart) and `entities` (groups linked across two apps or more). Each item: `pair`, `score`, `reason`, `sure`, `decision`, and both sides `a`, `b` (`app`, `name`, `records`, `first`, `last`, `city`, `country`, `url` that opens one record).
- `PUT /matches {pair, outcome}`: `same`, `separate`, or `""` to undo. Only a pair the latest rebuild found (`404` otherwise). Kept in SQLite and applied again on every rebuild.
- `GET /quality` lists pending matches too (`kind: match`).

## Apps read through pocket:records

Every app added in stage 7 is read only through `GET /api/v1/pocket/records` of that app (scope `pocket:records`, Pocket Core SDK `docs/records.md`), never through its export. A pull's `mode` is `records`. An answer must say `filtered: true`, list everything (`full`, not `more`) and carry a `schema_version` the app's spec reads; otherwise nothing is kept and the previous result stays. An app holding nothing whose link is off is not logged as a pull.
