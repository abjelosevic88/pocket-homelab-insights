# Stage 4: Pocket AI tools (2026-12-01)

Plan phase 5, "AI". AI is off until the person switches it on, and then answers only the AI connections they allowed, for the provider and scope they chose.

## What is in

| Plan item | Where |
|---|---|
| Pocket AI tools in Core | Pocket Core 0.53: two reviewed read tools in its catalog (`internal/mcpcatalog/insights.go`): `pocket_insights_status` (`GET /ai/status`) and `pocket_insights_measure` (`GET /ai/measure?measure&from&to&group&filter&records&limit`). Only fixed measures with fixed parameters; no SQL, no export. Core's one-minute `pcu_mcp_` token now also names the AI connection that is calling (`client`: id and the name the person approved) when an app introspects it. In Insights, `internal/ai` (the measures and the tier rules) and `internal/server/ai.go`. An AI token reaches only these two routes; every other route refuses it (403). |
| Opt-in, consent per provider and scope | Migration `0004_ai.sql`: `ai_settings` (the switch, off by default), `ai_consents` (per connection: its name, the provider and where it runs as the person confirmed, tiers A or A+B, the apps with each app's tier at the time, the smallest Tier B group), `ai_pending` (connections that asked and were refused), `ai_log` (every question and its outcome, never the numbers). Page *Pocket AI* (`/ai`). Asked again when: the connection is new, its name changed, an app's tier loosened since, or a measure reads an app outside the scope. After a restore AI is switched off for everyone (a withdrawn consent could come back with the backup). |
| Minimum group sizes and fixed filters at Tier B | `internal/ai/ai.go`. At Tier B: whole, finished months only; only the Tier B groupings of the measure (spending: month, category; never payee); no filter; no records. Every number is a sum of cells of one fixed partition (part × month × every Tier B dimension), and a cell counts only with at least *k* records and, where records have a person (payee, client, place), *k* different people (default 5, 3–100 per consent). A smaller cell is in no number, totals included. |
| Aggregate-view links for Tier B answers | A Tier B answer carries `view_url` = `/ai/view?measure&from&to&group&k`, the page *Approved totals* that works the same answer out again for the person, with a link to the full view and its records. No record links at Tier B. A Tier A answer links each record in its app and the Insights view. |
| 50-question test set on demo data, with the paired-query case | `internal/server/ai_test.go` (`TestAIQuestionSet`), on the demo data on a fixed day (2026-11-20), so the answers are fixed. Numbers are checked against the invented records (summed in the test) or against the views already checked by hand (car costs, project economics). The paired-query check (`ai.CheckPaired`) asks every Tier B spending question over the last 12 months and checks 45,160 nested pairs of numbers: none differs from another by fewer than 5 records or 5 payees. Also `TestAIRecordLinksAndRevocation` (real pulls: Tier A record links; a Core link switched off answers nothing at once) and `TestAIOffAfterRestore`. |

## The measures

| Measure | Reads | Tier A groups | Tier B groups | A "person" |
|---|---|---|---|---|
| `spend`, `income` | Money (`money_flow`, which reads Places for the visit a payment was made at) | month, category, payee, city, place (spend) | month, category | payee |
| `car_cost` | Garage + Money | month, vehicle, kind | month, vehicle, kind | — |
| `hours` | Invoicing (+ Time) | month, client, project | month | client |
| `invoiced` | Invoicing | month, client | month | client |
| `events` | Calendar | month, calendar, kind | month, calendar, kind | — |
| `visits` | Places | month, kind, city, place | month, kind, city | place |
| `forecast`, `unusual` | Money (+ Calendar, Places, Weather) | — (Tier A only: made of single records) | not given | — |

A measure's tier is the strictest tier of every readable app its tables read (table-level, as for the views). Tier C: not answered and not described. Every answer states its range (`range.text`), the three parts of its total (confirmed, unresolved, left out), its counting rule and the sources with their dates.

## Checked

- The 50 questions pass (`go test ./internal/server -run TestAI`).
- The paired-query check catches a leak: with suppression disabled, or with the partition reduced to months, `TestPairedQueries` fails.
- Known limit: a number for a past month can change when a record is added to that month later, so the same question asked twice can differ by one late record. Tier B answers only finished months, which keeps this to late entries.
