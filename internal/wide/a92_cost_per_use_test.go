package wide_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/wide"
)

// Cost per use with rows of the test's own:
//
//	a drill for 50.00, used 10 times (and topped up once)  → 5.00 a use
//	a tent with no price of its own, bought as a wish for 200.00 that also
//	  has a Money payment of 199.99, kept in Inventory and packed by
//	  Trails 4 times → one row (Trails), 200.00 (never 399.99), 50.00 a use
//	a lamp with no price, bought as a wish with only a Money payment of 30.00 → 30.00, unused
//	a shirt with no price, taken from a Money payment of 60.00, worn 3 times → 20.00
//	a printer for 1000.00 with 4 prints → 250.00
//	boots packed twice, no price → no price; sandwiches (used up) → left out
func TestCostPerUseRules(t *testing.T) {
	_, conn := fixtureRun(t, map[string]string{"money.home_currency": "EUR"})
	empty(t, conn, "inventory_items", "inventory_movements", "wishlist_wishes", "money_transactions", "trails_gear", "wardrobe_items", "printfarm_printers", "printfarm_prints")
	exec(t, conn, `INSERT INTO inventory_items (app, record_id, path, name, category, price_minor, currency, purchase_date, archived) VALUES
  ('inventory','item:1','/items/1','Drill','Tools',5000,'EUR','2026-01-01',false),
  ('inventory','item:2','/items/2','Tent','Outdoor',NULL,'',NULL,false),
  ('inventory','item:3','/items/3','Lamp','Home',0,'',NULL,false)`)
	var mv []string
	for i := 1; i <= 10; i++ {
		mv = append(mv, fmt.Sprintf("('inventory','movement:%d','2026-02-%02d','/items/1',1,-1,0)", i, i))
	}
	mv = append(mv, "('inventory','movement:11','2026-03-01','/items/1',1,5,5)")
	exec(t, conn, `INSERT INTO inventory_movements (app, record_id, date, path, item_id, delta, quantity_after) VALUES `+strings.Join(mv, ","))
	exec(t, conn, `INSERT INTO wishlist_wishes (app, record_id, path, title, status, currency, bought_price_minor, bought_currency, bought_date, inventory_item_id, money_tx_id) VALUES
  ('wishlist','wish:1','/wishes/1','Tent','bought','EUR',20000,'EUR','2026-04-01',2,77),
  ('wishlist','wish:2','/wishes/2','Lamp','bought','EUR',0,'','2026-04-02',3,78)`)
	exec(t, conn, `INSERT INTO money_transactions (app, record_id, date, path, kind, amount, currency, payee) VALUES
  ('money','tx:77','2026-04-01','/tx/77','expense',19999,'EUR','Outdoor shop'),
  ('money','tx:78','2026-04-02','/tx/78','expense',3000,'EUR','Lamp shop'),
  ('money','tx:79','2026-04-03','/tx/79','expense',6000,'EUR','Clothes shop')`)
	exec(t, conn, `INSERT INTO trails_gear (app, record_id, path, name, category, consumable, archived, packs, inventory_ref) VALUES
  ('trails','gear:1','/gear','Tent 2p','shelter',false,false,4,'inventory:2'),
  ('trails','gear:2','/gear','Boots','footwear',false,false,2,''),
  ('trails','gear:3','/gear','Sandwiches','food',true,false,5,'')`)
	exec(t, conn, `INSERT INTO wardrobe_items (app, record_id, path, name, kind, price_minor, currency, wears, source, source_ref, last_worn) VALUES
  ('wardrobe','item:5','/closet/5','Shirt','shirt',NULL,'EUR',3,'money','tx:79','2026-05-01')`)
	exec(t, conn, `INSERT INTO printfarm_printers (app, record_id, date, path, name, model, price, currency) VALUES ('printfarm','printer:1','2025-01-01','/printers/1','Mk4','Prusa MK4',100000,'EUR')`)
	exec(t, conn, `INSERT INTO printfarm_prints (app, record_id, date, path, title, printer_id, status) VALUES
  ('printfarm','print:1','2026-03-01','/prints/1','A',1,'done'), ('printfarm','print:2','2026-03-02','/prints/2','B',1,'failed'),
  ('printfarm','print:3','2026-03-03','/prints/3','C',1,'done'), ('printfarm','print:4','2026-03-04','/prints/4','D',1,'done')`)

	rows := rerun(t, conn, "cost-per-use")
	got := map[string]map[string]any{}
	for _, r := range rows {
		got[wide.Str(r["app"])+"/"+wide.Str(r["record_id"])] = r
	}
	check := func(key, section string, price, uses int64, perUse any) map[string]any {
		t.Helper()
		r := got[key]
		if r == nil {
			t.Fatalf("no row %s in %v", key, rows)
		}
		if r["section"] != section || wide.I(r["price"]) != price || wide.I(r["uses"]) != uses {
			t.Errorf("%s: %v", key, r)
		}
		if perUse == nil && r["per_use"] != nil || perUse != nil && wide.I(r["per_use"]) != perUse.(int64) {
			t.Errorf("%s: per use %v, want %v", key, r["per_use"], perUse)
		}
		return r
	}
	check("inventory/item:1", "per-use", 5000, 10, int64(500))
	tent := check("trails/gear:1", "per-use", 20000, 4, int64(5000))
	if tent["price_from"] != "Wishlist (bought wish)" {
		t.Errorf("tent price from %v", tent["price_from"])
	}
	if _, twice := got["inventory/item:2"]; twice {
		t.Error("the tent shows twice (Inventory and Trails)")
	}
	lamp := check("inventory/item:3", "unused", 3000, 0, nil)
	if lamp["price_from"] != "Money (the wish's payment)" {
		t.Errorf("lamp price from %v", lamp["price_from"])
	}
	check("wardrobe/item:5", "per-use", 6000, 3, int64(2000))
	check("printfarm/printer:1", "per-use", 100000, 4, int64(25000))
	if r := got["trails/gear:2"]; r == nil || r["section"] != "no-price" || r["price"] != nil {
		t.Errorf("boots: %v", r)
	}
	if _, ok := got["trails/gear:3"]; ok {
		t.Error("used-up gear is a thing owned")
	}
	if len(rows) != 6 {
		t.Errorf("%d rows", len(rows))
	}
}
