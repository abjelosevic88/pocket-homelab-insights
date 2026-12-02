package wide_test

import (
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// Which fixes last, with rows of the test's own (the newest Home or Garage
// record, an upkeep visit on 2026-07-01, is "now"):
//
//	the boiler (Home thing 1): repaired 01-01 (50.00), again 01-31 (no
//	  cost in Home; its Money payment 40.00) → did not hold (30 days);
//	  again 06-01 (30.00 in Home, and a Money payment of 99.99 that is not
//	  added) → the 01-31 fix held 121 days; the last is 30 days old → too
//	  soon to say. Thing: 3 repairs, 120.00, did not hold.
//	the car: "Front brake pads replaced" 02-01, "Replaced front brake pads"
//	  03-01 → did not hold (28 days); "Wiper motor" 03-05 is another thing,
//	  holding so far (118 days)
//	a task "Boiler repair: call the plumber" a day after the first fix → shown with it
func TestFixesLastRules(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	empty(t, conn, "home_log", "home_things", "garage_costs", "money_transactions", "tasks_tasks")
	exec(t, conn, `INSERT INTO home_log (app, record_id, date, path, title, kind, home_id, home, thing_id, thing, cost, currency, money_tx_id) VALUES
  ('home','record:1','2026-01-01','/log/1','Boiler repair','repair',1,'House',1,'Boiler',5000,'EUR',NULL),
  ('home','record:2','2026-01-31','/log/2','Boiler leaking again','repair',1,'House',1,'Boiler',0,'EUR',10),
  ('home','record:3','2026-06-01','/log/3','New boiler valve','repair',1,'House',1,'Boiler',3000,'EUR',11),
  ('home','record:4','2026-07-01','/log/4','Yearly service','maintenance',1,'House',1,'Boiler',8000,'EUR',NULL)`)
	exec(t, conn, `INSERT INTO home_things (app, record_id, path, name) VALUES ('home','thing:1','/things/1','Boiler')`)
	exec(t, conn, `INSERT INTO money_transactions (app, record_id, date, path, kind, amount, currency, payee) VALUES
  ('money','tx:10','2026-01-31','/tx/10','expense',4000,'EUR','Plumber'),
  ('money','tx:11','2026-06-01','/tx/11','expense',9999,'EUR','Plumber')`)
	exec(t, conn, `INSERT INTO garage_costs (app, record_id, date, path, kind, vehicle_id, vehicle, title, amount, currency, money_tx_id) VALUES
  ('garage','record:21','2026-02-01','/vehicles/1/service','repair',1,'Octavia','Front brake pads replaced',12000,'EUR',0),
  ('garage','record:22','2026-03-01','/vehicles/1/service','repair',1,'Octavia','Replaced front brake pads',11000,'EUR',0),
  ('garage','record:23','2026-03-05','/vehicles/1/service','repair',1,'Octavia','Wiper motor',9000,'EUR',0),
  ('garage','fuel:1','2026-03-06','/vehicles/1/fuel','fuel',1,'Octavia','Fill-up',6000,'EUR',0)`)
	exec(t, conn, `INSERT INTO tasks_tasks (app, record_id, date, path, title, status) VALUES
  ('tasks','task:1','2026-01-02','/list/1?task=1','Boiler repair: call the plumber','done'),
  ('tasks','task:2','2026-05-01','/list/1?task=2','Buy flowers','open')`)

	rows := rerun(t, conn, "fixes-last")
	got := byKey(rows, "key")
	boiler := got["home:thing:1"]
	if boiler == nil || wide.I(boiler["repairs"]) != 3 || wide.I(boiler["cost"]) != 12000 || boiler["held"] != "no" ||
		!strings.Contains(wide.Str(boiler["verdict"]), "within 90 days") || wide.I(boiler["held_days"]) != 30 || boiler["path"] != "/things/1" {
		t.Fatalf("boiler: %v", boiler)
	}
	if wide.I(boiler["median_days"]) != 76 { // gaps 30 and 121
		t.Errorf("boiler median %v", boiler["median_days"])
	}
	r1, r2, r3 := got["home/record:1"], got["home/record:2"], got["home/record:3"]
	if r1["held"] != "no" || wide.I(r1["held_days"]) != 30 || r2["held"] != "yes" || wide.I(r2["held_days"]) != 121 || r3["held"] != "soon" {
		t.Errorf("boiler repairs: %v / %v / %v", r1, r2, r3)
	}
	if wide.I(r2["cost"]) != 4000 || wide.I(r3["cost"]) != 3000 {
		t.Errorf("costs: %v %v (Money only when Home has none, never both)", r2["cost"], r3["cost"])
	}
	refs := func(r map[string]any) string {
		var s []string
		for _, x := range r["refs"].([]any) {
			s = append(s, wide.Str(x))
		}
		return strings.Join(s, " ; ")
	}
	if !strings.Contains(refs(r1), "tasks|/list/1?task=1|") || strings.Contains(refs(r1), "flowers") || !strings.Contains(refs(r2), "money|/tx/10|") || strings.Contains(refs(r3), "money|") {
		t.Errorf("refs: %s / %s / %s", refs(r1), refs(r2), refs(r3))
	}
	brakes, wiper := got["garage:vehicle:1#1"], got["garage:vehicle:1#2"]
	if brakes == nil || wide.I(brakes["repairs"]) != 2 || brakes["held"] != "no" || wide.I(brakes["cost"]) != 23000 {
		t.Errorf("brakes: %v", brakes)
	}
	if wiper == nil || wide.I(wiper["repairs"]) != 1 || wiper["held"] != "yes" || wide.I(wiper["held_days"]) != 118 {
		t.Errorf("wiper: %v", wiper)
	}
	if n := len(rows); n != 3+6 {
		t.Errorf("%d rows", n)
	}

	// the person's own window: 20 days → the boiler's 30-day repeat held
	exec(t, conn, `INSERT INTO state_meta VALUES ('wide.fixes-last.days', '20')`)
	got = byKey(rerun(t, conn, "fixes-last"), "key")
	if got["home/record:1"]["held"] != "yes" || got["home:thing:1"]["held"] != "yes" {
		t.Errorf("with 20 days: %v", got["home:thing:1"])
	}
}
