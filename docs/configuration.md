# Configuration

Environment variables; every one has a default. Personal settings (nightly pulls, car categories, notifications) live in the UI per person; `NOTIFY_*` is copied once into the first admin's settings.

| Variable | Default | What |
|---|---|---|
| `PORT`, `HOST` | `8080`, `0.0.0.0` | Listen address |
| `BASE_URL` | – | Public URL (the OIDC callback) |
| `DATA_DIR` | `./data` | Database, Core token, backups, the lake |
| `DB_PATH` | `$DATA_DIR/pocket-insights.db` | SQLite file (durable state) |
| `LAKE_DIR` | `$DATA_DIR/lake` | Parquet snapshots per person and app (derived; the next pull makes them again) |
| `ADMIN_DIR` | `$DATA_DIR/admin` | The admins' separate store (`admin.duckdb`: the box's own numbers for the Homelab view). Must not be inside `LAKE_DIR` |
| `PULL_MAX_BYTES` | `268435456` | Largest export of one app in one pull (256 MB). Bigger is cut short and not kept |
| `CHANGE_FEED` | `true` | Read an app's "only what changed" feed when it has one (Pocket SDK change feed, same `move:export` link). Off: always the full export |
| `FEED_FULL_DAYS` | `7` | Through the feed, list everything (a complete inventory) at least this often (1-90 days) |
| `PULL_WINDOW_START`, `PULL_WINDOW_HOURS` | `1`, `4` | The nightly pulls are spread over this window (local time) |
| `RESTORE_GAP` | `15m` | A start this long after the last heartbeat is treated as a restore: data stays hidden until Pocket Core and a fresh pull confirm it. A `RESTORED` file in `DATA_DIR` does the same |
| `RETAIN_DAILY_DAYS`, `RETAIN_MONTHS` | `30`, `24` | History: the last snapshot of each day for this many days, then the last of each month for this many months (`0` = every month). The current snapshot always stays |
| `CHANGE_LIST_DAYS` | `400` | How long the compact per-pull change lists (added / removed ids) stay in SQLite |
| `DISK_CAP_BYTES` | `1073741824` | Each person's lake budget (1 GB): snapshots plus derived results. At 80 % the person is told which apps use the most; past it old snapshots are thinned, then a pull is not kept |
| `NOTEBOOK_TIMEOUT` | `20s` | Time limit of one notebook cell (1s–10m) |
| `NOTEBOOK_MEMORY` | `256MB` | Memory limit of one notebook cell's engine (two cells run at a time) |
| `NOTEBOOK_MAX_ROWS` | `1000` | Rows a notebook cell sends back |
| `PYODIDE_URL` | `https://cdn.jsdelivr.net/pyodide/v314.0.8/full/` | Where the browser loads Python (Pyodide, with pandas, NumPy and scikit-learn) for Python cells in notebooks; a folder URL ending in `/`, or `off` to switch Python cells off. Only the Python worker may reach this address (its script is served with a policy that allows nothing else). |
| `PYTHON_TIMEOUT` | `60s` | How long a Python cell may run in the browser before its worker is stopped (5s–10m). |
| `MAX_BODY_BYTES` | `67108864` | Largest JSON request |
| `TZ` | – | Time zone for dates and the pull window |
| `AUTH_MODE` | `local` | `local` (accounts), `proxy` (trust `AUTH_PROXY_HEADER`/`AUTH_PROXY_EMAIL_HEADER`), `none` |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD`, `ADMIN_NAME` | – | Seed the first admin while the database is empty |
| `SESSION_TTL`, `SECURE_COOKIES` | `720h`, `false` | Set `SECURE_COOKIES=true` behind HTTPS |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_NAME`, `OIDC_AUTO_CREATE` | – | Sign in with an OpenID Connect provider (not needed with Pocket Core) |
| `NOTIFY_URL`, `NOTIFY_FORMAT` | – | Apprise (`…/notify/key`), ntfy topic URL or JSON webhook; format `apprise`/`ntfy`/`json` |
| `CORE_URL`, `CORE_REGISTRATION_KEY`, `CORE_APP_URL` | – | Pocket Core. **Required for real data**: Insights reads other apps only through Core links |
| `TRUST_PROXY`, `METRICS_ENABLED`, `LOG_LEVEL`, `LOG_FORMAT` | `true`, `true`, `info`, `text` | |
| `DEMO_DATA` | `false` | Give the owner account an invented person: Garage, Money (with 12 month-end snapshots, so the forecast can be backtested), Pocket Time, Invoicing, Calendar, Places and Weather (screenshots, trying it out). Anyone else with no real data can switch the same demo on under Linked apps |

Commands: `pocket-insights backup [-o FILE]`, `pocket-insights reset-password [-email] [-password]`, `pocket-insights inspect garage|money|time|invoicing|calendar|places|weather FILE` (run an export through intake and print what crossed, storing nothing), `pocket-insights version`.

## Links to switch on

Insights names seven links in its manifest; they arrive off. Each person switches them on for themselves in Pocket Core (Settings → Apps acting for me), or an admin in Core → Links:

- **Pocket Insights → Pocket Garage**, `move:export` (“Copy your data out”)
- **Pocket Insights → Pocket Money**, `move:export`
- **Pocket Insights → Pocket Time**, `move:export` (project economics; optional: without it, hours come from Invoicing only)
- **Pocket Insights → Pocket Invoicing**, `move:export` (project economics)
- **Pocket Insights → Pocket Calendar**, `move:export` (context for unusual spending; your own calendars' iCalendar export, read without descriptions, guests or attachments; optional)
- **Pocket Insights → Pocket Places**, `move:export` (context for unusual spending: where a payment was made; optional)
- **Pocket Insights → Pocket Weather**, `move:export` (context for unusual spending; optional)

Vault and Wallet are never asked for.
