package wide

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.2 Things owned: make, buy or wait. Per thing you want or are running
// out of, a suggestion with its reasons.

const (
	mbwID        = "make-buy-wait"
	mbwLowDays   = 30   // running low: this many days left or fewer (a setting)
	mbwWindow    = 180  // days of use the pace is worked out from
	mbwPrintSim  = 0.75 // names at least this alike are the same printable thing
	mbwParcelSim = 0.85 // a parcel this alike may be the thing, unlinked
	mbwWaitAbove = 1.10 // more than 10 % over the lowest price seen: wait
)

func init() {
	Register(&Analysis{
		ID: mbwID, Name: "Make, buy or wait", Area: "9.2",
		Doc: "For each thing you want or are running out of: make it on your 3D printer, buy it now, or wait, and why.",
		Method: "One row per thing: each wish still wanted (Wishlist) and each Inventory item running low. Running low: from how fast you used it (the units taken out over the last 180 days of Inventory records, counted back from the newest one, at least two uses), the days its count lasts at that pace; it shows when that is 30 days or fewer (you can change the days) or nothing is left. " +
			"The suggestion, first that fits: on its way (a Parcels parcel not yet delivered that names the wish or item by its id); make (a Print Farm print or job with a similar name; the cost is what its finished prints cost per copy, filament priced from its spools when a print has no cost, and it must be cheaper than buying when both are in the same currency); wait (the price is above your target price, or more than 10% above the lowest price Wishlist has seen); buy. " +
			"A parcel with a similar name but no shared id is only mentioned, never taken as the same thing. Prices stay in each record's own currency.",
		Apps:     []string{},
		Optional: []string{"wishlist", "inventory", "printfarm", "parcels"},
		Settings: []Setting{{Key: "low_days", Label: "Running low at (days left)", Kind: "int", Doc: "An Inventory item shows when it lasts this many days or fewer at your pace (default 30)."}},
		Steps: []model.Step{{
			Name: "an_make_buy_wait", Doc: "Wanted and running-low things with a make, buy or wait suggestion and its reasons (make, buy or wait).",
			Reads: []string{"wishlist_wishes", "inventory_items", "inventory_movements", "parcels_parcels", "printfarm_prints", "printfarm_jobs", "printfarm_spools", "state_meta"},
			Go:    buildMakeBuyWait,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "app || '/' || record_id", Doc: "one row per wish or item"},
				{Kind: model.NonNeg, Col: "days_left", Doc: "days left are never negative"},
				{Kind: model.Minor, Col: "price", Where: "price IS NOT NULL", Doc: "prices are whole minor units"},
				{Kind: model.Minor, Col: "make_cost", Where: "make_cost IS NOT NULL", Doc: "making costs are whole minor units"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Thing", Kind: Text},
			{Key: "kind", Label: "What", Kind: Text, Wide: true},
			{Key: "reasons", Label: "Why", Kind: Text, Wide: true},
			{Key: "price", Label: "Price", Kind: Money},
			{Key: "make_cost", Label: "To make", Kind: Money},
			{Key: "days_left", Label: "Lasts", Kind: Days},
		},
		Sections: []Section{
			{Key: "make", Title: "Make", Doc: "You have printed something like it, or it is in your print queue."},
			{Key: "buy", Title: "Buy", Doc: "Running low, or the price is right."},
			{Key: "wait", Title: "Wait", Doc: "The price is above your target or above its lowest."},
			{Key: "on-its-way", Title: "On its way", Doc: "A parcel that names it is not delivered yet."},
		},
		Tiles: []Tile{
			{Label: "Make", Agg: "count", Kind: Int, Section: "make"},
			{Label: "Buy", Agg: "count", Kind: Int, Section: "buy"},
			{Label: "Wait", Agg: "count", Kind: Int, Section: "wait"},
			{Label: "On its way", Agg: "count", Kind: Int, Section: "on-its-way"},
		},
		Sort:   "CASE section WHEN 'make' THEN 1 WHEN 'buy' THEN 2 WHEN 'wait' THEN 3 ELSE 4 END, days_left NULLS LAST, title",
		Output: true,
	})
}

// fmtMinor writes an amount in minor units for a sentence: 12.50 EUR.
func fmtMinor(v int64, cur string) string {
	s := strconv.FormatFloat(float64(v)/100, 'f', 2, 64)
	if cur == "" {
		return s
	}
	return s + " " + cur
}

// metaInt reads an int setting from state_meta (def when unset or bad).
func metaInt(ctx context.Context, conn *sql.Conn, key string, def int) int {
	rows, err := Query(ctx, conn, `SELECT max(value) AS v FROM state_meta WHERE key = ?`, key)
	if err != nil || len(rows) == 0 {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(Str(rows[0]["v"])))
	if err != nil || n < 0 {
		return def
	}
	return n
}

type mbwThing struct {
	app, id, path, title, kind, cur string
	price                           *int64
	target, lowest                  int64
	daysLeft                        *int64
	low                             bool
	section                         string
	reasons                         []string
	makeCost                        *int64
	refs                            []string
}

// printable is one thing Print Farm has made (or queued), by name.
type printable struct {
	name, norm, path, label string
	sum                     float64 // cost per copy, summed over priced prints
	n                       int
	cur                     string
	queued                  bool
	queuePath               string
}

func buildMakeBuyWait(ctx context.Context, conn *sql.Conn) error {
	lowDays := metaInt(ctx, conn, MetaKey(mbwID, "low_days", ""), mbwLowDays)
	var things []*mbwThing
	byID := map[string]*mbwThing{}

	// wishes still wanted
	wishes, err := Query(ctx, conn, `SELECT record_id, path, title, list_name, list_kind, price_minor, upper(currency) AS currency,
  coalesce(target_price_minor, 0) AS target, coalesce(lowest_price_minor, 0) AS lowest FROM wishlist_wishes WHERE status = 'wanted' ORDER BY record_id`)
	if err != nil {
		return err
	}
	for _, w := range wishes {
		t := &mbwThing{app: "wishlist", id: Str(w["record_id"]), path: Str(w["path"]), title: Str(w["title"]), cur: Str(w["currency"]),
			target: I(w["target"]), lowest: I(w["lowest"])}
		t.kind = "Wish"
		if l := Str(w["list_name"]); l != "" {
			t.kind += " · " + l
		}
		if Str(w["list_kind"]) == "gifts" {
			t.kind += " (gift)"
		}
		if p := I(w["price_minor"]); p > 0 {
			t.price = &p
		}
		things = append(things, t)
		byID[t.id] = t
	}

	// Inventory items running low, from the pace of use
	inv, err := Query(ctx, conn, `WITH anchor AS (SELECT max(CAST(date AS DATE)) AS d FROM inventory_movements WHERE coalesce(date, '') <> ''),
used AS (
  SELECT 'item:' || CAST(m.item_id AS VARCHAR) AS item, CAST(m.date AS DATE) AS d, -m.delta AS units
  FROM inventory_movements m WHERE m.delta < 0 AND coalesce(m.date, '') <> ''
    AND CAST(m.date AS DATE) > (SELECT d FROM anchor) - INTERVAL `+strconv.Itoa(mbwWindow)+` DAY
), per AS (
  SELECT item, count(*) AS uses, sum(units) AS units, min(d) AS first FROM used GROUP BY 1
)
SELECT i.record_id, i.path, i.name, i.category, coalesce(i.quantity, 0) AS quantity, i.unit, i.price_minor, upper(i.currency) AS currency,
  per.uses, per.units, date_diff('day', per.first, (SELECT d FROM anchor)) + 1 AS days
FROM inventory_items i JOIN per ON per.item = i.record_id
WHERE NOT coalesce(i.archived, false) AND per.uses >= 2
ORDER BY i.record_id`)
	if err != nil {
		return err
	}
	for _, r := range inv {
		days := math.Max(F(r["days"]), 7)
		rate := F(r["units"]) / days // units a day
		qty := F(r["quantity"])
		if rate <= 0 {
			continue
		}
		left := int64(math.Floor(math.Max(qty, 0) / rate))
		if qty > 0 && left > int64(lowDays) {
			continue
		}
		t := &mbwThing{app: "inventory", id: Str(r["record_id"]), path: Str(r["path"]), title: Str(r["name"]), cur: Str(r["currency"]), low: true, daysLeft: &left}
		t.kind = "Inventory · running low"
		if p := I(r["price_minor"]); p > 0 {
			t.price = &p
		}
		unit := Str(r["unit"])
		if qty <= 0 {
			t.reasons = append(t.reasons, "None left.")
		} else {
			t.reasons = append(t.reasons, fmt.Sprintf("%s %s left; you use about %s a week, so it lasts about %d days.", trimNum(qty), unit, trimNum(rate*7), left))
		}
		things = append(things, t)
		byID[t.id] = t
	}
	if len(things) == 0 {
		return writeMBW(ctx, conn, nil)
	}

	// parcels on their way
	parcels, err := Query(ctx, conn, `SELECT record_id, path, title, shop, coalesce(wish_id, 0) AS wish_id, coalesce(inventory_item_id, 0) AS item_id, expected_on
FROM parcels_parcels WHERE status NOT IN ('delivered', 'returned', 'expired') AND NOT coalesce(archived, false) AND coalesce(direction, 'in') <> 'out' ORDER BY record_id`)
	if err != nil {
		return err
	}
	for _, p := range parcels {
		label := Str(p["title"])
		if label == "" {
			label = Str(p["shop"])
		}
		when := ""
		if e := Str(p["expected_on"]); e != "" {
			when = ", expected " + e
		}
		linked := ""
		if id := I(p["wish_id"]); id != 0 {
			linked = "wish:" + strconv.FormatInt(id, 10)
		} else if id := I(p["item_id"]); id != 0 {
			linked = "item:" + strconv.FormatInt(id, 10)
		}
		if t := byID[linked]; t != nil && linked != "" && (linked[:4] == "wish") == (t.app == "wishlist") {
			t.section = "on-its-way"
			t.reasons = append(t.reasons, fmt.Sprintf("The parcel %q is on its way%s.", label, when))
			t.refs = append(t.refs, Ref("parcels", Str(p["path"]), label))
			continue
		}
		pn := match.Normalize(label)
		for _, t := range things {
			if match.NameSim(pn, match.Normalize(t.title)) >= mbwParcelSim {
				t.reasons = append(t.reasons, fmt.Sprintf("A parcel with a similar name, %q, is on its way%s; check it is not this.", label, when))
				t.refs = append(t.refs, Ref("parcels", Str(p["path"]), label))
			}
		}
	}

	// what Print Farm has made, by name: cost per copy of finished prints
	perGram := map[string]float64{}
	spools, err := Query(ctx, conn, `SELECT upper(material) AS material, upper(currency) AS currency, sum(price) / sum(initial_g) AS per_g
FROM printfarm_spools WHERE coalesce(price, 0) > 0 AND coalesce(initial_g, 0) > 0 GROUP BY 1, 2`)
	if err != nil {
		return err
	}
	for _, s := range spools {
		perGram[Str(s["material"])+"|"+Str(s["currency"])] = F(s["per_g"])
	}
	prints, err := Query(ctx, conn, `SELECT record_id, path, title, upper(material) AS material, upper(currency) AS currency, greatest(coalesce(copies, 1), 1) AS copies,
  coalesce(cost, 0) AS cost, coalesce(grams, 0) AS grams FROM printfarm_prints WHERE status = 'done' AND coalesce(title, '') <> '' ORDER BY record_id`)
	if err != nil {
		return err
	}
	made := map[string]*printable{}
	var order []string
	get := func(name string) *printable {
		k := match.Normalize(name)
		if k == "" {
			return nil
		}
		if made[k] == nil {
			made[k] = &printable{name: name, norm: k}
			order = append(order, k)
		}
		return made[k]
	}
	for _, p := range prints {
		pr := get(Str(p["title"]))
		if pr == nil {
			continue
		}
		copies := F(p["copies"])
		cur := Str(p["currency"])
		each := 0.0
		if c := F(p["cost"]); c > 0 {
			each = c / copies
		} else if g := F(p["grams"]); g > 0 && perGram[Str(p["material"])+"|"+cur] > 0 {
			each = g / copies * perGram[Str(p["material"])+"|"+cur]
		}
		if pr.path == "" {
			pr.path, pr.label = Str(p["path"]), Str(p["title"])
		}
		if each > 0 && (pr.cur == "" || pr.cur == cur) {
			pr.cur = cur
			pr.sum += each
			pr.n++
		}
	}
	jobs, err := Query(ctx, conn, `SELECT record_id, path, title, model FROM printfarm_jobs WHERE status NOT IN ('done', 'cancelled') ORDER BY record_id`)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		name := Str(j["model"])
		if name == "" {
			name = Str(j["title"])
		}
		if pr := get(name); pr != nil {
			pr.queued, pr.queuePath = true, Str(j["path"])
		}
	}

	for _, t := range things {
		tn := match.Normalize(t.title)
		var best *printable
		bestSim := 0.0
		for _, k := range order {
			if s := match.NameSim(tn, made[k].norm); s >= mbwPrintSim && s > bestSim {
				best, bestSim = made[k], s
			}
		}
		if t.section == "" && best != nil {
			cost := int64(-1)
			if best.n > 0 {
				cost = int64(math.Round(best.sum / float64(best.n)))
			}
			switch {
			case cost >= 0 && best.cur == t.cur && t.price != nil && cost >= *t.price:
				t.reasons = append(t.reasons, fmt.Sprintf("You have printed %q for about %s a copy, not less than buying it.", best.name, fmtMinor(cost, best.cur)))
			case cost >= 0:
				t.section = "make"
				if best.cur == t.cur || t.cur == "" {
					c := cost
					t.makeCost = &c
				}
				r := fmt.Sprintf("You have printed %q before, for about %s a copy", best.name, fmtMinor(cost, best.cur))
				if t.price != nil && best.cur == t.cur {
					r += fmt.Sprintf(" (buying: %s)", fmtMinor(*t.price, t.cur))
				}
				t.reasons = append(t.reasons, r+".")
				if best.queued {
					t.reasons = append(t.reasons, "It is in your print queue.")
				}
			case best.queued:
				t.section = "make"
				t.reasons = append(t.reasons, fmt.Sprintf("%q is in your print queue; no finished print yet to price it.", best.name))
			}
			if best.path != "" {
				t.refs = append(t.refs, Ref("printfarm", best.path, best.label))
			} else if best.queuePath != "" {
				t.refs = append(t.refs, Ref("printfarm", best.queuePath, best.name))
			}
		}
		if t.section != "" {
			continue
		}
		switch {
		case t.price != nil && t.target > 0 && *t.price > t.target:
			t.section = "wait"
			t.reasons = append(t.reasons, fmt.Sprintf("%s is above your target of %s.", fmtMinor(*t.price, t.cur), fmtMinor(t.target, t.cur)))
		case t.price != nil && t.lowest > 0 && float64(*t.price) > float64(t.lowest)*mbwWaitAbove:
			t.section = "wait"
			t.reasons = append(t.reasons, fmt.Sprintf("%s now; it was %s at its lowest.", fmtMinor(*t.price, t.cur), fmtMinor(t.lowest, t.cur)))
		default:
			t.section = "buy"
			switch {
			case t.low:
			case t.price != nil && t.target > 0:
				t.reasons = append(t.reasons, fmt.Sprintf("%s is at or below your target of %s.", fmtMinor(*t.price, t.cur), fmtMinor(t.target, t.cur)))
			case t.price != nil && t.lowest > 0 && *t.price <= t.lowest:
				t.reasons = append(t.reasons, fmt.Sprintf("%s is its lowest price seen.", fmtMinor(*t.price, t.cur)))
			case t.price != nil && t.lowest > 0:
				t.reasons = append(t.reasons, fmt.Sprintf("%s is close to its lowest price seen (%s).", fmtMinor(*t.price, t.cur), fmtMinor(t.lowest, t.cur)))
			default:
				t.reasons = append(t.reasons, "No target or price history to wait for.")
			}
		}
	}
	return writeMBW(ctx, conn, things)
}

func trimNum(v float64) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

func writeMBW(ctx context.Context, conn *sql.Conn, things []*mbwThing) error {
	sort.SliceStable(things, func(i, j int) bool { return things[i].app+things[i].id < things[j].app+things[j].id })
	rows := make([][]any, 0, len(things))
	for _, t := range things {
		var price, mc, dl any
		if t.price != nil {
			price = *t.price
		}
		if t.makeCost != nil {
			mc = *t.makeCost
		}
		if t.daysLeft != nil {
			dl = *t.daysLeft
		}
		refs := t.refs
		if refs == nil {
			refs = []string{}
		}
		rows = append(rows, []any{t.section, t.app, t.id, t.path, t.title, t.kind, strings.Join(t.reasons, " "), price, mc, dl, nullStr(t.cur), refs})
	}
	return Write(ctx, conn, "an_make_buy_wait", []Col{{"section", "VARCHAR"}, {"app", "VARCHAR"}, {"record_id", "VARCHAR"}, {"path", "VARCHAR"},
		{"title", "VARCHAR"}, {"kind", "VARCHAR"}, {"reasons", "VARCHAR"}, {"price", "BIGINT"}, {"make_cost", "BIGINT"}, {"days_left", "BIGINT"},
		{"currency", "VARCHAR"}, {"refs", "VARCHAR[]"}}, rows)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
