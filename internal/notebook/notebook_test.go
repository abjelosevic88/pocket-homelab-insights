package notebook

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
)

// build makes a notebook database the way a model run does: temp tables on
// one connection of the locked lake engine, copied into a file in the lake.
func build(t *testing.T) (root, path string) {
	t.Helper()
	ctx := context.Background()
	root = t.TempDir()
	l, err := lake.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	conn, err := l.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, q := range []string{
		`CREATE TEMP TABLE money_flow AS SELECT * FROM (VALUES ('tx:1', '2026-11-02', 'expense', 1250::BIGINT, 12.5::DECIMAL(10,2), DATE '2026-11-02'), ('tx:2', '2026-11-03', 'income', 90000, 900, DATE '2026-11-03')) t(record_id, date, kind, amount_home, d, day)`,
		`CREATE TEMP TABLE garage_costs AS SELECT 'record:1' AS record_id, 8000::BIGINT AS amount`,
	} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "1", "_models", "r1")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, File)
	if err := Build(ctx, conn, path, []string{"money_flow", "garage_costs"}); err != nil {
		t.Fatal(err)
	}
	if err := Build(ctx, conn, filepath.Join(dir, "x.duckdb"), []string{"money_flow; DROP"}); err == nil {
		t.Fatal("a bad table name was accepted")
	}
	return root, path
}

func open(t *testing.T, path string) *Sandbox {
	t.Helper()
	sb, err := Open(path, Limits{Memory: "64MB", MaxRows: 3})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sb.Close() })
	return sb
}

func run(t *testing.T, sb *Sandbox, q string) (*Result, Reads, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := sb.Parse(ctx, q)
	if err != nil {
		return nil, r, err
	}
	res, err := sb.Query(ctx, q)
	return res, r, err
}

func TestSandboxReadsItsOwnTables(t *testing.T) {
	_, path := build(t)
	sb := open(t, path)
	res, reads, err := run(t, sb, `SELECT kind, sum(amount_home) AS total, max(d) AS d, max(day) AS day FROM money_flow GROUP BY kind ORDER BY kind`)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 || res.Rows[0][0] != "expense" || res.Columns[1].Name != "total" || !res.Columns[1].Numeric || !res.Columns[3].Date {
		t.Fatalf("result: %+v", res)
	}
	if res.Rows[0][2] != 12.5 || res.Rows[0][3] != "2026-11-02" {
		t.Fatalf("decimal and date values: %#v", res.Rows[0])
	}
	if strings.Join(reads.Tables, ",") != "money_flow" || reads.All {
		t.Fatalf("reads: %+v", reads)
	}
	tables, err := sb.Tables(context.Background())
	if err != nil || len(tables) != 2 || tables[1].Name != "money_flow" || tables[1].Rows != 2 || len(tables[1].Columns) != 6 {
		t.Fatalf("tables: %+v %v", tables, err)
	}
	// the row cap
	res, _, err = run(t, sb, `SELECT * FROM range(10)`)
	if err != nil || len(res.Rows) != 3 || !res.Truncated {
		t.Fatalf("row cap: %+v %v", res, err)
	}
}

func TestSandboxTierReads(t *testing.T) {
	_, path := build(t)
	sb := open(t, path)
	cases := []struct {
		q      string
		tables string
		all    bool
	}{
		{`WITH c AS (SELECT * FROM money_flow) SELECT (SELECT count(*) FROM garage_costs), * FROM c`, "c,garage_costs,money_flow", false},
		{`FROM Money_Flow`, "money_flow", false},
		{`SELECT * FROM main.money_flow WHERE record_id IN (SELECT record_id FROM garage_costs)`, "garage_costs,money_flow", false},
		{`SUMMARIZE money_flow`, "money_flow", false},
		{`SELECT * FROM range(3)`, "", false},
		{`SELECT * FROM query_table('garage_costs')`, "", true},
		{`SELECT * FROM query('SELECT * FROM garage_costs')`, "", true},
		{`SELECT * FROM duckdb_tables()`, "", true},
		{`SELECT unnest((SELECT list(amount) FROM query_table('garage_costs')))`, "", true},
	}
	for _, c := range cases {
		r, err := sb.Parse(context.Background(), c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.q, err)
		}
		if strings.Join(r.Tables, ",") != c.tables || r.All != c.all {
			t.Errorf("%s: reads %+v, want %q all=%v", c.q, r, c.tables, c.all)
		}
	}
}

// TestSandboxCannotEscape: nothing in a cell reaches past the person's own
// file, changes it, or switches the locks back.
func TestSandboxCannotEscape(t *testing.T) {
	root, path := build(t)
	sb := open(t, path)
	secret := filepath.Join(root, "2", "money", "p1")
	_ = os.MkdirAll(secret, 0o750)
	_ = os.WriteFile(filepath.Join(secret, "other.csv"), []byte("a\n1\n"), 0o640)
	refused := []string{
		`SELECT * FROM read_csv('` + filepath.Join(secret, "other.csv") + `')`,
		`SELECT * FROM '` + filepath.Join(secret, "other.csv") + `'`,
		`SELECT * FROM read_parquet('/etc/passwd')`,
		`SELECT * FROM read_text('/etc/hostname')`,
		`SELECT * FROM read_json('https://example.com/x.json')`,
		`CREATE TABLE x AS SELECT 1`,
		`DROP TABLE money_flow`,
		`DELETE FROM money_flow`,
		`ATTACH '` + filepath.Join(root, "evil.duckdb") + `' AS e`,
		`COPY money_flow TO '` + filepath.Join(root, "out.csv") + `'`,
		`SET enable_external_access=true`,
		`RESET enable_external_access`,
		`PRAGMA enable_external_access`,
		`INSTALL httpfs`,
		`LOAD httpfs`,
		`CALL pragma_version()`,
		`SELECT 1; SELECT 2`,
		`EXPORT DATABASE '` + root + `'`,
	}
	for _, q := range refused {
		if _, _, err := run(t, sb, q); err == nil {
			t.Errorf("not refused: %s", q)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "out.csv")); err == nil {
		t.Fatal("COPY wrote a file")
	}
	// the lock held: a fresh query still cannot read files
	if _, _, err := run(t, sb, `SELECT * FROM read_csv('`+filepath.Join(secret, "other.csv")+`')`); err == nil || !strings.Contains(err.Error(), "disabled by configuration") {
		t.Fatalf("external access: %v", err)
	}
	// the file was opened read-only: it is unchanged
	res, _, err := run(t, sb, `SELECT count(*) FROM money_flow`)
	if err != nil || res.Rows[0][0] != int64(2) {
		t.Fatalf("after the attempts: %+v %v", res, err)
	}
}

func TestSandboxLimits(t *testing.T) {
	_, path := build(t)
	sb := open(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := sb.Query(ctx, `SELECT count(*) FROM range(100000000000)`)
	if err == nil || !strings.Contains(err.Error(), "time limit") || time.Since(start) > 3*time.Second {
		t.Fatalf("time limit: %v after %s", err, time.Since(start))
	}
	if _, _, err := run(t, sb, `SELECT list(range) FROM range(100000000)`); err == nil || !strings.Contains(err.Error(), "memory") {
		t.Fatalf("memory limit: %v", err)
	}
}

// Two people's queries (or two of one person's) open the same or different
// files read-only at the same time.
func TestSandboxConcurrent(t *testing.T) {
	_, path := build(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sb, err := Open(path, Limits{})
			if err != nil {
				errs <- err
				return
			}
			defer sb.Close()
			if _, err := sb.Query(context.Background(), `SELECT sum(amount_home) FROM money_flow`); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
