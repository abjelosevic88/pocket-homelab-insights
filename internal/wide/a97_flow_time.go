package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.7 Measuring other apps' features: whether Flows automations save time.
//
// The records say how often each flow ran and how each run ended, never
// how long the job took by hand; the person says that per flow (a per-row
// setting, state_meta "wide.flow-time.minutes.<flow id>"), and optionally
// how long fixing a failed run takes ("….fix_minutes.<flow id>").

func init() {
	Register(&Analysis{
		ID: "flow-time", Name: "Did my automations save time", Area: "9.7",
		Doc:    "Each Pocket Flows automation: how often it ran, how often it failed, and the time it saved you once you say how long the job took by hand.",
		Method: "Runs and failures are Flows' own counts per flow, which include runs it no longer keeps; when it keeps more finished runs than its counts say, the kept runs count instead. A run worked when Flows marks it ok (done, or stopped by its own condition). Average run and last run come from the runs Flows keeps. Time saved = runs that worked × the minutes you give for that flow, minus failures × the minutes you give for fixing one (none when you leave that empty). Without your minutes there is no time saved, only the runs.",
		Apps:   []string{"flows"},
		Steps: []model.Step{{
			Name: "an_flow_time", Doc: "Per flow: runs, failures, average run and the time saved by the minutes the person gave (did my automations save time).",
			Reads: []string{"flows_flows", "flows_runs", "state_meta"},
			SQL: `WITH kept AS (
  SELECT flow_id, max(flow) AS flow,
    count(*) FILTER (WHERE status IN ('ok', 'stopped', 'failed', 'cancelled')) AS ended,
    count(*) FILTER (WHERE ok) AS ok,
    count(*) FILTER (WHERE status = 'failed') AS failed,
    avg(duration_ms) FILTER (WHERE duration_ms IS NOT NULL AND status IN ('ok', 'stopped', 'failed')) AS avg_ms,
    max(date) AS last
  FROM flows_runs GROUP BY flow_id
), fl AS (
  SELECT TRY_CAST(replace(record_id, 'flow:', '') AS BIGINT) AS flow_id, name, path, enabled, trigger_kind,
    coalesce(runs, 0) AS runs, coalesce(failures, 0) AS failures, last_run
  FROM flows_flows
), j AS (
  SELECT CAST(coalesce(fl.flow_id, k.flow_id) AS VARCHAR) AS flow_id,
    coalesce(nullif(fl.name, ''), nullif(k.flow, ''), 'A flow') AS title, coalesce(fl.path, '') AS path, fl.enabled, coalesce(fl.trigger_kind, '') AS trigger_kind,
    coalesce(fl.runs, 0) >= coalesce(k.ended, 0) AS counted,
    coalesce(fl.runs, 0) AS c_runs, coalesce(fl.failures, 0) AS c_failures,
    coalesce(k.ended, 0) AS k_runs, coalesce(k.ok, 0) AS k_ok, coalesce(k.failed, 0) AS k_failed,
    k.avg_ms, coalesce(nullif(fl.last_run, ''), k.last) AS last
  FROM fl FULL JOIN kept k ON k.flow_id = fl.flow_id
), r AS (
  SELECT j.*,
    CASE WHEN counted THEN c_runs ELSE k_runs END AS runs,
    CASE WHEN counted THEN greatest(c_runs - c_failures, 0) ELSE k_ok END AS ok_runs,
    CASE WHEN counted THEN c_failures ELSE k_failed END AS failures,
    (SELECT max(CASE WHEN TRY_CAST(value AS DOUBLE) < 0 THEN 0 ELSE TRY_CAST(value AS DOUBLE) END) FROM state_meta WHERE key = 'wide.flow-time.minutes.' || j.flow_id) AS minutes,
    (SELECT max(CASE WHEN TRY_CAST(value AS DOUBLE) < 0 THEN 0 ELSE TRY_CAST(value AS DOUBLE) END) FROM state_meta WHERE key = 'wide.flow-time.fix_minutes.' || j.flow_id) AS fix_minutes
  FROM j
)
SELECT flow_id, title, 'flows' AS app, path, enabled, trigger_kind, runs, ok_runs, failures, last,
  round(avg_ms / 1000.0, 1) AS avg_seconds, minutes, fix_minutes,
  CASE WHEN minutes IS NOT NULL THEN ok_runs * minutes - failures * coalesce(fix_minutes, 0) END AS saved,
  CASE WHEN runs = 0 THEN 'No runs yet.'
       WHEN minutes IS NULL THEN 'Tell Insights how long this took by hand.'
       WHEN failures > 0 AND fix_minutes IS NULL THEN format('{:,} worked × {:g} min; failures cost nothing until you say how long fixing one takes.', ok_runs, minutes)
       WHEN failures > 0 THEN format('{:,} worked × {:g} min, less {:,} failed × {:g} min.', ok_runs, minutes, failures, fix_minutes)
       ELSE format('{:,} worked × {:g} min.', ok_runs, minutes) END AS note
FROM r`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "flow_id", Doc: "one row per flow"},
				{Kind: model.NonNeg, Col: "runs", Doc: "runs are never negative"},
				{Kind: model.NonNeg, Col: "ok_runs", Doc: "runs that worked are never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Flow", Kind: Text},
			{Key: "note", Label: "How", Kind: Text, Wide: true},
			{Key: "runs", Label: "Runs", Kind: Int},
			{Key: "ok_runs", Label: "Worked", Kind: Int},
			{Key: "failures", Label: "Failed", Kind: Int},
			{Key: "avg_seconds", Label: "Average run, s", Kind: Num},
			{Key: "last", Label: "Last run", Kind: Date},
			{Key: "saved", Label: "Time saved", Kind: Minutes},
		},
		Tiles: []Tile{
			{Label: "Flows", Agg: "count", Kind: Int},
			{Label: "Runs", Agg: "sum", Col: "runs", Kind: Int},
			{Label: "Failed", Agg: "sum", Col: "failures", Kind: Int},
			{Label: "Time saved", Agg: "sum", Col: "saved", Kind: Minutes, Note: "Only flows you gave minutes for"},
		},
		Settings: []Setting{
			{Key: "minutes", Label: "Minutes by hand", Kind: "num", PerRow: "flow_id", Doc: "How long this job took you by hand, each time"},
			{Key: "fix_minutes", Label: "Minutes per failure", Kind: "num", PerRow: "flow_id", Doc: "How long fixing a failed run takes you (optional)"},
		},
		Sort:   "saved DESC NULLS LAST, runs DESC, title",
		Output: true,
	})
}
