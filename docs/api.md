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
| GET | `/queue` | Possible duplicates waiting, and those reviewed (all dates) |
| GET | `/notices`, POST `/notices/read` | Notices |
| GET | `/export.json` | Your reviews and car categories |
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
