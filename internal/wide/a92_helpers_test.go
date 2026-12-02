package wide_test

import (
	"database/sql"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
)

// empty replaces source tables with empty ones of their schema, so a test
// fills them with rows of its own (INSERT INTO t (cols…) VALUES …).
func empty(t *testing.T, conn *sql.Conn, tables ...string) {
	t.Helper()
	for _, name := range tables {
		sc, ok := intake.Schemas[name]
		if !ok {
			t.Fatalf("no table %s", name)
		}
		exec(t, conn, `CREATE OR REPLACE TEMP TABLE `+name+` (`+sc.DDL()+`)`)
	}
}

// byKey indexes result rows by a column.
func byKey(rows []map[string]any, col string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range rows {
		out[wideStr(r[col])] = r
	}
	return out
}

func wideStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func isNull(v any) bool { return v == nil }
