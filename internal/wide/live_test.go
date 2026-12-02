//go:build live

package wide_test

// A hand check against real data (plan section 9: an analysis becomes a
// view only after its results are checked by hand against the source
// records). It copies one person's current snapshots out of a live data
// folder (read-only), builds every step into a scratch folder and writes
// each analysis's rows as JSON lines, to compare with the apps by hand:
//
//	LIVE_DATA=/path/to/data LIVE_UID=1 LIVE_OUT=/tmp/insights-live \
//	  go test -tags live -run TestLive -v ./internal/wide/
//
// Nothing is written to the live folder. Delete LIVE_OUT afterwards: it
// holds the person's data.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(t, 0o750)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(t)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

func TestLive(t *testing.T) {
	data, outRoot := os.Getenv("LIVE_DATA"), os.Getenv("LIVE_OUT")
	uid, _ := strconv.ParseInt(os.Getenv("LIVE_UID"), 10, 64)
	if data == "" || outRoot == "" || uid == 0 {
		t.Skip("LIVE_DATA, LIVE_UID and LIVE_OUT")
	}
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(data, "pocket-insights.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := filepath.Join(outRoot, "lake")
	_ = os.RemoveAll(root)
	l, err := lake.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	rows, err := db.QueryContext(ctx, `SELECT s.app, n.dir FROM sources s JOIN snapshots n ON n.id = s.snapshot_id WHERE s.user_id = ? AND s.hidden = 0`, uid)
	if err != nil {
		t.Fatal(err)
	}
	files, hide, meta := map[string]string{}, map[string][]string{}, map[string]string{}
	for rows.Next() {
		var app, dir string
		if err := rows.Scan(&app, &dir); err != nil {
			t.Fatal(err)
		}
		if err := copyDir(filepath.Join(data, "lake", dir), filepath.Join(root, dir)); err != nil {
			t.Fatal(err)
		}
		for _, sc := range intake.SchemasOf(app) {
			if f := l.File(dir, sc.Name); f != "" {
				files[sc.Table()] = f
			}
		}
		if m, err := l.ReadMeta(dir); err == nil {
			switch app {
			case "money":
				meta["money.home_currency"] = m.HomeCurrency
			case "invoicing":
				meta["invoicing.base_currency"] = m.HomeCurrency
			}
		}
	}
	rows.Close()
	tr, err := db.QueryContext(ctx, `SELECT app, record_id FROM tombstones WHERE user_id = ?`, uid)
	if err != nil {
		t.Fatal(err)
	}
	for tr.Next() {
		var app, id string
		_ = tr.Scan(&app, &id)
		hide[app] = append(hide[app], id)
	}
	tr.Close()
	out, _ := l.Abs(lake.ModelDir(uid, 1))
	conn, err := l.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rep, err := model.Run(ctx, conn, model.Input{Files: files, Hide: hide, Meta: meta, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.Failures() {
		t.Logf("FAILED %s", f)
	}
	// LIVE_SQL: a query over every table of the run, for the hand check
	if q := os.Getenv("LIVE_SQL"); q != "" {
		res, err := wide.Query(ctx, conn, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res {
			b, _ := json.Marshal(r)
			fmt.Println(string(b))
		}
		return
	}
	want := os.Getenv("LIVE_ONLY")
	for _, a := range wide.All() {
		if want != "" && want != a.ID {
			continue
		}
		for _, st := range a.Steps {
			r, _ := rep.Step(st.Name)
			t.Logf("%-28s %-8s rows=%-6d %dms %s", st.Name, r.State, r.Rows, r.Ms, r.Error)
			for _, c := range r.Checks {
				if !c.OK {
					t.Logf("    check %s: %s %s", c.Kind, c.Doc, c.Detail)
				}
			}
		}
		f := filepath.Join(out, a.Table()+".parquet")
		if _, err := os.Stat(f); err != nil {
			continue
		}
		q := `SELECT CAST(to_json(t) AS VARCHAR) FROM read_parquet(` + lake.Lit(f) + `) t`
		if a.Sort != "" {
			q += ` ORDER BY ` + a.Sort
		}
		res, err := l.DB().QueryContext(ctx, q)
		if err != nil {
			t.Errorf("%s: %v", a.ID, err)
			continue
		}
		w, _ := os.Create(filepath.Join(outRoot, a.ID+".jsonl"))
		n := 0
		for res.Next() {
			var raw string
			_ = res.Scan(&raw)
			var v any
			_ = json.Unmarshal([]byte(raw), &v)
			fmt.Fprintln(w, raw)
			n++
		}
		res.Close()
		w.Close()
		t.Logf("%s: %d rows → %s.jsonl", a.ID, n, a.ID)
	}
}
