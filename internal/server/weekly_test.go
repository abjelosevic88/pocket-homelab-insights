package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func (f *fakeCore) noteCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.notes)
}

func (f *fakeCore) lastNote() (title, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, in := range f.notes {
		if len(in.Text) > n || title == "" {
			title, text = in.Title, in.Text
			n = len(in.Text)
		}
	}
	return
}

var allApps = []string{"garage", "money", "time", "invoicing", "calendar", "places", "weather"}

// The weekly review: off until approved, approved per destination,
// schedule and apps; Tier A only; sent on its day once, retried, skipped
// when Notes' link is off.
func TestWeeklyReview(t *testing.T) {
	h := newHarness(t)
	clock := aiDay // Friday 20 November 2026
	h.s.now = func() time.Time { return clock }
	u := h.person(ana)
	if err := h.s.seedDemo(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// nothing approved: nothing is sent, and the link to Notes is off
	_, out := h.do(ana, "GET", "/api/v1/weekly", nil)
	if out["output"] != nil || at(out, "destination", "on") != false {
		t.Fatalf("before approval: %v", out)
	}
	if code, _ := h.do(ana, "POST", "/api/v1/weekly/send", nil); code != 409 {
		t.Fatalf("sent without approval: %d", code)
	}

	// the preview: every Tier A app, the measures as Insights counts them
	_, pv := h.do(ana, "GET", "/api/v1/weekly/preview?end=2026-11-20", nil)
	md, _ := pv["markdown"].(string)
	if pv["title"] != "Weekly review · 14–20 Nov 2026" || !strings.Contains(md, "## Money") || !strings.Contains(md, "Spent **") || !strings.Contains(md, "## Data quality") {
		t.Fatalf("preview:\n%v\n%s", pv["title"], md)
	}
	if !strings.Contains(strings.Join(toStrings(pv["apps"]), ","), "money") || pv["tier"] != "A" {
		t.Fatalf("preview apps %v tier %v", pv["apps"], pv["tier"])
	}

	// approve: Sunday 18:00, every app
	code, o := h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "sun", "time": "18:00", "apps": allApps})
	if code != 200 {
		t.Fatalf("approve: %d %v", code, o)
	}
	next, _ := time.Parse(time.RFC3339, o["next_at"].(string))
	if want := time.Date(2026, 11, 22, 18, 0, 0, 0, time.Local); !next.Equal(want) {
		t.Fatalf("next %v, want %v", next, want)
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "someday", "time": "18:00", "apps": allApps}); code != 400 {
		t.Fatal("a bad schedule was accepted")
	}

	// Notes' link off: skipped, nothing written
	if code, out := h.do(ana, "POST", "/api/v1/weekly/send", nil); code != 409 || at(out, "send", "state") != "skipped" {
		t.Fatalf("link off: %d %v", code, out)
	}
	h.core.set(ana, destNotes, true)
	code, out = h.do(ana, "POST", "/api/v1/weekly/send", nil)
	if code != 200 || at(out, "send", "state") != "sent" || at(out, "send", "url") != "https://notes.test/notes/1" {
		t.Fatalf("send: %d %v", code, out)
	}
	if title, text := h.core.lastNote(); title != "Weekly review · 14–20 Nov 2026" || !strings.HasPrefix(text, "# Weekly review") {
		t.Fatalf("note: %q\n%s", title, text)
	}

	// Money at Tier C: neither it nor anything built from it is written
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "money", "tier": "C"})
	_, pv = h.do(ana, "GET", "/api/v1/weekly/preview?end=2026-11-20", nil)
	md = pv["markdown"].(string)
	if strings.Contains(md, "## Money") || strings.Contains(md, "Spent") || strings.Contains(md, "## Car costs") || strings.Contains(md, "Unusual") {
		t.Fatalf("Tier C money in the note:\n%s", md)
	}
	if !strings.Contains(md, "Pocket Money (Tier C") {
		t.Fatalf("the note does not say Money was left out:\n%s", md)
	}
	for _, a := range toStrings(pv["apps"]) {
		if a == "money" {
			t.Fatal("money among the apps the note carries")
		}
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "sun", "time": "18:00", "apps": allApps}); code != 400 {
		t.Fatal("a Tier C app was approved for Notes")
	}
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "money", "tier": "A"})

	// a narrower approval: Calendar is out, and says why; so is what reads it
	h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "sun", "time": "18:00", "apps": []string{"garage", "money", "places"}})
	_, pv = h.do(ana, "GET", "/api/v1/weekly/preview?end=2026-11-20", nil)
	md = pv["markdown"].(string)
	if strings.Contains(md, "Calendar:") || !strings.Contains(md, "Pocket Calendar (not in what you approved") || !strings.Contains(md, "## Money") ||
		strings.Contains(md, "## Unusual") || !strings.Contains(md, "Unusual spending (it also reads Pocket Calendar and Pocket Weather") {
		t.Fatalf("narrow approval:\n%s", md)
	}
	// Money's table also reads Places: without Places, no Money section, and the note says why
	h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "sun", "time": "18:00", "apps": []string{"garage", "money"}})
	_, pv = h.do(ana, "GET", "/api/v1/weekly/preview?end=2026-11-20", nil)
	md = pv["markdown"].(string)
	if strings.Contains(md, "## Money") || !strings.Contains(md, "Spending (it also reads Pocket Places") {
		t.Fatalf("money without places:\n%s", md)
	}
	h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "sun", "time": "18:00", "apps": allApps})

	// on its day: sent once for that week
	before := h.core.noteCount()
	clock = time.Date(2026, 11, 22, 18, 1, 0, 0, time.Local)
	h.s.runOutputs(ctx)
	h.s.runOutputs(ctx)
	if h.core.noteCount() != before+1 {
		t.Fatalf("scheduled: %d notes, want %d", h.core.noteCount(), before+1)
	}
	if done, _ := h.st.SentFor(ctx, u.ID, num(o["id"]), "2026-11-22"); !done {
		t.Fatal("the scheduled send is not logged for its week")
	}
	if title, _ := h.core.lastNote(); title == "" {
		t.Fatal("no title")
	}

	// a week later, Notes' link off: skipped, with a notice
	h.core.set(ana, destNotes, false)
	clock = time.Date(2026, 11, 29, 18, 5, 0, 0, time.Local)
	h.s.runOutputs(ctx)
	notices, _ := h.st.ListNotices(ctx, u.ID, 5)
	if len(notices) == 0 || !strings.Contains(notices[0].Text, "not written into Pocket Notes") {
		t.Fatalf("notice: %+v", notices)
	}

	// a failure is tried again for the same week
	h.core.set(ana, destNotes, true)
	h.core.mu.Lock()
	h.core.notesErr = errors.New("notes storage is busy")
	h.core.mu.Unlock()
	clock = time.Date(2026, 12, 6, 18, 1, 0, 0, time.Local)
	n := h.core.noteCount()
	h.s.runOutputs(ctx)
	h.core.mu.Lock()
	h.core.notesErr = nil
	h.core.mu.Unlock()
	clock = clock.Add(20 * time.Minute)
	h.s.runOutputs(ctx) // not due yet (30 minutes)
	if h.core.noteCount() != n {
		t.Fatal("retried too soon")
	}
	clock = clock.Add(15 * time.Minute)
	h.s.runOutputs(ctx)
	if h.core.noteCount() != n+1 {
		t.Fatal("not retried")
	}
	if done, _ := h.st.SentFor(ctx, u.ID, num(o["id"]), "2026-12-06"); !done {
		t.Fatal("the retry is not logged for the week it was due")
	}

	// switched off: kept approved, nothing sent; withdrawn: gone
	h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"enabled": false})
	clock = time.Date(2026, 12, 13, 18, 1, 0, 0, time.Local)
	n = h.core.noteCount()
	h.s.runOutputs(ctx)
	if h.core.noteCount() != n {
		t.Fatal("sent while switched off")
	}
	h.do(ana, "DELETE", "/api/v1/weekly", nil)
	if _, out := h.do(ana, "GET", "/api/v1/weekly", nil); out["output"] != nil || len(out["sends"].([]any)) == 0 {
		t.Fatalf("after withdrawing: %v", out)
	}
}

// A link switched off lists the notes Insights wrote with its data.
func TestRevokeListsSentNotes(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)
	h.core.set(ana, destNotes, true)
	if code, out := h.do(ana, "PUT", "/api/v1/weekly", map[string]any{"day": "sun", "time": "18:00", "apps": []string{"garage", "money"}}); code != 200 {
		t.Fatalf("approve: %v", out)
	}
	code, out := h.do(ana, "POST", "/api/v1/weekly/send", nil)
	if code != 200 {
		t.Fatalf("send: %d %v", code, out)
	}
	h.core.set(ana, "money", false)
	h.view(ana)
	notices, _ := h.st.ListNotices(context.Background(), h.user[ana].ID, 5)
	found := false
	for _, n := range notices {
		if n.Kind == "revoked" && strings.Contains(n.Text, "Weekly review") && strings.Contains(n.Text, "https://notes.test/notes/1") && strings.Contains(n.Text, "Pocket Notes") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the revocation notice does not list the note: %+v", notices)
	}
	// Garage's link off: the note carried Garage data too
	h.core.set(ana, "garage", false)
	h.view(ana)
	notices, _ = h.st.ListNotices(context.Background(), h.user[ana].ID, 1)
	if !strings.Contains(notices[0].Text, "https://notes.test/notes/1") {
		t.Fatalf("garage: %+v", notices[0])
	}
}

// The data quality loop: the cleanup picks what waits, the field worth
// logging is the one with the most effect, decisions are counted.
func TestQualityLoop(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	h.apps.mu.Lock()
	h.apps.money[ana] = append(h.apps.money[ana],
		mTx{ID: 346, Date: "2026-03-04", Amount: 8000, Cat: 3, Desc: "Car repair"}, // the same day and amount as the Garage repair
		mTx{ID: 500, Date: store0(-10), Amount: 2000, Cat: 0, Desc: "Shop"},
		mTx{ID: 501, Date: store0(-20), Amount: 3000, Cat: 0, Desc: "Market"},
		mTx{ID: 502, Date: store0(-30), Amount: 1500, Cat: 0, Desc: "Kiosk"},
		mTx{ID: 503, Date: store0(-40), Amount: 1000, Cat: 1, Desc: "Groceries"},
	)
	h.apps.mu.Unlock()
	pullBoth(t, h, ana)
	code, q := h.do(ana, "GET", "/api/v1/quality", nil)
	if code != 200 {
		t.Fatalf("quality: %d %v", code, q)
	}
	// waiting: the Garage repair and the unlinked car expense (car), and the
	// payments the same day, amount and payee inside Money (money)
	cl := q["cleanup"].([]any)
	var car map[string]any
	for _, c := range cl {
		if m := c.(map[string]any); m["kind"] == "car" {
			car = m
		}
	}
	if len(cl) != 3 || car == nil || num(car["amount"]) != 8000 || num(q["waiting"]) != 3 {
		t.Fatalf("cleanup: %v", q)
	}
	if at(q, "field", "id") != "money_category" || num(at(q, "field", "missing")) != 3 {
		t.Fatalf("field: %v", q["field"])
	}
	// decided: out of the cleanup, counted as reviewed this week
	key := car["key"].(string)
	if code, out := h.do(ana, "PUT", "/api/v1/views/car-costs/review", map[string]string{"pair": key, "outcome": "separate"}); code != 200 {
		t.Fatalf("decide: %v", out)
	}
	// (the unlinked car expense was also a possible duplicate inside Money:
	// deciding one decides both)
	_, q = h.do(ana, "GET", "/api/v1/quality", nil)
	if len(q["cleanup"].([]any)) != 1 || num(q["resolved"]) != 1 {
		t.Fatalf("after deciding: %v", q)
	}
}

func store0(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") }

func toStrings(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
