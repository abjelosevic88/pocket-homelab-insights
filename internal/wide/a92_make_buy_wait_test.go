package wide_test

import (
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// Make, buy or wait with rows of the test's own:
//
//	"Phone stand" 15.00, printed before: 1.20 for 2 copies → make, 0.60
//	"Cable clips" 5.00; a "Cable clip" print with no cost, 10 g of PLA, PLA
//	  spools at 20.00 a kilo → make, 0.20
//	"Headphones" 120.00, target 100.00 → wait
//	"Desk lamp" 30.00, lowest 20.00 → wait (more than 10 % over)
//	"Book" 10.00, lowest 9.50 → buy
//	"Kettle" 40.00, a parcel naming the wish on its way → on its way
//	"Coffee beans": 2 bags left, 3 used in 32 days (to the newest record)
//	  → about 21 days left → buy; "Rice": 10 left → not running low
func TestMakeBuyWaitRules(t *testing.T) {
	_, conn := fixtureRun(t, nil)
	empty(t, conn, "wishlist_wishes", "inventory_items", "inventory_movements", "parcels_parcels", "printfarm_prints", "printfarm_jobs", "printfarm_spools")
	exec(t, conn, `INSERT INTO wishlist_wishes (app, record_id, path, title, list_name, list_kind, status, price_minor, currency, target_price_minor, lowest_price_minor) VALUES
  ('wishlist','wish:1','/wishes/1','Phone stand','Mine','mine','wanted',1500,'EUR',0,0),
  ('wishlist','wish:2','/wishes/2','Headphones','Mine','mine','wanted',12000,'EUR',10000,0),
  ('wishlist','wish:3','/wishes/3','Desk lamp','Mine','mine','wanted',3000,'EUR',0,2000),
  ('wishlist','wish:4','/wishes/4','Book','Mine','mine','wanted',1000,'EUR',0,950),
  ('wishlist','wish:5','/wishes/5','Kettle','Mine','mine','wanted',4000,'EUR',0,0),
  ('wishlist','wish:6','/wishes/6','Cable clips','Mine','mine','wanted',500,'EUR',0,0),
  ('wishlist','wish:7','/wishes/7','Old thing','Mine','mine','bought',500,'EUR',0,0)`)
	exec(t, conn, `INSERT INTO inventory_items (app, record_id, path, name, quantity, unit, price_minor, currency, archived) VALUES
  ('inventory','item:1','/items/1','Coffee beans',2,'bag',1250,'EUR',false),
  ('inventory','item:2','/items/2','Rice',10,'kg',300,'EUR',false)`)
	exec(t, conn, `INSERT INTO inventory_movements (app, record_id, date, path, item_id, delta, quantity_after) VALUES
  ('inventory','movement:1','2026-10-01','/items/1',1,-1,4), ('inventory','movement:2','2026-10-15','/items/1',1,-1,3),
  ('inventory','movement:3','2026-10-29','/items/1',1,-1,2),
  ('inventory','movement:4','2026-10-10','/items/2',2,-1,11), ('inventory','movement:5','2026-10-20','/items/2',2,-1,10),
  ('inventory','movement:6','2026-11-01','/items/2',2,0,10)`)
	exec(t, conn, `INSERT INTO parcels_parcels (app, record_id, date, path, title, shop, direction, status, archived, wish_id, expected_on) VALUES
  ('parcels','parcel:1','2026-10-30','/parcels/1','Electric kettle','Shop','in','in_transit',false,5,'2026-11-05'),
  ('parcels','parcel:2','2026-09-01','/parcels/2','Headphones','Shop','in','delivered',false,2,NULL)`)
	exec(t, conn, `INSERT INTO printfarm_prints (app, record_id, date, path, title, material, status, copies, cost, grams, currency) VALUES
  ('printfarm','print:1','2026-03-01','/prints/1','Phone stand','PETG','done',2,120,30,'EUR'),
  ('printfarm','print:2','2026-03-02','/prints/2','Cable clip','PLA','done',1,0,10,'EUR'),
  ('printfarm','print:3','2026-03-03','/prints/3','Headphone hook','PLA','failed',1,90,20,'EUR')`)
	exec(t, conn, `INSERT INTO printfarm_spools (app, record_id, date, path, material, initial_g, price, currency) VALUES
  ('printfarm','spool:1','2026-01-01','/filament','PLA',1000,2000,'EUR')`)

	rows := rerun(t, conn, "make-buy-wait")
	got := byKey(rows, "record_id")
	want := map[string]string{"wish:1": "make", "wish:6": "make", "wish:2": "wait", "wish:3": "wait", "wish:4": "buy", "wish:5": "on-its-way", "item:1": "buy"}
	for id, sec := range want {
		if r := got[id]; r == nil || r["section"] != sec {
			t.Errorf("%s: want %s, got %v", id, sec, r)
		}
	}
	if len(rows) != len(want) {
		t.Errorf("%d rows: %v", len(rows), rows)
	}
	if wide.I(got["wish:1"]["make_cost"]) != 60 || wide.I(got["wish:6"]["make_cost"]) != 20 {
		t.Errorf("make costs %v %v", got["wish:1"]["make_cost"], got["wish:6"]["make_cost"])
	}
	if c := got["item:1"]; wide.I(c["days_left"]) != 21 || !strings.Contains(wide.Str(c["reasons"]), "21 days") {
		t.Errorf("coffee: %v", c)
	}
	if r := wide.Str(got["wish:5"]["reasons"]); !strings.Contains(r, "Electric kettle") {
		t.Errorf("kettle: %s", r)
	}
	if refs, _ := got["wish:5"]["refs"].([]any); len(refs) != 1 || !strings.HasPrefix(wide.Str(refs[0]), "parcels|/parcels/1|") {
		t.Errorf("kettle refs %v", got["wish:5"]["refs"])
	}

	// the person's own threshold: 20 days → the coffee is not running low
	exec(t, conn, `INSERT INTO state_meta VALUES ('wide.make-buy-wait.low_days', '20')`)
	if got := byKey(rerun(t, conn, "make-buy-wait"), "record_id"); got["item:1"] != nil {
		t.Errorf("coffee with 20 days: %v", got["item:1"])
	}
}
