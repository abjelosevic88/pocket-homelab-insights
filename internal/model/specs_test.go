package model_test

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// Every pocket:records app's contract fixture, read through its spec, built
// into one run: every step passes (the ready-made views and the mentions
// read the spec tables' real columns), and the mentions find names.
func TestSpecFixturesBuild(t *testing.T) {
	ctx := context.Background()
	l, err := lake.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	files := map[string]string{}
	n := 0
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
		n++
	}
	if n < 20 {
		t.Fatalf("only %d fixtures", n)
	}
	out, _ := l.Abs(lake.ModelDir(1, 1))
	conn, err := l.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rep, err := model.Run(ctx, conn, model.Input{Files: files, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		t.Fatalf("run failed: %v", rep.Failures())
	}
	for _, c := range []string{"mentions_place", "mentions_person", "mentions_thing"} {
		if r, ok := rep.Step(c); !ok || r.Rows == 0 {
			t.Errorf("%s: %+v", c, r)
		}
	}
	for _, app := range intake.SpecApps() {
		if r, ok := rep.Step("app_" + app); ok && r.State != "ok" {
			t.Errorf("app_%s: %+v", app, r)
		}
	}
}
