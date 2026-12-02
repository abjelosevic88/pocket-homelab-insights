package server

import (
	"strings"
	"testing"
)

// Self-experiments: kept per person, checked, compared over the daily step
// at request time, with the tier of the outcome's app.
func TestExperiments(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)

	for _, bad := range []map[string]string{
		{"name": "x", "outcome": "nope", "start": "2026-03-01", "end": "2026-03-10"},
		{"name": "", "outcome": "spent", "start": "2026-03-01", "end": "2026-03-10"},
		{"name": "x", "outcome": "spent", "start": "2026-03-10", "end": "2026-03-01"},
		{"name": "x", "outcome": "spent", "mode": "sometimes", "start": "2026-03-01", "end": "2026-03-10"},
	} {
		if code, out := h.do(ana, "POST", "/api/v1/experiments", bad); code != 400 {
			t.Fatalf("not refused: %v: %d %v", bad, code, out)
		}
	}
	code, out := h.do(ana, "POST", "/api/v1/experiments", map[string]string{"name": "No takeaway", "change": "Cook at home", "outcome": "spent", "start": "2026-03-04", "end": "2026-03-10"})
	if code != 201 || num(out["id"]) == 0 || out["mode"] != "range" {
		t.Fatalf("create: %d %v", code, out)
	}
	id := itoa(int(num(out["id"])))

	code, out = h.do(ana, "GET", "/api/v1/experiments", nil)
	if code != 200 || out["available"] != true {
		t.Fatalf("list: %d %v", code, out)
	}
	list := out["experiments"].([]any)
	if len(list) != 1 {
		t.Fatalf("%v", list)
	}
	e := list[0].(map[string]any)
	res, _ := e["result"].(map[string]any)
	if e["tier"] != "A" || e["linked"] != true || res == nil {
		t.Fatalf("%v", e)
	}
	ov := res["overall"].(map[string]any)
	// Money's two expenses fall on one experiment day: too few days to compare
	if ov["enough"] != false || num(ov["n_exp"]) != 1 || !strings.HasPrefix(ov["say"].(string), "Too few days") {
		t.Fatalf("%v", ov)
	}
	if ov["mean_exp"].(float64) != 160 {
		t.Fatalf("spent that day: %v", ov["mean_exp"])
	}
	// the outcome's app sets the tier
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "money", "tier": "C"})
	_, out = h.do(ana, "GET", "/api/v1/experiments", nil)
	if e := out["experiments"].([]any)[0].(map[string]any); e["tier"] != "C" {
		t.Fatalf("%v", e["tier"])
	}

	// changed, then someone else cannot touch it
	code, out = h.do(ana, "PUT", "/api/v1/experiments/"+id, map[string]string{"name": "No takeaway", "outcome": "spent", "mode": "alternate", "start": "2026-03-01", "end": "2026-03-20"})
	if code != 200 || out["mode"] != "alternate" {
		t.Fatalf("save: %d %v", code, out)
	}
	bob := "bob@example.com"
	h.person(bob)
	if code, _ := h.do(bob, "DELETE", "/api/v1/experiments/"+id, nil); code != 404 {
		t.Fatalf("bob deleted ana's experiment: %d", code)
	}
	if _, out := h.do(bob, "GET", "/api/v1/experiments", nil); len(out["experiments"].([]any)) != 0 {
		t.Fatalf("bob sees %v", out["experiments"])
	}
	if code, _ := h.do(ana, "DELETE", "/api/v1/experiments/"+id, nil); code != 200 {
		t.Fatal(code)
	}
	if _, out := h.do(ana, "GET", "/api/v1/experiments", nil); len(out["experiments"].([]any)) != 0 {
		t.Fatalf("%v", out["experiments"])
	}
}
