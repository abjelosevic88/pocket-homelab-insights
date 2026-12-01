package server

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func tableNames(out map[string]any) map[string]map[string]any {
	names := map[string]map[string]any{}
	for _, t := range out["tables"].([]any) {
		m := t.(map[string]any)
		names[m["name"].(string)] = m
	}
	return names
}

// Notebooks: SQL on the server in the person's own sandbox, results with
// their tier, a link switched off gone from the next cell, another person's
// data out of reach.
func TestNotebooks(t *testing.T) {
	h := newHarness(t)
	seedCar(h, ana)
	pullBoth(t, h, ana)

	// the tables: Garage and Money, clean and joined, each with its tier
	code, out := h.do(ana, "GET", "/api/v1/notebooks/tables", nil)
	if code != 200 || out["available"] != true {
		t.Fatalf("tables: %d %v", code, out)
	}
	names := tableNames(out)
	for _, want := range []string{"garage_costs", "money_transactions", "money_flow", "links_car", "timeline", "app_garage"} {
		if names[want] == nil {
			t.Fatalf("no %s in %v", want, names)
		}
	}
	for _, not := range []string{"time_entries", "work_sessions", "calendar_events", "app_time", "state_meta"} {
		if names[not] != nil {
			t.Fatalf("%s is in the notebook database although its app is not linked", not)
		}
	}
	if names["money_flow"]["tier"] != "A" || names["money_flow"]["layer"] != "joined" || num(names["money_flow"]["rows"]) != 2 {
		t.Fatalf("money_flow: %v", names["money_flow"])
	}

	// a query: rows, columns, tier, the apps it read
	code, out = h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT kind, sum(amount_home) AS total FROM money_flow GROUP BY kind"})
	if code != 200 || len(out["rows"].([]any)) != 1 || out["tier"] != "A" {
		t.Fatalf("query: %d %v", code, out)
	}
	if apps := out["apps"].([]any); len(apps) != 1 || apps[0] != "money" {
		t.Fatalf("apps: %v", out["apps"])
	}
	// the tier travels: Money at Tier C makes the result Tier C
	if code, _ := h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "money", "tier": "C"}); code != 200 {
		t.Fatal(code)
	}
	_, out = h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT count(*) FROM garage_costs JOIN links_car ON from_id = record_id"})
	if out["tier"] != "C" {
		t.Fatalf("links_car reads Money: tier %v", out["tier"])
	}
	_, out = h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT count(*) FROM garage_costs"})
	if out["tier"] != "A" {
		t.Fatalf("garage only: tier %v", out["tier"])
	}
	// a table function could read anything: the strictest tier
	_, out = h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT * FROM query_table('garage_costs')"})
	if out["tier"] != "C" || at(out, "reads", "all") != true {
		t.Fatalf("query_table: %v %v", out["tier"], out["reads"])
	}
	h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "money", "tier": "A"})

	// refused: anything but one SELECT, files, another person's folder
	for _, q := range []string{"DELETE FROM money_flow", "SELECT * FROM read_parquet('" + h.cfg.LakeDir + "/*/*/*/*.parquet')", "ATTACH '" + h.dir + "/t.db' AS x (TYPE sqlite)", "SET enable_external_access = true", "SELECT 1; SELECT 2"} {
		if code, out := h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": q}); code != 400 {
			t.Fatalf("not refused: %s: %d %v", q, code, out)
		}
	}

	// a notebook is kept; an example is made of the tables the person has
	code, nb := h.do(ana, "POST", "/api/v1/notebooks", map[string]any{"example": true})
	if code != 201 || nb["title"] != "Spending by month" || len(nb["cells"].([]any)) != 5 {
		t.Fatalf("example: %d %v", code, nb)
	}
	id := num(nb["id"])
	for _, c := range nb["cells"].([]any) {
		m := c.(map[string]any)
		if m["type"] != "sql" {
			continue
		}
		if code, out := h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": m["source"].(string)}); code != 200 {
			t.Fatalf("the example's SQL does not run: %v", out)
		}
	}
	path := "/api/v1/notebooks/" + strconv.FormatInt(id, 10)
	if code, out := h.do(ana, "PUT", path, map[string]any{"pinned": true, "title": "Mine"}); code != 200 || out["pinned"] != true || len(out["cells"].([]any)) != 5 {
		t.Fatalf("save: %d %v", code, out)
	}
	if code, _ := h.do(ana, "PUT", path, map[string]any{"cells": []map[string]any{{"id": "c", "type": "chart", "chart": map[string]string{"cell": "nope"}}}}); code != 400 {
		t.Fatalf("a chart of a missing cell was accepted: %d", code)
	}
	// another person sees neither the notebook nor Ana's tables
	h.person("bo@example.com")
	if code, _ := h.do("bo@example.com", "GET", path, nil); code != 404 {
		t.Fatalf("Bo opened Ana's notebook: %d", code)
	}
	_, bo := h.do("bo@example.com", "GET", "/api/v1/notebooks/tables", nil)
	if bo["available"] != false {
		t.Fatalf("Bo has notebook tables without any data: %v", bo)
	}
	if code, _ := h.do("bo@example.com", "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT * FROM money_flow"}); code != 409 {
		t.Fatalf("Bo ran SQL with no data of his own: %d", code)
	}

	// Money's link switched off: its tables are gone from the next cell
	h.core.set(ana, "money", false)
	if code, out := h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT count(*) FROM money_flow"}); code != 400 || !strings.Contains(out["error"].(string), "money_flow") {
		t.Fatalf("money_flow after the link went off: %d %v", code, out)
	}
	_, out = h.do(ana, "GET", "/api/v1/notebooks/tables", nil)
	names = tableNames(out)
	if names["money_transactions"] != nil || names["money_flow"] != nil || names["garage_costs"] == nil {
		t.Fatalf("tables after Money went off: %v", names)
	}
	// the notebook itself (the person's own SQL) stays
	if code, _ := h.do(ana, "GET", path, nil); code != 200 {
		t.Fatal("the notebook went with the link")
	}
	if code, _ := h.do(ana, "DELETE", path, nil); code != 200 {
		t.Fatal("delete")
	}
}

func TestNotebookOnDemoData(t *testing.T) {
	h := newHarness(t)
	u := h.person(ana)
	if err := h.s.seedDemo(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	_, out := h.do(ana, "GET", "/api/v1/notebooks/tables", nil)
	names := tableNames(out)
	for _, want := range []string{"work_sessions", "invoices_base", "day_context", "calendar_events", "weather_days"} {
		if names[want] == nil {
			t.Fatalf("demo: no %s", want)
		}
	}
	code, out := h.do(ana, "POST", "/api/v1/notebooks/query", map[string]string{"sql": "SELECT count(*) AS n FROM work_sessions WHERE left_out = ''"})
	if code != 200 || num(at(out, "rows", "0", "0")) == 0 {
		t.Fatalf("demo sessions: %d %v", code, out)
	}
}
