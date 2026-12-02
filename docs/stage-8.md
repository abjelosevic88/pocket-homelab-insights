# Stage 8: wider analyses, Python cells, outputs to Flows and Tables (2026-12-02)

Plan phase 9, "Wider analyses".

## What is in

| Plan item | Where |
|---|---|
| A frame for the analyses | `internal/wide`: one declaration per analysis (the apps it needs, its model steps in SQL or Go, its columns, tiles, charts, sections and the settings the person gives it). The steps run with every other model step on every rebuild, are checked, and land in the notebook database (`an_<id>`). One handler (`GET /analyses`, `/analyses/{id}`, `PUT /analyses/{id}/settings`) and one page draw all of them. An analysis's tier is the strictest tier of the apps its result read (of those readable now). Settings (`wide_settings`) go into every run's state and fingerprint. |
| 9.2 Money and things owned | `runway` (weekly cash flow; a simulator that replays real past weeks in blocks of four, p10/p50/p90 and the chance of going below zero; page `/analyses/runway`), `cost-per-use`, `make-buy-wait`, `fixes-last`. |
| 9.3 Notes, decisions and ideas | `follow-through` (due dates kept, slipped, meeting follow-up), `stalled-work`, `one-piece-away`, `idea-to-task` (and missed weekly reviews), `decision-scorecard` ("Plans and how they turned out"), `topics`, `reading-to-work`, `work-flow` (process mining), `automation-candidates`. Notes, Clips and Reader send titles, tags, dates and counts, never text: every Method says so, and a match by shared words is "possible", never a fact. |
| 9.4 Behaviour | a shared `daily` step (one row per day, one column per feature, with its app); `patterns` (lagged rank correlations, weekday and drift removed, weather as a control when there is enough, Benjamini–Hochberg; "patterns worth testing, never causes"); `experiments` (self-experiments, page `/analyses/experiments`, permutation test, split by type of day; table `experiments`); `focus-times`; `day-types`; `taste`; `people` (Tier B, Mail counts only); `chapters` (change points on monthly series). |
| 9.5 Places | `frequent-stops` (and places not visited lately), `areas` (time and money by town; trips). |
| 9.6 Yearly | `yearbook` (one tab per year, links back to the records; Health left out so it stays Tier A/B) and `yearbook-health`. |
| 9.7 Other apps' features | `flow-time` (minutes saved per run, a setting per flow) and `resurfacing` (the fair test, waiting on Pocket Notes: it does not send which notes it showed again or held back; the exact change is below). |
| Each brings its own adapters | The section 13 apps' adapters came in stage 7 (one `pocket:records` declaration each); these analyses read only fields those routes already send. |
| Python cells | Notebook cells of type `python`: run in the browser with Pyodide (pandas, NumPy, scikit-learn, loaded once from `PYODIDE_URL`), on one SQL cell's result as `df`; the result keeps that cell's tier, a chart can draw it. The worker script is served with `Content-Security-Policy: default-src 'none'; script-src 'self' <pyodide> …; connect-src 'self' <pyodide>`, and it takes fetch, XMLHttpRequest, WebSocket, EventSource and Worker away for good once its packages are loaded (a cell importing another package gets a new worker). Time limit `PYTHON_TIMEOUT`. |
| Outputs to Tables | `/outputs/tables`: approved per analysis and time of day, Tier A only, through one Core link (Insights → Tables, new scope `tables:publish` in Pocket Tables 0.5.0: a base of Insights' own, its rows only). Rows are added once, changed when they change and removed when they go (`output_rows`); an analysis that becomes Tier B/C or reads an app not approved stops and its rows go; an app switched off removes the rows that carried it. |
| Outputs to Flows | `/outputs/flows`: each morning the type of the day before, published as `insights.day_type` (declared in the manifest, so Core offers `events:read`; it reaches Pocket Flows only for a person who switched the link Flows → Insights on). Approved per app, Tier A apps only, and the type is worked out from those apps alone (`wide.ClassifyDay` treats any other app as unknown, never zero), so Health and other B/C data never shape it. Events cannot be taken back; a link switched off lists the day types it shaped. |

## Checked

- `internal/wide`: every analysis well formed and every step passing on all the apps' contract fixtures; each analysis's rules over invented rows.
- Live hand check (build tag `live`, read-only copy of the person's snapshots): every analysis built on real data with no failed step or check; counts compared with the source tables (e.g. a place's stays equal Movement's own count, the yearbook's 2025 and 2026 totals, daily features against direct counts).
- `TestTablesOutput` (fake Pocket Tables), `TestDayTypesOutput`, `TestPythonCells`, `TestExperiments…`, `runway` endpoint; Pocket Tables' own `TestPublishScope`.
- Python cells in a real browser (headless Chromium): pandas result, scikit-learn loaded on demand, network refused inside a cell, a chart of a Python cell.
- Every analysis page, desktop and phone, renders without errors.

## Not done here

- Pocket Notes would need, for a real resurfacing test: log each "On this day" pick with one in three held back at random, and send them through its records route (kind `shown`: `note_id`, `shown_on`, `slot`, `held_back`; schema 2), optionally `opened_at` on notes.
- Flows does not record time saved per automation (plan section 12); the person states it per flow in Insights.
