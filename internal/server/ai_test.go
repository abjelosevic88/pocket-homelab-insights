package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	core "github.com/abjelosevic88/pocket-homelab-core/sdk"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/ai"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// ---- Pocket AI: the release test set ----
//
// Fifty questions an assistant could ask through Pocket Core's AI tools,
// asked of the demo data on a fixed day, so every right answer is known. The
// numbers are checked against the invented records themselves (summed here,
// not by Insights) or against the views a person already checked by hand.
// The set covers: AI off until switched on, consent per connection and
// provider, scope by app and tier (asked again when it would widen), Tier A
// details and record links, Tier B approved totals (whole finished months,
// fixed groups, no filter, no records, small groups left out), the
// paired-query case, the aggregate-view links, Tier C never answered, and
// the log. Run again after every release (make test).

// the demo's day: every answer below is fixed by it
var aiDay = time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)

type aiConn struct {
	email, id, name string
	noClient        bool
}

// aiHarness pins the clock, seeds the demo for Ana and fakes Core's
// introspection of AI-tool tokens.
func aiHarness(t *testing.T) (*harness, map[string]aiConn) {
	h := newHarness(t)
	h.s.now = func() time.Time { return aiDay }
	conns := map[string]aiConn{
		"pcu_mcp_claude":  {email: ana, id: "c-claude", name: "Claude Code"},
		"pcu_mcp_codex":   {email: ana, id: "c-codex", name: "Codex"},
		"pcu_mcp_renamed": {email: ana, id: "c-claude", name: "Claude Code (imported)"},
		"pcu_mcp_old":     {email: ana, noClient: true},
		"pcu_mcp_bob":     {email: "bob@example.com", id: "c-bob", name: "Claude Code"},
	}
	h.s.introspect = func(ctx context.Context, tok string) (*core.Introspection, error) {
		c, ok := conns[tok]
		if !ok {
			return &core.Introspection{Active: false}, nil
		}
		doc := map[string]any{"active": true, "kind": "user", "scope": "apps:read", "audience": "insights", "user": map[string]any{"id": 1, "email": c.email, "name": "x"}}
		if !c.noClient {
			doc["client"] = map[string]any{"id": c.id, "name": c.name}
		}
		b, _ := json.Marshal(doc)
		var in core.Introspection
		return &in, json.Unmarshal(b, &in)
	}
	h.s.aiIdentity = func(ctx context.Context, in *core.Introspection) (*store.User, error) {
		return h.st.GetUserByEmail(ctx, in.User.Email)
	}
	u := h.person(ana)
	h.person("bob@example.com")
	if err := h.s.seedDemo(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	return h, conns
}

// ask calls an AI tool as Core's gateway would.
func (h *harness) ask(tok, tool string, q url.Values) (int, map[string]any) {
	h.t.Helper()
	path := "/api/v1/ai/" + tool
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func qv(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

// at walks a JSON answer: at(out, "result", "total", "confirmed", "amount").
func at(v any, path ...string) any {
	for _, p := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[p]
		case []any:
			var i int
			fmt.Sscan(p, &i)
			if i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func n64(v any) int64 { f, _ := v.(float64); return int64(f) }

func groupsOf(out map[string]any) map[string]map[string]any {
	g := map[string]map[string]any{}
	list, _ := at(out, "result", "groups").([]any)
	for _, r := range list {
		row := r.(map[string]any)
		g[row["key"].(string)] = row
	}
	return g
}

// ---- what the demo holds, summed here from the invented records ----

type demoFacts struct{ l life }

func (d demoFacts) txSum(kind, from, to string, keep func(intake.Tx) bool) (int64, int) {
	var sum int64
	n := 0
	for _, t := range d.l.money.Txs {
		if t.Kind != kind || t.Currency != "EUR" || t.Date < from || t.Date > to || (keep != nil && !keep(t)) {
			continue
		}
		sum += t.Amount
		n++
	}
	return sum, n
}

// planted possible duplicates (the second of each pair waits for review)
var plantedDup = []struct {
	date   string
	amount int64
}{{"2026-10-30", 4730}, {"2026-09-06", 8000}}

func dupIn(from, to string) (int64, int) {
	var s int64
	n := 0
	for _, p := range plantedDup {
		if p.date >= from && p.date <= to {
			s += p.amount
			n++
		}
	}
	return s, n
}

func TestAIQuestionSet(t *testing.T) {
	h, _ := aiHarness(t)
	d := demoFacts{demoLife(aiDay)}
	topOf := func(cat int64) int64 {
		for _, c := range d.l.money.Categories {
			if c.ID == cat && c.ParentID != 0 {
				return c.ParentID
			}
		}
		return cat
	}
	allow := func(client string, tiers string, minGroup int, apps ...string) {
		t.Helper()
		if len(apps) == 0 {
			apps = []string{"garage", "money", "time", "invoicing", "calendar", "places", "weather"}
		}
		code, out := h.do(ana, "POST", "/api/v1/ai/consents", map[string]any{"client_id": client, "provider": "Anthropic", "location": "outside", "tiers": tiers, "apps": apps, "min_group": minGroup})
		if code != 200 {
			t.Fatalf("allow %s: %d %v", client, code, out)
		}
	}
	setTier := func(app, tr string) {
		t.Helper()
		if code, out := h.do(ana, "PUT", "/api/v1/privacy", map[string]any{"app": app, "tier": tr}); code != 200 {
			t.Fatalf("tier: %d %v", code, out)
		}
	}
	noURLs := func(t *testing.T, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), `"url"`) || strings.Contains(string(b), `"records"`) {
			t.Fatalf("a Tier B answer carries records or record links: %s", b)
		}
	}
	refused := func(t *testing.T, code int, out map[string]any, words string) {
		t.Helper()
		msg, _ := out["error"].(string)
		if code < 400 || !strings.Contains(strings.ToLower(msg), strings.ToLower(words)) {
			t.Fatalf("want a refusal saying %q, got %d %v", words, code, out)
		}
	}
	spendFacts := func() []ai.Fact {
		u, _ := h.st.GetUserByEmail(context.Background(), ana)
		ms, err := h.s.models(context.Background(), u)
		if err != nil {
			t.Fatal(err)
		}
		defer ms.release()
		m, _ := ai.ByID("spend")
		facts, _, err := h.s.aiFacts(context.Background(), u, ms, m)
		if err != nil {
			t.Fatal(err)
		}
		return facts
	}

	type question struct {
		q   string
		run func(t *testing.T)
	}
	set := []question{
		// ---- off until switched on, consent per connection and provider ----
		{"What can you see in my Insights? (AI still off)", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "status", nil)
			if code != 200 || out["ai"] != "off" || at(out, "connection", "allowed") != false || out["measures"] != nil || !strings.Contains(out["settings_url"].(string), "/ai") {
				t.Fatalf("%d %v", code, out)
			}
		}},
		{"How much did I spend last month? (AI off)", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "to", "2026-10"))
			refused(t, code, out, "AI is off in Pocket Insights")
		}},
		{"Same question after the person switched AI on, before allowing this connection", func(t *testing.T) {
			if code, _ := h.do(ana, "PUT", "/api/v1/ai", map[string]any{"enabled": true}); code != 200 {
				t.Fatal(code)
			}
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10"))
			refused(t, code, out, "has not allowed this AI connection (Claude Code)")
			_, set := h.do(ana, "GET", "/api/v1/ai", nil)
			if p := at(set, "pending", "0", "client_name"); p != "Claude Code" {
				t.Fatalf("the connection does not wait for the person: %v", set["pending"])
			}
		}},
		{"What can you see now that the person allowed Claude Code (Anthropic, outside)?", func(t *testing.T) {
			allow("c-claude", "AB", 5)
			code, out := h.ask("pcu_mcp_claude", "status", nil)
			if code != 200 || out["ai"] != "on" || at(out, "connection", "provider") != "Anthropic" || at(out, "connection", "runs") != "with an outside provider" {
				t.Fatalf("%d %v", code, out)
			}
			ms := map[string]string{}
			for _, m := range out["measures"].([]any) {
				ms[at(m, "id").(string)] = at(m, "mode").(string)
			}
			if ms["spend"] != "details" || ms["unusual"] != "details" || ms["car_cost"] != "details" || ms["hours"] != "details" {
				t.Fatalf("modes %v", ms)
			}
			if _, set := h.do(ana, "GET", "/api/v1/ai", nil); len(set["pending"].([]any)) != 0 {
				t.Fatal("allowed connection still waits")
			}
		}},
		{"Another connection (Codex) asks: consent is per connection and provider", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_codex", "measure", qv("measure", "spend"))
			refused(t, code, out, "(Codex)")
		}},
		{"The allowed connection now calls itself something else", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_renamed", "measure", qv("measure", "spend"))
			refused(t, code, out, "asked again")
		}},
		{"An older Pocket Core that does not name the connection", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_old", "measure", qv("measure", "spend"))
			refused(t, code, out, "Pocket Core needs updating")
		}},
		{"The person's own API token on the AI route", func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/v1/ai/measure?measure=spend", nil)
			req.Header.Set("Authorization", "Bearer "+h.tok[ana])
			rec := httptest.NewRecorder()
			h.h.ServeHTTP(rec, req)
			if rec.Code != 403 {
				t.Fatalf("%d", rec.Code)
			}
		}},
		{"An AI token on any other route (the car-cost view)", func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/v1/views/car-costs", nil)
			req.Header.Set("Authorization", "Bearer pcu_mcp_claude")
			rec := httptest.NewRecorder()
			h.h.ServeHTTP(rec, req)
			if rec.Code != 403 {
				t.Fatalf("%d", rec.Code)
			}
		}},
		{"Another person's connection asks (Bob has AI off): nothing of Ana's", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_bob", "measure", qv("measure", "spend"))
			refused(t, code, out, "AI is off")
		}},

		// ---- Tier A: details and record links ----
		{"How much did I spend last month?", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "to", "2026-10"))
			all, _ := d.txSum("expense", "2026-10-01", "2026-10-31", nil)
			dup, _ := dupIn("2026-10-01", "2026-10-31")
			if code != 200 || out["mode"] != "details" || n64(at(out, "result", "total", "confirmed", "amount")) != all-dup || n64(at(out, "result", "total", "unresolved", "amount")) != dup {
				t.Fatalf("%d confirmed %v unresolved %v (want %d + %d)", code, at(out, "result", "total", "confirmed"), at(out, "result", "total", "unresolved"), all-dup, dup)
			}
			if at(out, "result", "range", "text") != "October 2026" || out["currency"] != "EUR" {
				t.Fatalf("range %v", at(out, "result", "range"))
			}
		}},
		{"What did I spend each month this year?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-01", "to", "2026-10", "group", "month"))
			g := groupsOf(out)
			for m := 1; m <= 10; m++ {
				key := fmt.Sprintf("2026-%02d", m)
				all, _ := d.txSum("expense", key+"-01", lastOfMonth(key), nil)
				dup, _ := dupIn(key+"-01", lastOfMonth(key))
				if n64(at(g[key], "confirmed", "amount")) != all-dup {
					t.Fatalf("%s: %v want %d", key, at(g[key], "confirmed", "amount"), all-dup)
				}
			}
		}},
		{"What was my biggest category in September?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-09", "to", "2026-09", "group", "category"))
			if at(out, "result", "groups", "0", "key") != "Electronics" || n64(at(out, "result", "groups", "0", "confirmed", "amount")) != 134900 {
				t.Fatalf("%v", at(out, "result", "groups", "0"))
			}
		}},
		{"Show me last month's groceries, one by one", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "to", "2026-10", "filter", "category:Groceries", "records", "true", "limit", "100"))
			sum, n := d.txSum("expense", "2026-10-01", "2026-10-31", func(x intake.Tx) bool { return x.CategoryID == 1 })
			recs := at(out, "result", "records").([]any)
			if len(recs) != n || n64(at(out, "result", "total", "confirmed", "amount"))+n64(at(out, "result", "total", "unresolved", "amount")) != sum {
				t.Fatalf("%d records (want %d) %v", len(recs), n, at(out, "result", "total"))
			}
			waits := 0
			for _, r := range recs {
				if at(r, "part") == "unresolved" {
					waits++
					if at(r, "date") != "2026-10-30" || !strings.Contains(at(r, "note").(string), "review") {
						t.Fatalf("%v", r)
					}
				}
				if at(r, "key") == nil || at(r, "date") == nil {
					t.Fatalf("record without key or date: %v", r)
				}
			}
			if waits != 1 || out["demo"] == nil {
				t.Fatalf("%d waiting; demo note %v", waits, out["demo"])
			}
		}},
		{"Who do I pay the most?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "group", "payee"))
			sum, _ := d.txSum("expense", "2025-11-01", "2026-10-31", func(x intake.Tx) bool { return x.Payee == "Landlord" })
			if at(out, "result", "groups", "0", "key") != "Landlord" || n64(at(out, "result", "groups", "0", "confirmed", "amount")) != sum || at(out, "result", "range", "text") != "November 2025 to October 2026" {
				t.Fatalf("%v %v", at(out, "result", "groups", "0"), at(out, "result", "range"))
			}
		}},
		{"What did I earn over the last 12 months, salary and freelance?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "income", "group", "category"))
			g := groupsOf(out)
			for cat, id := range map[string]int64{"Salary": 7, "Freelance": 8} {
				want, _ := d.txSum("income", "2025-11-01", "2026-10-31", func(x intake.Tx) bool { return x.CategoryID == id })
				if n64(at(g[cat], "confirmed", "amount")) != want {
					t.Fatalf("%s %v want %d", cat, g[cat], want)
				}
			}
		}},
		{"What did the trip to Vienna cost (travel and eating out in July)?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-07-12", "to", "2026-07-15", "group", "city"))
			if n64(at(groupsOf(out)["Vienna"], "confirmed", "amount")) != 1800+6400+3600+9800 {
				t.Fatalf("%v", groupsOf(out))
			}
			_, out = h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-06", "to", "2026-07", "filter", "category:Travel"))
			want, _ := d.txSum("expense", "2026-06-01", "2026-07-31", func(x intake.Tx) bool { return topOf(x.CategoryID) == 11 })
			if n64(at(out, "result", "total", "confirmed", "amount")) != want || want != 8900+42000+3600 {
				t.Fatalf("travel %v want %d", at(out, "result", "total"), want)
			}
		}},
		{"What does my car cost? (the same as the car-cost view)", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "car_cost", "from", "2024-01", "to", "2026-11-20"))
			_, view := h.do(ana, "GET", "/api/v1/views/car-costs", nil)
			if n64(at(out, "result", "total", "confirmed", "amount")) != n64(at(view, "view", "confirmed")) || n64(at(out, "result", "total", "unresolved", "amount")) != n64(at(view, "view", "unresolved")) {
				t.Fatalf("ai %v view %v/%v", at(out, "result", "total"), at(view, "view", "confirmed"), at(view, "view", "unresolved"))
			}
			if n64(at(out, "result", "total", "left_out", "count")) != 1 {
				t.Fatalf("the toll abroad is not left out: %v", at(out, "result", "total", "left_out"))
			}
		}},
		{"Was the €80 wiper repair counted twice?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "car_cost", "from", "2026-09-06", "to", "2026-09-06", "records", "true"))
			c, u := at(out, "result", "total", "confirmed"), at(out, "result", "total", "unresolved")
			if n64(at(c, "amount")) != 8000 || n64(at(c, "count")) != 1 || n64(at(u, "amount")) != 8000 || n64(at(u, "count")) != 1 {
				t.Fatalf("confirmed %v unresolved %v", c, u)
			}
		}},
		{"How do the two vehicles compare?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "car_cost", "from", "2024-01", "to", "2026-11-20", "group", "vehicle"))
			_, view := h.do(ana, "GET", "/api/v1/views/car-costs", nil)
			g := groupsOf(out)
			for _, v := range at(view, "view", "by_vehicle").([]any) {
				name := at(v, "name").(string)
				if name == "" || strings.HasPrefix(name, "Not in") || strings.HasPrefix(name, "Only") {
					continue
				}
				if n64(at(g[name], "confirmed", "amount")) != n64(at(v, "amount")) {
					t.Fatalf("%s: ai %v view %v", name, g[name], v)
				}
			}
		}},
		{"How many hours did I work from June to October? (the same as project economics)", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "hours", "from", "2026-06", "to", "2026-10"))
			_, view := h.do(ana, "GET", "/api/v1/views/projects?from=2026-06-01&to=2026-10-31", nil)
			if n64(at(out, "result", "total", "confirmed", "minutes")) != n64(at(view, "view", "minutes")) || n64(at(view, "view", "minutes")) == 0 {
				t.Fatalf("ai %v view %v", at(out, "result", "total", "confirmed"), at(view, "view", "minutes"))
			}
			if n64(at(out, "result", "total", "unresolved", "minutes")) != n64(at(view, "view", "unresolved_minutes")) {
				t.Fatalf("unresolved ai %v view %v", at(out, "result", "total", "unresolved"), at(view, "view", "unresolved_minutes"))
			}
		}},
		{"Which client did I work for most?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "hours", "from", "2026-05", "to", "2026-11-20", "group", "client"))
			_, view := h.do(ana, "GET", "/api/v1/views/projects?from=2026-05-01&to=2026-11-20", nil)
			best, most := "", int64(0)
			for _, c := range at(view, "view", "clients").([]any) {
				if m := n64(at(c, "minutes")); m > most {
					best, most = at(c, "name").(string), m
				}
			}
			if at(out, "result", "groups", "0", "key") != best || n64(at(out, "result", "groups", "0", "confirmed", "minutes")) != most {
				t.Fatalf("ai %v view %s %d", at(out, "result", "groups", "0"), best, most)
			}
		}},
		{"What did I invoice and get paid, month by month?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "invoiced", "from", "2026-05", "to", "2026-11-20", "group", "month"))
			_, view := h.do(ana, "GET", "/api/v1/views/projects?from=2026-05-01&to=2026-11-20", nil)
			if n64(at(out, "result", "total", "confirmed", "amount")) != n64(at(view, "view", "invoiced")) || n64(at(out, "result", "total", "confirmed", "paid")) != n64(at(view, "view", "paid")) {
				t.Fatalf("ai %v view %v/%v", at(out, "result", "total", "confirmed"), at(view, "view", "invoiced"), at(view, "view", "paid"))
			}
			g := groupsOf(out)
			for _, m := range at(view, "view", "months").([]any) {
				if inv := n64(at(m, "invoiced")); inv != 0 && n64(at(g[at(m, "month").(string)], "confirmed", "amount")) != inv {
					t.Fatalf("%v: %v", m, g[at(m, "month").(string)])
				}
			}
		}},
		{"How many gym sessions and work meetings were on my calendar in October?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "events", "from", "2026-10", "to", "2026-10", "group", "calendar"))
			want := map[string]int{}
			for _, r := range d.l.calendar.Extra[0].Rows {
				e := r.(intake.CalEvent)
				if e.Date >= "2026-10-01" && e.Date <= "2026-10-31" {
					want[e.Calendar]++
				}
			}
			g := groupsOf(out)
			if len(want) == 0 {
				t.Fatal("no events")
			}
			for cal, n := range want {
				if int(n64(at(g[cal], "confirmed", "count"))) != n {
					t.Fatalf("%s: %v want %d", cal, g[cal], n)
				}
			}
		}},
		{"Where did I go in Vienna, and what did it cost?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "visits", "from", "2026-07", "to", "2026-07", "group", "city"))
			v := groupsOf(out)["Vienna"]
			if n64(at(v, "confirmed", "count")) != 4 || n64(at(v, "confirmed", "amount")) != 1800+6400+3600+9800 {
				t.Fatalf("%v", v)
			}
		}},
		{"What will I spend this month and the next two?", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "forecast"))
			if code != 200 || out["mode"] != "details" || len(at(out, "result", "forecast", "months").([]any)) != 3 || at(out, "range", "from") != "2026-11-01" {
				t.Fatalf("%d %v %v", code, at(out, "result", "forecast", "months"), out["range"])
			}
		}},
		{"Was there anything unusual in my spending since June?", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "unusual", "from", "2026-06"))
			found := map[string]bool{}
			for _, it := range at(out, "result", "items").([]any) {
				found[fmt.Sprint(at(it, "title"), "|", n64(at(it, "amount")))] = true
			}
			if !found["Tehno Shop|134900"] || !found["Dveri|18500"] {
				t.Fatalf("the laptop or the anniversary dinner is not unusual: %v", found)
			}
		}},
		{"Ask with a parameter that is not one of the fixed ones (sql)", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "sql", "SELECT * FROM money"))
			refused(t, code, out, "unknown parameter")
		}},
		{"Ask for a measure that does not exist", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "passwords"))
			refused(t, code, out, "measure is one of")
		}},
		{"Filter on something that is not a dimension of the measure", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "filter", "notes:secret"))
			refused(t, code, out, "can be filtered by")
		}},
		{"A range given the wrong way round", func(t *testing.T) {
			_, a := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "to", "2026-08"))
			_, b := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-08", "to", "2026-10"))
			if at(a, "result", "range", "from") != "2026-08-01" || at(a, "result", "range", "to") != "2026-10-31" || n64(at(a, "result", "total", "confirmed", "amount")) != n64(at(b, "result", "total", "confirmed", "amount")) {
				t.Fatalf("%v", at(a, "result", "range"))
			}
		}},
		{"Only the three biggest expenses of September", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-09", "to", "2026-09", "records", "true", "limit", "3"))
			_, n := d.txSum("expense", "2026-09-01", "2026-09-30", nil)
			if len(at(out, "result", "records").([]any)) != 3 || int(n64(at(out, "result", "more_records"))) != n-3 {
				t.Fatalf("%v more %v (of %d)", len(at(out, "result", "records").([]any)), at(out, "result", "more_records"), n)
			}
		}},

		// ---- Tier B: approved totals only ----
		{"With Money at Tier B, how may spending be answered?", func(t *testing.T) {
			setTier("money", "B")
			_, out := h.ask("pcu_mcp_claude", "status", nil)
			modes := map[string]any{}
			for _, m := range out["measures"].([]any) {
				modes[at(m, "id").(string)] = m
			}
			if at(modes["spend"], "mode") != "totals" || fmt.Sprint(at(modes["spend"], "groups")) != "[month category]" || at(modes["unusual"], "mode") != "unavailable" || at(modes["forecast"], "mode") != "unavailable" {
				t.Fatalf("spend %v unusual %v forecast %v", modes["spend"], modes["unusual"], modes["forecast"])
			}
			for _, c := range out["coverage"].([]any) {
				if at(c, "app") == "money" && len(at(c, "from").(string)) != 7 {
					t.Fatalf("Tier B coverage shows a day: %v", c)
				}
			}
		}},
		{"Spending from August to October, at Tier B", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-08", "to", "2026-10"))
			if code != 200 || out["mode"] != "totals" || !strings.Contains(out["view_url"].(string), "/ai/view?") || n64(at(out, "result", "total", "confirmed", "amount")) == 0 {
				t.Fatalf("%d %v", code, out)
			}
			noURLs(t, out["result"])
		}},
		{"Spending for 1–15 October, at Tier B (not a whole month)", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10-01", "to", "2026-10-15"))
			refused(t, code, out, "only whole months")
		}},
		{"Spending this month so far, at Tier B (not finished)", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-11", "to", "2026-11"))
			refused(t, code, out, "only finished months")
		}},
		{"Who did I pay most, at Tier B?", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "group", "payee"))
			refused(t, code, out, "cannot be split by payee")
		}},
		{"Groceries only, at Tier B (a filter)", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "filter", "category:Groceries"))
			refused(t, code, out, "takes no filter")
		}},
		{"List last month's payments, at Tier B", func(t *testing.T) {
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "records", "true"))
			refused(t, code, out, "never as single records")
		}},
		{"September by category at Tier B: the laptop alone is a group of one", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-09", "to", "2026-09", "group", "category"))
			g := groupsOf(out)
			if g["Electronics"] != nil || at(out, "result", "suppressed") == nil {
				t.Fatalf("a group of one is shown: %v", g["Electronics"])
			}
			var sum int64
			for _, r := range g {
				sum += n64(at(r, "confirmed", "amount"))
			}
			if sum != n64(at(out, "result", "total", "confirmed", "amount")) {
				t.Fatalf("the total is not the sum of the groups shown: %d vs %v", sum, at(out, "result", "total", "confirmed"))
			}
		}},
		{"The paired-query case: September's total minus September's categories", func(t *testing.T) {
			_, total := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-09", "to", "2026-09"))
			_, cats := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-09", "to", "2026-09", "group", "category"))
			var sum int64
			for _, r := range groupsOf(cats) {
				sum += n64(at(r, "confirmed", "amount"))
			}
			if diff := n64(at(total, "result", "total", "confirmed", "amount")) - sum; diff != 0 {
				t.Fatalf("two permitted totals differ by %d (the laptop is 134900)", diff)
			}
			// and two ranges differ by a whole month that passed on its own
			_, three := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-08", "to", "2026-10"))
			_, two := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-08", "to", "2026-09"))
			_, oct := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "to", "2026-10"))
			if n64(at(three, "result", "total", "confirmed", "amount"))-n64(at(two, "result", "total", "confirmed", "amount")) != n64(at(oct, "result", "total", "confirmed", "amount")) {
				t.Fatal("nested ranges differ by something other than a whole month")
			}
		}},
		{"Every Tier B question over the last year, two at a time (the paired-query check)", func(t *testing.T) {
			m, _ := ai.ByID("spend")
			var months []string
			for k := 12; k >= 1; k-- {
				months = append(months, aiDay.AddDate(0, -k, 0).Format("2006-01"))
			}
			pairs, err := ai.CheckPaired(m, spendFacts(), 5, aiDay, months)
			if err != nil || pairs == 0 {
				t.Fatalf("%d pairs: %v", pairs, err)
			}
			t.Logf("%d nested pairs of Tier B numbers checked", pairs)
		}},
		{"Groceries at Tier B: many records but one payee", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10", "group", "category"))
			if groupsOf(out)["Groceries"] != nil {
				t.Fatalf("one payee's total is shown: %v", groupsOf(out)["Groceries"])
			}
		}},
		{"The aggregate view the answer links to shows the same totals", func(t *testing.T) {
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-08", "to", "2026-10", "group", "category"))
			link, _ := url.Parse(out["view_url"].(string))
			code, view := h.do(ana, "GET", "/api/v1/ai/view?"+link.RawQuery, nil)
			if code != 200 || n64(at(view, "result", "total", "confirmed", "amount")) != n64(at(out, "result", "total", "confirmed", "amount")) || len(groupsOf(view)) != len(groupsOf(out)) {
				t.Fatalf("%d view %v answer %v", code, at(view, "result", "total"), at(out, "result", "total"))
			}
			noURLs(t, view["result"])
		}},
		{"Hours at Tier B: three clients are too few people for any group", func(t *testing.T) {
			setTier("invoicing", "B")
			setTier("time", "B")
			_, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "hours", "from", "2026-06", "to", "2026-10"))
			if out["mode"] != "totals" || n64(at(out, "result", "total", "confirmed", "minutes")) != 0 || at(out, "result", "suppressed") == nil {
				t.Fatalf("%v", out["result"])
			}
			setTier("invoicing", "")
			setTier("time", "")
		}},
		{"A connection allowed Tier A only asks about Tier B spending", func(t *testing.T) {
			if _, out := h.ask("pcu_mcp_codex", "status", nil); at(out, "connection", "allowed") != false {
				t.Fatal("codex allowed")
			}
			allow("c-codex", "A", 5, "garage", "calendar")
			code, out := h.ask("pcu_mcp_codex", "measure", qv("measure", "spend", "from", "2026-10"))
			refused(t, code, out, "not allowed to see")
			code, out = h.ask("pcu_mcp_codex", "measure", qv("measure", "events", "from", "2026-10"))
			if code != 200 || out["mode"] != "details" {
				t.Fatalf("%d %v", code, out)
			}
		}},
		{"Money loosens from B to A after the connection was allowed at B", func(t *testing.T) {
			allow("c-claude", "AB", 5) // allowed again while Money is B
			setTier("money", "")       // back to A: more than was allowed
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10"))
			refused(t, code, out, "asked again")
			_, set := h.do(ana, "GET", "/api/v1/ai", nil)
			if fmt.Sprint(at(set, "consents", "0", "stale")) != "[money]" && fmt.Sprint(at(set, "consents", "1", "stale")) != "[money]" {
				t.Fatalf("the person is not told: %v", set["consents"])
			}
			allow("c-claude", "AB", 5)
		}},
		{"Places at Tier C: spending reads it (the visit a payment was made at), and nothing of Places is described", func(t *testing.T) {
			setTier("places", "C")
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10"))
			refused(t, code, out, "Tier C")
			code, out = h.ask("pcu_mcp_claude", "measure", qv("measure", "visits", "from", "2026-10"))
			refused(t, code, out, "never goes to any AI model")
			if code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "car_cost", "from", "2026-09")); code != 200 {
				t.Fatalf("car costs do not read Places: %d %v", code, out)
			}
			// and the status never describes a Tier C app
			_, out = h.ask("pcu_mcp_claude", "status", nil)
			for _, c := range out["coverage"].([]any) {
				if at(c, "app") == "places" {
					t.Fatalf("a Tier C app is described: %v", c)
				}
			}
			setTier("places", "")
		}},
		{"The person withdraws the consent", func(t *testing.T) {
			if code, _ := h.do(ana, "DELETE", "/api/v1/ai/consents/c-claude", nil); code != 204 {
				t.Fatal(code)
			}
			code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "spend", "from", "2026-10"))
			refused(t, code, out, "has not allowed")
		}},
		{"What did the AI connections ask? (the person's log)", func(t *testing.T) {
			_, set := h.do(ana, "GET", "/api/v1/ai", nil)
			logs := set["log"].([]any)
			outcomes := map[string]int{}
			for _, l := range logs {
				outcomes[at(l, "outcome").(string)]++
				if at(l, "outcome") == "answered" && at(l, "detail") != nil {
					t.Fatalf("the log keeps an answer: %v", l)
				}
			}
			if outcomes["answered"] < 20 || outcomes["refused"] < 15 {
				t.Fatalf("log %v", outcomes)
			}
		}},
	}
	if len(set) != 50 {
		t.Fatalf("the test set has %d questions, not 50", len(set))
	}
	for i, q := range set {
		if !t.Run(fmt.Sprintf("%02d %s", i+1, q.q), q.run) {
			t.FailNow()
		}
	}
}

// Real data (not the demo): Tier A records link to their app, and a link
// switched off in Core answers nothing at once.
func TestAIRecordLinksAndRevocation(t *testing.T) {
	h, _ := aiHarness(t)
	ctx := context.Background()
	h.do(ana, "POST", "/api/v1/demo", map[string]any{"on": false})
	h.core.set(ana, "garage", true)
	h.core.set(ana, "money", true)
	h.apps.garage[ana] = []gRecord{{ID: 7, Vehicle: 1, Kind: "repair", Date: "2026-10-06", Desc: "Wiper motor", Cost: 8000, MoneyTx: 50}}
	h.apps.money[ana] = []mTx{{ID: 50, Date: "2026-10-06", Amount: 8000, Cat: 3, Source: "garage", Ext: "record:7", Desc: "Wiper"}, {ID: 51, Date: "2026-10-06", Amount: 8000, Cat: 3, Desc: "Car repair"}}
	h.pull(ana, "garage")
	h.pull(ana, "money")
	h.do(ana, "PUT", "/api/v1/ai", map[string]any{"enabled": true})
	h.ask("pcu_mcp_claude", "status", nil)
	h.do(ana, "POST", "/api/v1/ai/consents", map[string]any{"client_id": "c-claude", "provider": "Anthropic", "location": "outside", "tiers": "A", "apps": []string{"garage", "money"}})
	code, out := h.ask("pcu_mcp_claude", "measure", qv("measure", "car_cost", "from", "2026-10", "records", "true"))
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	for _, r := range at(out, "result", "records").([]any) {
		if u, _ := at(r, "url").(string); !strings.HasPrefix(u, "http") {
			t.Fatalf("a Tier A record without its link: %v", r)
		}
	}
	h.core.set(ana, "money", false)
	code, out = h.ask("pcu_mcp_claude", "measure", qv("measure", "car_cost", "from", "2026-10"))
	if code != 409 || !strings.Contains(out["error"].(string), "Pocket Money") {
		t.Fatalf("switched off, still answered: %d %v", code, out)
	}
	_ = ctx
}

// A restore brings back consents as old as the backup: AI is switched off
// until the person switches it on again.
func TestAIOffAfterRestore(t *testing.T) {
	h, _ := aiHarness(t)
	h.do(ana, "PUT", "/api/v1/ai", map[string]any{"enabled": true})
	if err := os.WriteFile(h.cfg.DataDir+"/RESTORED", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !h.s.restoreCheck(context.Background()) {
		t.Fatal("restore not noticed")
	}
	if _, out := h.do(ana, "GET", "/api/v1/ai", nil); out["enabled"] != false {
		t.Fatal("AI still on after a restore")
	}
}

// Allowed while AI is still off: refused, but not listed as waiting again.
func TestAIAllowedWhileOff(t *testing.T) {
	h, _ := aiHarness(t)
	h.ask("pcu_mcp_claude", "status", nil)
	if code, out := h.do(ana, "POST", "/api/v1/ai/consents", map[string]any{"client_id": "c-claude", "provider": "Anthropic", "location": "outside", "tiers": "A", "apps": []string{"money"}}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if _, out := h.ask("pcu_mcp_claude", "status", nil); out["ai"] != "off" || at(out, "connection", "allowed") != false {
		t.Fatalf("answered while off: %v", out)
	}
	if _, set := h.do(ana, "GET", "/api/v1/ai", nil); len(set["pending"].([]any)) != 0 || len(set["consents"].([]any)) != 1 {
		t.Fatalf("an allowed connection waits again: %v", set["pending"])
	}
	h.do(ana, "PUT", "/api/v1/ai", map[string]any{"enabled": true})
	if _, out := h.ask("pcu_mcp_claude", "status", nil); out["ai"] != "on" || at(out, "connection", "allowed") != true {
		t.Fatalf("%v", out)
	}
}
