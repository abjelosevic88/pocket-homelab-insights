# Stage 3: first analyses (2026-12-01)

## What is in

| Plan item | Where |
|---|---|
| Calendar, Places and Weather adapters | `internal/intake/adapters_context.go`, `internal/intake/ics.go`. **Calendar** reads Pocket Calendar's own-calendars export (`GET /api/v1/export.ics`, iCalendar) as a stream: lines unfolded one at a time, a size cap, incomplete without `END:VCALENDAR`. It keeps the title, calendar, location, times, repeat rules and free/busy status. It walks past descriptions, attendees, organisers, alarms and links. An inline `ATTACH` (a file) or any line over 1 MB is flagged as forbidden content. Repeating events are expanded (RRULE, RDATE, EXDATE, moved occurrences, cancellations) from 3 years before to 90 days after the pull, at most 2,000 occurrences per event; each occurrence is a record (`event:<uid>@<start>`) that opens that day in Calendar. **Places** keeps places (name, kind, city, country, position) and visits (date, minutes, spent, currency, `money_tx_id`, trip). It walks past notes, who a visit was with, addresses, phones and websites. **Weather** keeps the diary per place and day (code, min/max, rain, snow, wind, sunshine). It walks past notes, pollen, warnings and advice. Contract fixtures come from each app's own demo data; all three inspect clean. |
| Cash-flow forecast | `internal/spend/forecast.go`, model step `money_flow`, `GET /views/cash-flow`, page *Cash flow*. |
| Unusual spending | `internal/spend/unusual.go`, model step `day_context`, `links_places` (visit ↔ Money payment by shared id), `GET /views/spending`, page *Unusual spending*. |
| Ready-made views | One model step per app (`app_garage` … `app_weather`, each reading only its own app, so it keeps that app's tier), `internal/appview`, `GET /views` and `GET /views/app/{app}`, pages *All views* and `/apps/<app>`. The combined views are car costs, projects, cash flow, unusual spending and the timeline, each with its readiness. |
| Demo mode | `internal/server/demo.go`: an invented person over 26 months (Money with salary and a raise, rent, seasonal utilities, subscriptions including a yearly one, transfers, a trip to Vienna, an anniversary dinner, a laptop, a possible duplicate; the car; Calendar, Places, Weather), plus six months of Time and Invoicing. Calendar, Places, Weather, Time and Invoicing go through their real adapters. Money also gets the 12 month-end snapshots Insights would have held, so the backtest has something to test. `DEMO_DATA=true` seeds the owner; any person with no real data can switch it on or off under *Linked apps* (`POST /demo`). It never mixes with real data, and switching it off deletes it. |
| Export cost | Every pull now records how long the app took to start answering (it builds the whole export first), how long intake took, what Insights allocated while reading, and the snapshot size (migration `0003`). `GET /export-cost` (admins: `?all=1`), table *What each export costs* under *Linked apps*, with a verdict: cheap, watch (≥ 10 MB or ≥ 5 s), or needs "only what changed" (≥ 50 MB, ≥ 30 s or half the size cap). |

Also: a Money transaction typed twice (same kind, day, amount and payee, no shared id) is a possible duplicate in the Review queue, beside the cash-flow and spending totals until decided. When the first was booked by Garage, this is the same question as the car-cost review, and one answer settles both. Model version 3.2.

## The rules, for checking by hand

**Forecast.** Made on the first day of this month (M0) from the six complete months before it, skipping the first, half-logged month of the history. Fewer than three such months means no forecast. For each top-level category and direction, it takes the median of its six monthly totals (0 where none) and sums them. A subscription booked in the same month a year before the target month, from a payee not charged in the window, is added. The same forecast holds for M0, M0+1 and M0+2. It is shown beside **last month** (the last complete month) and **the same month last year**.

**Backtest.** For each complete month T (at most 24), the Money snapshot Insights held on T's first day forecasts T, and the result is compared with what today's data says happened. The baselines come from that same snapshot. If no snapshot predates any complete month, the view says when the first backtest will be possible.

**Unusual.** Only confirmed expenses count. *History*: an expense is judged only when its month has at least 3 complete months of Money history before it (the first, half-logged month does not count). *Regular*: the same payee paid within 10 % of the amount at least twice in the 365 days before is a regular payment, not unusual. *Floor*: 5 % of the median monthly spending over the six months before; nothing below it is flagged. *Category*: at least 5 expenses of the same top-level category in the 365 days before; median m, spread s = max(MAD, m/4); unusual from m + 4·s. *Rare*: fewer than 5 such expenses; unusual from the 90th percentile (nearest rank) of all expenses in those 365 days, if there are at least 20 of them. *Month*: a category's month total of at least twice the median of the six months before (at least 3 months), and higher by at least the floor. Each item lists its context: the Places visit it was paid at (shared id), all-day events, trips and cities away, busy events, and the weather where the person was that day (else at home).

## Checked by hand

**On paper** (`internal/spend/spend_test.go`, `internal/server/spend_test.go`; the working is in the comments):

| Case | By hand | Insights |
|---|---|---|
| Forecast, Jan–Jun window: salary 3000 ×6; rent 800 ×6; groceries 300/320/280/310/290/900 → (300+310)/2; car 0,0,450,0,60,0 → 0 | in 3000, out 1105, net **1895.00** | 189500 |
| August: + a 240.00 yearly insurance from August a year before | net **1655.00** | 165500 |
| Baseline last month (June): 3000 − 800 − 900 | **1300.00** | 130000 |
| Backtest of July from the snapshot of 30 June (bonus typed in later) | forecast 2200, actual 3200, off by **1000.00** | 100000 |
| First snapshot on 1 Dec 2026 | backtest from **2027-02-01** | 2027-02-01 |
| Dinner 120.00: 11 eating-out expenses before, median 23.00, MAD 3.00, m/4 5.75 | threshold **46.00**, excess 74.00 | 4600 / 7400 |
| Pizza 45.00 (10 before): median 22.50, MAD 2.50, m/4 5.63 | threshold **45.02**, not unusual | not flagged |
| Laptop 1500.00, no Electronics history: 24 expenses in the year, 22nd smallest | threshold **800.00** (rare) | 80000 |
| Floor: May–Oct spending 830, 824, 821, 826, 819, 823 → 823.50 × 5 % | **41.17** | 4117 |
| End to end through a fake Core: 8 months of Money, Calendar, Places, Weather | forecast 1875.00; backtest off by 225.00 (last month also 225.00); dinner threshold 50.00 with its place, anniversary and rain; Places switched off → its context gone at once | same |

**Demo data, recomputed with separate code** (Python, written from the rules above, not from the Go code; `DUMP_DEMO=<file> go test ./internal/server -run TestDumpDemo` writes the invented Money data):

| | Independent | Insights |
|---|---|---|
| Forecast Dec 2026 / Jan 2027 / Feb 2027 (net, with the yearly home insurance in January) | 1,416.60 / 1,230.60 / 1,416.60 | same |
| Backtest: 11 months, each forecast, actual and error | 11 rows | same, every row |
| Mean error: forecast / same as last month / same month last year | 684.43 / 804.36 / 530.83 | same |
| Unusual expenses in the last 12 months (date, rule, threshold) | 8: anniversary dinner, laptop (rare), Vienna hotel (rare), tyres, insurance, three car services | same 8, same thresholds |

On the demo the forecast beats "same as last month" and loses to "same month last year" (irregular freelance income). The view says so; that is the point of the baselines.

**Real data: not done yet.** Insights 0.3.0 is not deployed: the deploy was held for the owner's go-ahead. Once it is live:

1. Cash flow: compare each month's money in and out with Pocket Money's own monthly summary. Expect transfers to be left out and only possible duplicates to differ, listed under *To review*. The backtest will say "from 2027-02-01": the first real Money snapshot is from 2026-12-01.
2. Unusual spending: open each flagged expense in Money and check its category's year by hand against the stated median and threshold.
3. Switch on the three new links (Insights → Calendar, Places, Weather) in Pocket Core to get the context.

## Export cost

Measured so far without the live box (the apps' own demo data, on this machine):

| App | Export | Size | First byte | Notes |
|---|---|---|---|---|
| Calendar | `export.ics` | 4.5 KB (11 events) | 4 ms | streams as it writes |
| Places | `export.json` | 69 KB (38 places, 89 visits) | 60 ms | built whole, then written |
| Weather | `export.json` | 106 KB (3 places, 430 diary days) | 59 ms | built whole, then written |
| Garage, Money, Time, Invoicing | contract fixtures | 49 KB, 347 KB, 261 KB, 50 KB | – | Money builds its export in memory |

**Still to do on the live box:** after the deploy, one pull of every linked app records the real cost (*Linked apps → What each export costs*, or `GET /export-cost?all=1`). Copy those numbers here, and use them to decide which apps need the stage-6 change feed.
