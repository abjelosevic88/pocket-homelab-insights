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
