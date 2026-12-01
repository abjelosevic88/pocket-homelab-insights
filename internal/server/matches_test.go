package server

import (
	"context"
	"strings"
	"testing"
)

// The demo person paid at places they keep in Pocket Places (a shared id:
// visit ↔ payment), has calendar events at some of them, and a garage the
// calendar names. Places, payees and calendar locations are matched; sure
// pairs are linked at once, the rest wait for the person, and the
// decisions survive a rebuild.
func TestMatchesDemo(t *testing.T) {
	h := newHarness(t)
	ana := "ana@example.com"
	u := h.person(ana)
	if err := h.s.seedDemo(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	code, out := h.do(ana, "GET", "/api/v1/matches", nil)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	classes := out["classes"].([]any)
	var place map[string]any
	for _, c := range classes {
		if c.(map[string]any)["class"] == "place" {
			place = c.(map[string]any)
		}
	}
	if place == nil || place["available"] != true {
		t.Fatalf("place class %v", out)
	}
	find := func(list []any, a, b string) map[string]any {
		for _, x := range list {
			it := x.(map[string]any)
			an, bn := it["a"].(map[string]any)["name"], it["b"].(map[string]any)["name"]
			if (an == a && bn == b) || (an == b && bn == a) {
				return it
			}
		}
		return nil
	}
	// Dveri: the Places place and the Money payee share an id (the
	// anniversary dinner was paid there): linked at once
	linked := place["linked"].([]any)
	dv := find(linked, "Dveri", "Dveri")
	if dv == nil || dv["sure"] != true || !strings.Contains(dv["reason"].(string), "shared id") {
		t.Fatalf("Dveri not linked by its shared id: %v", linked)
	}
	// the calendar's "Dveri" has no id in common: it waits for the person
	pending := place["pending"].([]any)
	var cal map[string]any
	for _, x := range pending {
		it := x.(map[string]any)
		if (it["a"].(map[string]any)["app"] == "calendar" || it["b"].(map[string]any)["app"] == "calendar") &&
			(it["a"].(map[string]any)["name"] == "Dveri" || it["b"].(map[string]any)["name"] == "Dveri") {
			cal = it
		}
	}
	if cal == nil {
		t.Fatalf("calendar Dveri not pending: %v", pending)
	}
	// an entity spans Places and Money, with a link to the original
	ents := place["entities"].([]any)
	if len(ents) == 0 {
		t.Fatal("no entities")
	}
	n0 := len(pending)

	// the person confirms the calendar one: it joins the entity
	if code, out := h.do(ana, "PUT", "/api/v1/matches", map[string]any{"pair": cal["pair"], "outcome": "same"}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	// and says the automatic Places ↔ Money link is wrong
	if code, out := h.do(ana, "PUT", "/api/v1/matches", map[string]any{"pair": dv["pair"], "outcome": "separate"}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	// a pair that is not among the matches is refused
	if code, _ := h.do(ana, "PUT", "/api/v1/matches", map[string]any{"pair": "match:place:x/y|z/w", "outcome": "same"}); code != 404 {
		t.Fatalf("unknown pair: %d", code)
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/matches", map[string]any{"pair": "garage:1|money:2", "outcome": "same"}); code != 400 {
		t.Fatalf("bad pair: %d", code)
	}
	_, out = h.do(ana, "GET", "/api/v1/matches?class=place", nil)
	place = out["classes"].([]any)[0].(map[string]any)
	if len(place["pending"].([]any)) != n0-1 {
		t.Fatalf("pending %d → %d", n0, len(place["pending"].([]any)))
	}
	if find(place["rejected"].([]any), "Dveri", "Dveri") == nil {
		t.Fatal("the rejected link is not listed as kept apart")
	}
	// a rebuild (the models dropped) applies the decisions again
	h.s.dropModels(context.Background(), u.ID)
	_, out2 := h.do(ana, "GET", "/api/v1/matches?class=place", nil)
	p2 := out2["classes"].([]any)[0].(map[string]any)
	if len(p2["pending"].([]any)) != n0-1 || find(p2["rejected"].([]any), "Dveri", "Dveri") == nil {
		t.Fatalf("decisions lost on rebuild: %v", p2)
	}
	// another person sees none of it
	h.person("bob@example.com")
	_, ob := h.do("bob@example.com", "GET", "/api/v1/matches?class=place", nil)
	if pb := ob["classes"].([]any)[0].(map[string]any); len(pb["pending"].([]any))+len(pb["linked"].([]any)) != 0 {
		t.Fatalf("bob sees matches: %v", pb)
	}
}
