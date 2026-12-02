package server

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Day types for Pocket Flows: nothing before approval, Tier A apps only,
// the type worked out from the approved apps alone, one event on the bus
// with the person's address, and a link switched off says the events
// cannot be taken back.
func TestDayTypesOutput(t *testing.T) {
	h := newHarness(t)
	h.s.now = func() time.Time { return aiDay }
	u := h.person(ana)
	ctx := context.Background()
	if err := h.s.seedDemo(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	_, out := h.do(ana, "GET", "/api/v1/outputs/flows", nil)
	if out["output"] != nil || out["topic"] != "insights.day_type" {
		t.Fatalf("before approval: %v", out)
	}
	if code, _ := h.do(ana, "POST", "/api/v1/outputs/flows/send", nil); code != 409 {
		t.Fatalf("sent without approval: %d", code)
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/outputs/flows", map[string]any{"apps": []string{"health"}, "time": "21:00"}); code != 400 {
		t.Fatalf("approved Health (Tier C): %d", code)
	}
	if code, out := h.do(ana, "PUT", "/api/v1/outputs/flows", map[string]any{"apps": []string{"calendar", "time", "money", "invoicing"}, "time": "21:00"}); code != 200 {
		t.Fatalf("approve: %d %v", code, out)
	}
	_, rec := h.do(ana, "POST", "/api/v1/outputs/flows/send", nil)
	if rec["state"] != "sent" || len(h.core.events) != 1 {
		t.Fatalf("send: %v (%d events)", rec, len(h.core.events))
	}
	ev := h.core.events[0]
	if ev.Topic != "insights.day_type" || ev.Payload["user_email"] != ana || ev.Payload["date"] != aiDay.AddDate(0, 0, -1).Format("2006-01-02") || ev.Payload["type"] == "" {
		t.Fatalf("event: %+v", ev)
	}
	for _, a := range ev.Payload["apps"].([]string) {
		if a != "calendar" && a != "time" && a != "money" && a != "invoicing" {
			t.Fatalf("an app that was not approved shaped the day type: %v", ev.Payload["apps"])
		}
	}
	// Calendar at Tier B: it no longer shapes what Flows hears
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "calendar", "tier": "B"})
	h.do(ana, "POST", "/api/v1/outputs/flows/send", nil)
	last := h.core.events[len(h.core.events)-1]
	if strings.Contains(strings.Join(last.Payload["apps"].([]string), ","), "calendar") {
		t.Fatalf("a Tier B app shaped the day type: %v", last.Payload)
	}
	// a link switched off lists the day types it shaped
	if got := h.s.sentElsewhere(ctx, u.ID, "money"); !strings.Contains(got, "cannot be taken back") {
		t.Fatalf("revocation notice: %s", got)
	}
}
