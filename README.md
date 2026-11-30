<p align="center"><img src="web/public/favicon.svg" width="72" alt=""></p>
<h1 align="center">Pocket Insights</h1>
<p align="center">Your Pocket apps, read together. Insights reads your data from the Pocket apps you link (only through Pocket Core, only for you), links records that belong together across apps, and shows views you can check against the original records. The first view is what your car costs, from Pocket Garage and Pocket Money, counted once. A repair in Garage and the Money payment it was booked as count once. A Money payment that only looks the same (same day, same amount) is shown beside the total until you decide. Every number opens the records it is made of.<br>One Go binary, one SQLite file, one volume. Part of the Pocket apps; works on its own too (with demo data; real data needs Pocket Core).</p>
<p align="center">
  <a href="https://github.com/abjelosevic88/pocket-homelab-insights/actions"><img src="https://github.com/abjelosevic88/pocket-homelab-insights/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/abjelosevic88/pocket-homelab-insights/pkgs/container/pocket-homelab-insights"><img src="https://img.shields.io/badge/ghcr.io-amd64-blue" alt="image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT"></a>
</p>

---

<p align="center"><img src="docs/screenshots/desktop-car-costs.png" width="900" alt="Car costs: confirmed, to review and left out, by month, vehicle and kind"></p>

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-review.png" alt="Possible duplicates: a Garage record and an unlinked Money payment, side by side"></td>
    <td width="50%"><img src="docs/screenshots/desktop-coverage.png" alt="The coverage calendar: records per app per day"></td>
  </tr>
  <tr>
    <td align="center"><sub>Review: same payment (count once) or two separate costs. Until you decide, it is never in the total.</sub></td>
    <td align="center"><sub>Coverage: a gap in logging is not a change in your life. Complete, stale and hidden days look different.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-sources.png" alt="Linked apps: Core link state, last pull, what crossed the link"></td>
    <td width="50%"><img src="docs/screenshots/phone-car-costs.png" alt="Car costs on a phone"></td>
  </tr>
  <tr>
    <td align="center"><sub>Linked apps: each Core link, every pull, and every field that crossed the link (kept or dropped).</sub></td>
    <td align="center"><sub>On the phone.</sub></td>
  </tr>
</table>

## How it works

- **Only through Pocket Core.** Each person switches on the links *Pocket Insights → Pocket Garage* and *→ Pocket Money* (“Copy your data out”, `move:export`). Every night, at a time of its own per person and app, Insights asks Core for a five-minute token and pulls that app's export. Vault and Wallet are never linked.
- **Streamed, filtered at intake.** The export is read as a stream under a hard size cap. Only the fields the adapter declares are kept, file contents are never stored, and everything else is dropped before anything is written. Every pull records *what crossed the link*: each field path, whether it was kept, and anything that looks like file contents or a message body. Such content stops the pull.
- **Published atomically.** A pull ends *complete*, *missing* (failed, cut short, check failed) or *revoked*. A new Parquet snapshot is published only after the checks pass and Core confirms the link is still on. A failed pull leaves the previous result visible, with its date.
- **Switched off means gone.** Insights asks Core about the link on every read. A link that is off hides the app's data at once and deletes everything Insights holds from it.
- **Deleted means deleted.** A record that disappears from its app is tombstoned, hidden at once from every snapshot, then removed from the Parquet files.
- **Restores are checked.** After a restore, everything stays hidden until Core and a fresh full pull confirm what is still allowed and still exists. See [docs/backup.md](docs/backup.md).
- **Counted once, never silently.** Every total splits into *confirmed*, *to review* and *left out* (no date, or another currency without a converted amount), and each part lists its records.

Storage: SQLite for durable state (sources, pulls, tombstones, your reviews); Parquet snapshots read through an embedded DuckDB engine for the records. DuckDB is locked to the lake folder, with no extensions and a locked configuration. **This is the one Pocket app built with cgo, so it ships for amd64 only.**

## Run

```sh
docker run -d -p 8080:8080 -v ./data:/data \
  -e CORE_URL=http://pocket-core:8080 -e CORE_REGISTRATION_KEY=… \
  ghcr.io/abjelosevic88/pocket-homelab-insights:latest
```

Try it without Pocket Core: `-e DEMO_DATA=true -e AUTH_MODE=none` invents a Garage and a Money. See [docs/configuration.md](docs/configuration.md) and [docs/api.md](docs/api.md).

Development: `make run` (demo data, no login), `make test` (Go with cgo, plus the TypeScript check), `make docker`. Check an export by hand with `pocket-insights inspect garage export.json`.

## Status

Stages 0 and 1 of the plan: the setup (cgo amd64 image with DuckDB, Core link, streaming intake, the export check), and the first proof (Garage + Money car costs, sync states, coverage calendar, revocation and deletion clean-up, restore gate, confirm queue). AI and notebooks come only after this view has been checked by hand.

MIT licensed.
