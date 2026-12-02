package admin

import (
	"context"
	"testing"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
)

func TestResolve(t *testing.T) {
	r := NewResolver([]App{
		{Slug: "money", Name: "Pocket Money", PublicURL: "https://money.box.test"},
		{Slug: "watch", Name: "Pocket Watch"},
		{Slug: "home", Name: "Pocket Home", PublicURL: "https://house.box.test"},
	})
	for in, want := range map[[2]string]string{
		{"money", ""}:                    "money",
		{"box", "kernel"}:                "box",
		{"watch-jellyfin", ""}:           "watch",
		{"", "pocket-money"}:             "money",
		{"", "Pocket Money (API)"}:       "money",
		{"", "https://house.box.test/x"}: "home",
		{"", "home.box.test"}:            "",
		{"", "Navidrome"}:                "",
		{"nope", "nothing"}:              "",
	} {
		if got := r.Resolve(in[0], in[1]); got != want {
			t.Errorf("%v → %q, want %q", in, got, want)
		}
	}
}

func TestIngestWindow(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	rep := func(since string, days ...core.HomelabDay) *core.HomelabReport {
		return &core.HomelabReport{SchemaVersion: "1", App: "errors", Complete: true, Since: since, Until: "2026-11-30", Days: days}
	}
	d := func(day string, v float64) core.HomelabDay {
		return core.HomelabDay{Day: day, Target: "money", Metric: "error_events", Value: v}
	}
	if err := s.Ingest(ctx, "errors", rep("2026-11-01", d("2026-11-02", 1), d("2026-11-20", 2)), time.Now()); err != nil {
		t.Fatal(err)
	}
	// a later answer replaces only its own window; older days stay
	if err := s.Ingest(ctx, "errors", rep("2026-11-15", d("2026-11-20", 5)), time.Now()); err != nil {
		t.Fatal(err)
	}
	data, _ := s.Load(ctx, []string{"errors"}, "2026-01-01")
	if len(data.Rows) != 2 || data.Rows[0].Value != 1 || data.Rows[1].Value != 5 {
		t.Fatalf("rows %+v", data.Rows)
	}
	// a source not allowed is not read; a wrong contract or app is refused; a cut answer is not kept
	if data, _ := s.Load(ctx, []string{"core"}, "2026-01-01"); len(data.Rows) != 0 {
		t.Fatal("rows of a source not asked for")
	}
	bad := rep("2026-11-15")
	bad.App = "alerts"
	if err := s.Ingest(ctx, "errors", bad, time.Now()); err != ErrContract {
		t.Fatalf("wrong app: %v", err)
	}
	cut := rep("2026-11-15")
	cut.Complete = false
	if err := s.Ingest(ctx, "errors", cut, time.Now()); err != nil {
		t.Fatal(err)
	}
	if data, _ := s.Load(ctx, []string{"errors"}, "2026-01-01"); len(data.Rows) != 2 {
		t.Fatal("a cut answer replaced the kept rows")
	}
	if p, _ := s.Pulls(ctx); p["errors"].State != "missing" {
		t.Fatalf("pull state %+v", p["errors"])
	}
	if err := s.Forget(ctx, "errors"); err != nil || s.Holds(ctx, "errors") {
		t.Fatal("forget")
	}
}

func TestJudge(t *testing.T) {
	w := func(days int, errs, down float64, src ...string) Window {
		return Window{Days: days, Errors: errs, DownMin: down, Sources: src}
	}
	for _, c := range []struct {
		b, a Window
		want string
	}{
		{w(7, 7, 0, "errors"), w(7, 70, 0, "errors"), "worse"},
		{w(7, 70, 0, "errors"), w(7, 7, 0, "errors"), "better"},
		{w(7, 7, 0, "errors"), w(7, 10, 0, "errors"), "same"},
		{w(7, 0, 0, "monitoring"), w(2, 0, 30, "monitoring"), "worse"},
		{w(7, 0, 0), w(7, 0, 0), "no_signals"},
		{w(7, 0, 0, "errors"), w(0, 0, 0), "too_early"},
	} {
		if got, why := judge(c.b, c.a); got != c.want {
			t.Errorf("%+v → %+v: %s %v, want %s", c.b, c.a, got, why, c.want)
		}
	}
}
