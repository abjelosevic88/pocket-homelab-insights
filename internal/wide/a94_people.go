package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.4 Behaviour: the people graph. Who you spend time with (calendar
// events with them, mail both ways, Trails outings together) and how that
// changes, quarter by quarter. Mail is read as counts only.

const peopleSQL = `WITH
me AS (SELECT DISTINCT lower(trim(from_addr)) AS a FROM mail_messages WHERE folder_role = 'sent' AND coalesce(from_addr, '') <> ''),
sent_to AS (
  SELECT lower(trim(unnest(string_split(concat_ws(', ', nullif(to_addrs, ''), nullif(cc_addrs, '')), ', ')))) AS a, substr(date, 1, 10) AS date
  FROM mail_messages WHERE folder_role = 'sent'
),
wrote AS (SELECT DISTINCT a FROM sent_to WHERE a LIKE '%@%'),
trail AS (
  SELECT date, nm, em, unnest(range(1, len(nm) + 1)) AS i FROM (
    SELECT date, string_split(people, ', ') AS nm, CASE WHEN coalesce(people_emails, '') = '' THEN CAST([] AS VARCHAR[]) ELSE string_split(people_emails, ', ') END AS em
    FROM trails_outings WHERE status = 'done' AND coalesce(people, '') <> '')
),
raw AS (
  SELECT lower(trim(cp.email)) AS email, cp.name, 'calendar' AS app, ce.date
    FROM calendar_people cp JOIN calendar_events ce ON ce.series = cp.series AND cp.series <> '' WHERE coalesce(ce.date, '') <> ''
  UNION ALL SELECT lower(trim(from_addr)), from_name, 'mail', substr(date, 1, 10) FROM mail_messages
    WHERE ` + mailIn + ` AND lower(trim(from_addr)) IN (SELECT a FROM wrote)
  UNION ALL SELECT a, '', 'mail', date FROM sent_to WHERE a LIKE '%@%'
  UNION ALL SELECT CASE WHEN len(em) = len(nm) THEN lower(trim(em[i])) ELSE '' END, trim(nm[i]), 'trails', date FROM trail
),
r AS (
  SELECT coalesce(email, '') AS email, trim(regexp_replace(coalesce(name, ''), '\s+', ' ', 'g')) AS name, app, date FROM raw
  WHERE coalesce(date, '') <> '' AND coalesce(email, '') NOT IN (SELECT a FROM me)
),
contact AS (
  SELECT lower(trim(unnest(string_split(emails, ', ')))) AS email, name FROM contacts_contacts WHERE coalesce(emails, '') <> '' AND coalesce(name, '') <> ''
),
pairs AS (SELECT email, name FROM r WHERE email <> '' AND name <> '' UNION ALL SELECT email, name FROM contact),
name_email AS (SELECT lower(name) AS n, min(email) AS email FROM pairs GROUP BY 1 HAVING count(DISTINCT email) = 1),
keyed AS (
  SELECT coalesce(nullif(r.email, ''), ne.email, 'name:' || lower(r.name)) AS pkey, r.email, r.name, r.app, r.date
  FROM r LEFT JOIN name_email ne ON r.email = '' AND ne.n = lower(r.name)
  WHERE r.email <> '' OR r.name <> ''
),
anchor AS (SELECT CAST(coalesce(max(date) FILTER (WHERE app <> 'calendar'), max(date)) AS DATE) AS hi FROM keyed),
k AS (SELECT keyed.*, CAST(date AS DATE) AS d FROM keyed WHERE TRY_CAST(date AS DATE) <= (SELECT hi FROM anchor)),
per AS (
  SELECT pkey, count(*) AS total,
    count(*) FILTER (WHERE d > (SELECT hi FROM anchor) - INTERVAL 90 DAY) AS recent,
    count(*) FILTER (WHERE d <= (SELECT hi FROM anchor) - INTERVAL 90 DAY AND d > (SELECT hi FROM anchor) - INTERVAL 360 DAY) AS prev,
    count(*) FILTER (WHERE app = 'calendar') AS calendar, count(*) FILTER (WHERE app = 'mail') AS mail, count(*) FILTER (WHERE app = 'trails') AS trails,
    string_agg(DISTINCT app, ', ' ORDER BY app) AS sources, strftime(min(d), '%Y-%m-%d') AS first, strftime(max(d), '%Y-%m-%d') AS last,
    mode(name) FILTER (WHERE name <> '') AS seen_name
  FROM k GROUP BY pkey
),
named AS (
  SELECT per.*, coalesce((SELECT min(c.name) FROM contact c WHERE c.email = per.pkey), seen_name, replace(per.pkey, 'name:', '')) AS title,
    CASE WHEN recent > 0 AND first > strftime((SELECT hi FROM anchor) - INTERVAL 90 DAY, '%Y-%m-%d') THEN 'new'
         WHEN recent = 0 AND prev > 0 THEN 'faded'
         WHEN prev = 0 THEN ''
         WHEN recent >= 2 AND recent >= 1.5 * prev / 3.0 THEN 'more'
         WHEN prev / 3.0 >= 2 AND recent <= 0.5 * prev / 3.0 THEN 'less'
         ELSE 'steady' END AS trend,
    row_number() OVER (ORDER BY recent DESC, total DESC, pkey) AS pos
  FROM per
),
quarters AS (
  SELECT CAST(date_trunc('quarter', (SELECT hi FROM anchor)) - INTERVAL (3 * i) MONTH AS DATE) AS q FROM range(0, 8) t(i)
),
top AS (SELECT * FROM named WHERE pos <= 15)
SELECT 'people' AS section, pos, title, sources, total, recent, prev, calendar, mail, trails, trend, first, last, CAST(NULL AS VARCHAR) AS quarter
FROM named
UNION ALL
SELECT 'quarters', top.pos * 10 + (7 - (date_diff('month', quarters.q, date_trunc('quarter', (SELECT hi FROM anchor))) / 3)), top.title, top.sources,
  (SELECT count(*) FROM k WHERE k.pkey = top.pkey AND date_trunc('quarter', k.d) = quarters.q), NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL,
  strftime(quarters.q, '%Y') || ' Q' || CAST(quarter(quarters.q) AS VARCHAR)
FROM top CROSS JOIN quarters`

func init() {
	Register(&Analysis{
		ID: "people", Name: "People you spend time with", Area: "9.4",
		Doc:      "Who you meet, write to and go out with, how often, when you last saw them, and whether that is growing or fading.",
		Method:   "Interactions: each calendar event (every occurrence of a series) that lists the person, each mail you sent them and each mail they sent you (only people you have written to at least once, so newsletters and shops stay out; mail is counted, never read), and each Trails outing with them. People are grouped by e-mail address, else by name (a name seen with exactly one address, in any app or in Contacts, joins that address); the name shown is the one in Contacts when there is one. Your own addresses (the senders of your sent mail) are left out. Last 90 days count back from your newest mail or outing (else the newest event); the trend compares them with the average quarter of the nine months before: more (half again as many or more), less (half or fewer), faded (none lately), new (first seen in the last 90 days). The quarters chart shows the 15 people you saw most lately, over two years.",
		Optional: []string{"calendar", "mail", "trails", "contacts"},
		Steps: []model.Step{{
			Name: "an_people", Doc: "Per person: interactions in the calendar, mail (counts only) and Trails, the last 90 days, the trend and when last seen, and per quarter (people).",
			Reads: []string{"calendar_people", "calendar_events", "mail_messages", "trails_outings", "contacts_contacts"},
			SQL:   peopleSQL,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || pos", Doc: "one row per person, and per person and quarter"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Person", Kind: Text},
			{Key: "sources", Label: "Seen in", Kind: Text, Wide: true},
			{Key: "quarter", Label: "Quarter", Kind: Text, Wide: true},
			{Key: "total", Label: "All", Kind: Int},
			{Key: "recent", Label: "Last 90 days", Kind: Int},
			{Key: "trend", Label: "Trend", Kind: Text},
			{Key: "last", Label: "Last seen", Kind: Date},
		},
		Sections: []Section{
			{Key: "people", Title: "People", Doc: "Most seen lately first."},
			{Key: "quarters", Title: "By quarter", Doc: "Interactions per quarter with the 15 people you saw most lately."},
		},
		Tiles: []Tile{
			{Label: "People", Agg: "count", Kind: Int, Section: "people"},
			{Label: "Interactions, last 90 days", Agg: "sum", Col: "recent", Kind: Int, Section: "people"},
			{Label: "Fading", Agg: "count", Kind: Int, Section: "people", WhereCol: "trend", WhereVal: "faded"},
		},
		Charts: []Chart{{Kind: "heat", Title: "Interactions per quarter", X: "quarter", Y: "title", V: "total", YKind: Int, Section: "quarters"}},
		Sort:   "section, pos",
	})
}
