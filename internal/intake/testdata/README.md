# Contract fixtures

Real exports, made from each app's own invented demo data (`DEMO_DATA=true`,
no person's data):

| File | App and route | Made |
|---|---|---|
| `garage-export.json.gz` | Pocket Garage `GET /api/v1/export.json` | 2026-11-30, Garage f1f065a |
| `money-export.json.gz` | Pocket Money `GET /api/v1/export/money.json` | 2026-11-30, Money 3f3a492 |
| `time-export.json.gz` | Pocket Time `GET /api/v1/export.json` | 2026-12-01, Time c2353fd |
| `invoicing-export.json.gz` | Pocket Invoicing `GET /api/v1/export.json` | 2026-12-01, Invoicing 985db89 |
| `calendar-export.ics.gz` | Pocket Calendar `GET /api/v1/export.ics` | 2026-12-01, Calendar 5597a17 |
| `places-export.json.gz` | Pocket Places `GET /api/v1/export.json` | 2026-12-01, Places 9bc8d68 |
| `weather-export.json.gz` | Pocket Weather `GET /api/v1/export.json` | 2026-12-01, Weather 1e5a585 |

`intake_test.go` reads them through the adapters and the inspector, so a
change to an export's shape shows up here.

Refresh: run each app with `DEMO_DATA=true AUTH_MODE=none` (Invoicing seeds
its demo on the second start), fetch the export, gzip it over the old file,
and check with `pocket-insights inspect <app> <file>`.
