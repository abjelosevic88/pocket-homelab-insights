package wide_test

import (
	"bytes"
	"context"
	"database/sql"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// fixtureRun builds every pocket:records app's contract fixture (the apps'
// own test data) into one model run, plus extra rows the test adds
// (extra: SQL run on the connection after the source tables are made and
// before the steps run is not possible, so tests that need their own rows
// use runWith). It returns the report and the open connection, whose temp
// tables hold every source table and step.
func fixtureRun(t *testing.T, meta map[string]string) (*model.Report, *sql.Conn) {
	t.Helper()
	ctx := context.Background()
	l, err := lake.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	files := map[string]string{}
	for i, app := range intake.SpecApps() {
		raw, err := os.ReadFile(filepath.Join("..", "intake", "testdata", "records", app+".json"))
		if err != nil {
			continue
		}
		spec := intake.Feeds[app]
		pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 64<<20, intake.NewInspector())
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		m := &intake.Mirror{App: app}
		m.Apply(pg)
		doc, err := spec.Document(m)
		if err != nil {
			t.Fatal(err)
		}
		b, _, err := intake.Adapters[app].Read(bytes.NewReader(doc), math.MaxInt64, nil)
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		stage, err := l.Stage(ctx, 1, int64(i+1), b, "https://"+app+".test")
		if err != nil {
			t.Fatal(err)
		}
		rel, err := l.Promote(stage)
		if err != nil {
			t.Fatal(err)
		}
		for _, sc := range intake.SchemasOf(app) {
			if f := l.File(rel, sc.Name); f != "" {
				files[sc.Table()] = f
			}
		}
	}
	out, _ := l.Abs(lake.ModelDir(1, 1))
	conn, err := l.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	rep, err := model.Run(ctx, conn, model.Input{Files: files, OutDir: out, Meta: meta})
	if err != nil {
		t.Fatal(err)
	}
	return rep, conn
}

// Every analysis is well formed and every step it adds passes on the
// apps' fixtures.
func TestAnalysesBuild(t *testing.T) {
	rep, _ := fixtureRun(t, map[string]string{"money.home_currency": "EUR"})
	if len(wide.All()) == 0 {
		t.Fatal("no analyses")
	}
	areas := map[string]bool{}
	for _, ar := range wide.Areas {
		areas[ar.Key] = true
	}
	for _, a := range wide.All() {
		if !areas[a.Area] {
			t.Errorf("%s: area %q", a.ID, a.Area)
		}
		if a.Name == "" || a.Doc == "" || a.Method == "" || (len(a.Columns) == 0 && a.Page == "") {
			t.Errorf("%s: name, doc, method and columns are needed", a.ID)
		}
		for _, st := range a.Steps {
			r, ok := rep.Step(st.Name)
			if !ok || r.State != "ok" {
				t.Errorf("%s: step %s: %+v", a.ID, st.Name, r)
			}
		}
	}
}

func rowsOf(t *testing.T, conn *sql.Conn, q string) []map[string]any {
	t.Helper()
	res, err := wide.Query(context.Background(), conn, q)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// Places: the Movement fixture's stays give frequent stops and towns.
func TestPlacesFixture(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	stops := rowsOf(t, conn, `SELECT * FROM an_frequent_stops`)
	areas := rowsOf(t, conn, `SELECT * FROM an_areas WHERE section = 'areas'`)
	visits := rowsOf(t, conn, `SELECT count(*) AS n, count(DISTINCT city) AS c FROM movement_visits WHERE coalesce(date, '') <> ''`)
	if wide.I(visits[0]["n"]) > 0 && len(areas) == 0 {
		t.Errorf("movement has %v stays but no towns", visits[0]["n"])
	}
	for _, s := range stops {
		if wide.I(s["visits"]) < 3 {
			t.Errorf("a stop with fewer than 3 stays: %v", s)
		}
	}
}

// rerun builds an analysis's steps again on conn, after a test replaced
// some source tables with rows of its own (CREATE OR REPLACE TEMP TABLE
// <table> AS SELECT …, keeping the columns of /tmp schemas or
// intake.Schemas[table].DDL()). It returns the result table's rows.
func rerun(t *testing.T, conn *sql.Conn, id string) []map[string]any {
	t.Helper()
	ctx := context.Background()
	a, ok := wide.ByID(id)
	if !ok {
		t.Fatalf("no analysis %s", id)
	}
	for _, st := range a.Steps {
		var err error
		if st.Go != nil {
			err = st.Go(ctx, conn)
		} else {
			_, err = conn.ExecContext(ctx, `CREATE OR REPLACE TEMP TABLE `+st.Name+` AS `+st.SQL)
		}
		if err != nil {
			t.Fatalf("%s: %v", st.Name, err)
		}
	}
	return rowsOf(t, conn, `SELECT * FROM `+a.Table()+func() string {
		if a.Sort != "" {
			return ` ORDER BY ` + a.Sort
		}
		return ""
	}())
}

// exec runs SQL on the test's connection.
func exec(t *testing.T, conn *sql.Conn, q string) {
	t.Helper()
	if _, err := conn.ExecContext(context.Background(), q); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// Places with rows of the test's own: three stays at one place long ago
// and four at another lately give one lapsed and one frequent stop.
func TestPlacesRules(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	exec(t, conn, `CREATE OR REPLACE TEMP TABLE movement_visits AS SELECT * FROM (VALUES
  ('movement','visit:1','2025-01-01','/timeline/2025-01-01',1,'Old café','Town','XX','','',60,'confirmed',false),
  ('movement','visit:2','2025-01-08','/timeline/2025-01-08',1,'Old café','Town','XX','','',60,'confirmed',false),
  ('movement','visit:3','2025-01-15','/timeline/2025-01-15',1,'Old café','Town','XX','','',60,'confirmed',false),
  ('movement','visit:4','2026-06-01','/timeline/2026-06-01',2,'Gym','Town','XX','','',90,'confirmed',false),
  ('movement','visit:5','2026-06-03','/timeline/2026-06-03',2,'Gym','Town','XX','','',90,'confirmed',false),
  ('movement','visit:6','2026-06-05','/timeline/2026-06-05',2,'Gym','Town','XX','','',90,'confirmed',false),
  ('movement','visit:7','2026-06-07','/timeline/2026-06-07',2,'Gym','Other','XX','','',30,'confirmed',false)
) v(app, record_id, date, path, place_id, place, city, country, started_at, ended_at, minutes, status, manual)`)
	rows := rerun(t, conn, "frequent-stops")
	if len(rows) != 2 || rows[0]["section"] != "frequent" || wide.I(rows[0]["visits_12m"]) != 4 || rows[1]["section"] != "lapsed" || wide.I(rows[1]["days_since"]) < 182 {
		t.Fatalf("%v", rows)
	}
	areas := rerun(t, conn, "areas")
	got := map[string]int64{}
	for _, r := range areas {
		if r["section"] == "areas" {
			got[wide.Str(r["title"])] = wide.I(r["minutes"])
		}
	}
	if got["Town"] != 450 || got["Other"] != 30 {
		t.Fatalf("%v", got)
	}
}
