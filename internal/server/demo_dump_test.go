package server

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestDumpDemo writes the demo's invented Money transactions and the days of
// context as JSON (DUMP_DEMO=<file>), so the analyses can be recomputed by
// separate code (docs/stage-3.md). Skipped otherwise.
func TestDumpDemo(t *testing.T) {
	out := os.Getenv("DUMP_DEMO")
	if out == "" {
		t.Skip("set DUMP_DEMO=<file>")
	}
	l := demoLife(time.Now())
	b, _ := json.Marshal(map[string]any{"categories": l.money.Categories, "transactions": l.money.Txs, "places": l.places.Extra[0].Rows, "home_currency": l.money.HomeCurrency})
	if err := os.WriteFile(out, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
