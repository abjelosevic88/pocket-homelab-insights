# Contract fixtures

Real exports of Pocket Garage (`GET /api/v1/export.json`) and Pocket Money
(`GET /api/v1/export/money.json`), made from their own invented demo data
(`DEMO_DATA=true`, no person's data) on 2026-11-30 at Garage f1f065a and
Money 3f3a492. `intake_test.go` reads them through the adapters and the
inspector, so a change to either export's shape shows up here.

Refresh: run each app with `DEMO_DATA=true AUTH_MODE=none`, fetch the export,
gzip it over the old file, and check with `pocket-insights inspect <app> <file>`.
