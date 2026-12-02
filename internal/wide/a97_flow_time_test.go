package wide_test

import (
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// A flow with 10 runs that worked and 3 minutes by hand saved 30 minutes; a
// flow with no minutes saves nothing yet and says so; failures cost the
// minutes given for fixing one; a flow Flows no longer lists still shows
// from its kept runs.
func TestFlowTimeSaved(t *testing.T) {
	_, conn := fixtureRun(t, map[string]string{wide.MetaKey("flow-time", "minutes", "1"): "3"})
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE flows_flows AS SELECT * FROM flows_flows WHERE false`)
	exec(t, conn, `INSERT INTO flows_flows BY NAME SELECT * FROM (VALUES
  ('flows', 'flow:1', '2026-01-01', '/flows/1', 'Back up photos', true, 10, 0, '2026-05-10'),
  ('flows', 'flow:2', '2026-01-01', '/flows/2', 'Digest', true, 4, 2, '2026-05-02')
) v(app, record_id, date, path, name, enabled, runs, failures, last_run)`)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE flows_runs AS SELECT * FROM flows_runs WHERE false`)
	exec(t, conn, `INSERT INTO flows_runs BY NAME
SELECT 'flows' AS app, 'run:' || i AS record_id, '2026-05-' || lpad(CAST(i AS VARCHAR), 2, '0') AS date, '/runs/' || i AS path,
  1 AS flow_id, 'Back up photos' AS flow, 'ok' AS status, true AS ok, 2000 AS duration_ms FROM range(1, 11) t(i)
UNION ALL
SELECT 'flows', 'run:' || (100 + i), '2026-04-0' || i, '/runs/' || (100 + i), 3, 'Old flow', 'ok', true, 500 FROM range(1, 3) t(i)`)
	rows := rerun(t, conn, "flow-time")
	by := map[string]map[string]any{}
	for _, r := range rows {
		by[wide.Str(r["flow_id"])] = r
	}
	f1, f2, f3 := by["1"], by["2"], by["3"]
	if f1 == nil || wide.I(f1["runs"]) != 10 || wide.I(f1["ok_runs"]) != 10 || wide.F(f1["saved"]) != 30 || wide.F(f1["avg_seconds"]) != 2 {
		t.Fatalf("flow 1: %v", f1)
	}
	if f2 == nil || f2["saved"] != nil || !strings.Contains(wide.Str(f2["note"]), "how long this took by hand") || wide.I(f2["ok_runs"]) != 2 {
		t.Fatalf("flow 2: %v", f2)
	}
	if f3 == nil || f3["title"] != "Old flow" || wide.I(f3["runs"]) != 2 || f3["path"] != "" {
		t.Fatalf("a flow known only from its runs: %v", f3)
	}
	if rows[0]["flow_id"] != "1" {
		t.Errorf("the flow that saved most comes first: %v", rows[0])
	}

	// the person says flow 2 saves 5 minutes and a failure costs 4 to fix
	exec(t, conn, `INSERT INTO state_meta VALUES ('wide.flow-time.minutes.2', '5'), ('wide.flow-time.fix_minutes.2', '4')`)
	for _, r := range rerun(t, conn, "flow-time") {
		if r["flow_id"] == "2" && wide.F(r["saved"]) != 2*5-2*4 {
			t.Fatalf("flow 2 with fixing: %v", r)
		}
	}
}

// The setting is declared per flow, so the page shows an input on each row.
func TestFlowTimeSettings(t *testing.T) {
	a, _, ok := wide.SettingFor("flow-time.minutes.7")
	if !ok || a.ID != "flow-time" {
		t.Fatal("minutes is not a per-flow setting")
	}
	if _, _, ok := wide.SettingFor("flow-time.fix_minutes.7"); !ok {
		t.Fatal("fix_minutes is not a per-flow setting")
	}
}
