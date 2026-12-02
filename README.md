<p align="center"><img src="web/public/favicon.svg" width="72" alt=""></p>
<h1 align="center">Pocket Insights</h1>
<p align="center">Your Pocket apps, read together. Insights reads your data from the Pocket apps you link (only through Pocket Core, only for you), links records that belong together across apps, and shows views you can check against the original records: what your car costs (Pocket Garage + Pocket Money), what your client work earns (Pocket Time + Pocket Invoicing), and one timeline of everything. A repair in Garage and the Money payment it was booked as count once. A Money payment that only looks the same (same day, same amount) is shown beside the total until you decide. Every number opens the records it is made of.<br>One Go binary, one SQLite file, one volume. Part of the Pocket apps; works on its own too (with demo data; real data needs Pocket Core).</p>
<p align="center">
  <a href="https://github.com/abjelosevic88/pocket-homelab-insights/actions"><img src="https://github.com/abjelosevic88/pocket-homelab-insights/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/abjelosevic88/pocket-homelab-insights/pkgs/container/pocket-homelab-insights"><img src="https://img.shields.io/badge/ghcr.io-amd64-blue" alt="image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT"></a>
</p>

---

<p align="center"><img src="docs/screenshots/desktop-home.png" width="900" alt="Home: last month's money and where it went, payments worth a look, work and the car"></p>

## What you see

The menu has seven pages: **Home** (last month in sentences: what you spent and received against a usual month, where it went, a few payments worth a look, work and the car), **Money** (any month by category, money in and out by month, unusual payments, what to expect), **Work** (hours, invoices, what is unpaid), **Car**, **Reports** (the cross-app analyses your linked apps can answer), **Your apps** (one page per app with records) and **Timeline**. Below them the sidebar lists your data (linked apps, **To check** with what may have been entered twice, coverage, places, people and things), what is shared out (Pocket AI, the weekly note, Tables, Flows) and tools for digging deeper (notebooks, self-experiments, Homelab for admins).

A payment that is normal for you (rent, taxes, a catch-all category, money to family) can be marked **Not unusual**, for that payee or the whole category, and is not flagged again (Settings keeps the list; each entry can be taken back on the Unusual spending page).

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
    <td width="50%"><img src="docs/screenshots/desktop-projects.png" alt="Project economics: hours, invoiced, paid and the effective rate, per client"></td>
    <td width="50%"><img src="docs/screenshots/desktop-timeline.png" alt="The timeline: every linked app in time order"></td>
  </tr>
  <tr>
    <td align="center"><sub>Project economics: a session in Time and Invoicing counts once; an invoice stays whole across its sessions.</sub></td>
    <td align="center"><sub>Timeline: records that share an id are one thing.</sub></td>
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
- **Counted once, never silently.** Every total splits into *confirmed*, *to review* and *left out* (no date, or another currency without a converted amount), and each part lists its records. Every measure declares its counting rule: what one row is, which date counts, how currency is handled, how joins keep the grain.
- **Built-in models, checked.** SQL steps run in order in DuckDB whenever the inputs change (a pull, a deletion, a link switched off, a correction): shared-id links, work sessions counted once, invoices in the base currency, the timeline. Checks after every step (unique ids, dates, whole minor units, one row per invoice); a failed check is a notice and the views that need it say what is missing.
- **Project economics.** Pocket Time + Invoicing: hours (a session in both apps counts once), invoiced, paid and the effective hourly rate per client and invoice. An invoice keeps its amount whole however many sessions were billed on it.
- **Readiness and tiers.** Every view says whether it has enough data to be trusted, and what is missing. Every app has a privacy tier (A, B, C); a view gets the strictest tier of the tables it reads.
- **Cash-flow forecast.** Pocket Money: each category's median over the last six complete months, plus yearly subscriptions, for this month and the next two. Always beside two simple guesses (last month, the same month last year), and backtested only on the Money data Insights held at each forecast date, never on what came in later.
- **Unusual spending.** Expenses far above their category's usual (median and spread over the year before), rare big ones, and categories that ran high in a month, each with the rule it broke and the day around it: the Places visit it was paid at (shared id), the calendar, trips, and the weather where you were.
- **Ready-made views.** One for every linked app (Garage, Money, Time, Invoicing, Calendar, Places, Weather) and the views across apps, each split into counted, to review and left out.
- **Demo mode.** An invented person over two years, so anyone can try every view before linking real apps; it never mixes with real data.
- **Export cost.** Every pull records how big each app's export is, how long the app takes to build it and Insights to read it, and says when an app should move to sending only what changed.
- **Pocket AI, opt-in.** Off until you switch it on. Then an assistant connected to Pocket Core can ask fixed measures (spending, income, car costs, hours, invoices, events, visits, the forecast, unusual spending), never its own queries, and only if you allowed that connection, naming the provider and what it may see. Tier A apps: details with links to the records. Tier B: totals of whole finished months, small groups left out, linked to the same totals in Insights. Tier C: never. Every question is logged.
- **Notebooks.** SQL, chart and text cells over your own tables. The SQL runs on the server, in a read-only copy of only your data, opened in an engine of its own with files, URLs and extensions off, its settings locked, and a time and memory limit. Every result carries the privacy tier of what it read.
- **Weekly review, opt-in.** A note in Pocket Notes once a week, only after you approve where it goes, when and which apps it may read; Tier A data only. Every note written is logged, and switching a link off lists the notes that carried its data.
- **Data quality loop.** This week's cleanup (the ten waiting decisions that move your totals most) and the one field worth logging, with how much it would change.
- **Places, people and things.** The same café in Places, Money and the calendar, the same person in Contacts, Mail and events, the same project in Projects and Time: a shared id or address links them at once, close names wait for you to confirm.
- **More apps, filtered at the source.** Notes, Tasks, Projects, reading, listening, Music, Nutrition, things owned, Habits, Health (stays here), Movement, Trails, Contacts, Mail, Photos, Files, Documents and more are read only through `pocket:records`.
- **Wider analyses.** Money and things owned (how long the money lasts, cost per use, make, buy or wait, which fixes last), notes and work (follow-through, stalled work, ideas to tasks, topics, how work flows, what could be automated), behaviour (patterns worth testing, self-experiments, focus times, types of day, taste, people, life chapters), places, your year, and whether other apps' features pay off. Each says how it is worked out and what it still needs.
- **Python in notebooks.** Python cells (pandas, NumPy, scikit-learn) run in your browser on a SQL cell's result, which keeps its privacy tier; nothing leaves the browser.
- **Into Tables and Flows, when you approve.** Chosen analyses kept up to date in a base of Insights' own in Pocket Tables, and each morning the type of your day before for Pocket Flows. Tier A only.
- **History within limits.** Daily snapshots for 30 days, monthly for 24 months, compact change lists, and a per-person disk cap.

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

Every stage of the plan (0 to 9) is built: the cgo amd64 image with DuckDB and the Core link; car costs (Garage + Money, counted once) with sync states, the coverage calendar, revocation and deletion clean-up and the restore gate; built-in models, counting rules and privacy tiers; project economics; the cash-flow forecast and unusual spending; Pocket AI tools; notebooks and the weekly note; the change feed; 30 more apps through `pocket:records` and fuzzy links; the wider reports; and the admins' Homelab view. Version 0.10 rebuilt the screens around plain answers (Home, Money, Work, Car) with the workings listed under small headings below them. The stage notes are in [docs](docs/).

MIT licensed.
