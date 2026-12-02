package wide

import "github.com/abjelosevic88/pocket-homelab-insights/internal/model"

// 9.2 Things owned: what each thing cost per use. One row per thing, priced
// once and used as often as the app that counts its use says.

func init() {
	Register(&Analysis{
		ID: "cost-per-use", Name: "Cost per use", Area: "9.2",
		Doc: "What the things you own cost each time you use them: clothes per wear, printers per print, hiking gear per trip, and Inventory items per use.",
		Method: "One row per thing, in the app that counts its use: Wardrobe clothes (the wears Wardrobe counts), Print Farm printers (every print run on it, failed ones too), Trails gear that is not used up (the packing lists it is on) and Inventory items (each time you lowered its count is one use). " +
			"Its price is taken once, from the first of: the app's own price; for Inventory items and Trails gear linked to one, the price you paid for the bought wish kept in Inventory (Wishlist), else that wish's Money payment (shared id); for clothes, the Money payment Wardrobe took it from. Two prices are never added. " +
			"A Trails gear item linked to an Inventory item shows once, as gear (its uses are the packing lists), with the Inventory price. Each row stays in its own currency; nothing is summed across currencies. " +
			"Left out: vehicles (Garage counts costs, not uses; the car-cost view has them), bought wishes not kept in Inventory (nothing counts their use), and things with neither a price nor a use.",
		Apps:     []string{},
		Optional: []string{"inventory", "wardrobe", "printfarm", "trails", "wishlist", "money"},
		Steps: []model.Step{{
			Name: "an_cost_per_use", Doc: "One row per owned thing: its price (taken once), its uses and the cost per use (cost per use).",
			Reads: []string{"inventory_items", "inventory_movements", "wardrobe_items", "printfarm_printers", "printfarm_prints", "trails_gear", "wishlist_wishes", "money_transactions", "state_meta"},
			SQL: `WITH home AS (SELECT coalesce(max(value), '') AS cur FROM state_meta WHERE key = 'money.home_currency'),
mv AS (
  SELECT 'item:' || CAST(item_id AS VARCHAR) AS item, count(*) FILTER (WHERE delta < 0) AS uses, max(date) FILTER (WHERE delta < 0) AS last_use
  FROM inventory_movements GROUP BY 1
),
w1 AS (
  SELECT *, row_number() OVER (PARTITION BY inventory_item_id ORDER BY coalesce(bought_date, '') DESC, record_id) AS n
  FROM wishlist_wishes WHERE status = 'bought' AND coalesce(inventory_item_id, 0) <> 0
),
wp AS (
  SELECT 'item:' || CAST(w.inventory_item_id AS VARCHAR) AS item,
    CASE WHEN coalesce(w.bought_price_minor, 0) > 0 THEN w.bought_price_minor WHEN coalesce(t.amount, 0) > 0 THEN t.amount END AS price,
    CASE WHEN coalesce(w.bought_price_minor, 0) > 0 THEN upper(coalesce(nullif(w.bought_currency, ''), w.currency)) ELSE upper(t.currency) END AS currency,
    CASE WHEN coalesce(w.bought_price_minor, 0) > 0 THEN 'Wishlist (bought wish)' WHEN coalesce(t.amount, 0) > 0 THEN 'Money (the wish''s payment)' END AS price_from,
    list_value('wishlist|' || w.path || '|' || w.title) || CASE WHEN coalesce(w.bought_price_minor, 0) = 0 AND t.record_id IS NOT NULL
      THEN list_value('money|' || t.path || '|' || coalesce(nullif(t.payee, ''), nullif(t.description, ''), 'payment')) ELSE [] END AS refs
  FROM w1 w LEFT JOIN money_transactions t ON coalesce(w.money_tx_id, 0) <> 0 AND t.record_id = 'tx:' || CAST(w.money_tx_id AS VARCHAR)
  WHERE w.n = 1
),
item AS (
  SELECT i.record_id AS item, i.name, i.path,
    CASE WHEN coalesce(i.price_minor, 0) > 0 THEN i.price_minor ELSE wp.price END AS price,
    CASE WHEN coalesce(i.price_minor, 0) > 0 THEN upper(coalesce(nullif(i.currency, ''), (SELECT cur FROM home))) ELSE wp.currency END AS currency,
    CASE WHEN coalesce(i.price_minor, 0) > 0 THEN 'Inventory' ELSE wp.price_from END AS price_from,
    CASE WHEN coalesce(i.price_minor, 0) > 0 THEN CAST([] AS VARCHAR[]) ELSE coalesce(wp.refs, CAST([] AS VARCHAR[])) END AS refs,
    coalesce(nullif(i.purchase_date, ''), i.date) AS since, i.category, i.archived
  FROM inventory_items i LEFT JOIN wp ON wp.item = i.record_id
),
gear AS (
  SELECT g.*, 'item:' || nullif(regexp_extract(coalesce(g.inventory_ref, ''), '([0-9]+)\s*$', 1), '') AS item FROM trails_gear g
  WHERE NOT coalesce(g.consumable, false)
),
things AS (
  SELECT 'inventory' AS app, i.item AS record_id, i.path, i.name AS title, 'Inventory · ' || coalesce(nullif(i.category, ''), 'item') AS kind,
    i.price, i.currency, i.price_from, coalesce(mv.uses, 0) AS uses, 'times used' AS use_kind, mv.last_use, i.since, i.refs
  FROM item i LEFT JOIN mv ON mv.item = i.item
  WHERE i.item NOT IN (SELECT item FROM gear WHERE item IS NOT NULL)
  UNION ALL
  SELECT 'trails', g.record_id, g.path, g.name, 'Trails gear · ' || coalesce(nullif(g.category, ''), 'gear'),
    i.price, i.currency, CASE WHEN i.price IS NOT NULL THEN i.price_from END, coalesce(g.packs, 0), 'packing lists', CAST(NULL AS VARCHAR), i.since,
    CASE WHEN i.item IS NOT NULL THEN list_value('inventory|' || i.path || '|' || i.name) || i.refs ELSE CAST([] AS VARCHAR[]) END
  FROM gear g LEFT JOIN item i ON i.item = g.item
  UNION ALL
  SELECT 'wardrobe', w.record_id, w.path, w.name, 'Wardrobe · ' || coalesce(nullif(w.kind, ''), nullif(w.category, ''), 'clothes') ||
      CASE WHEN coalesce(w.gone, '') <> '' THEN ' (' || w.gone || ')' ELSE '' END,
    CASE WHEN coalesce(w.price_minor, 0) > 0 THEN w.price_minor WHEN coalesce(t.amount, 0) > 0 THEN t.amount END,
    CASE WHEN coalesce(w.price_minor, 0) > 0 THEN upper(coalesce(nullif(w.currency, ''), (SELECT cur FROM home))) ELSE upper(t.currency) END,
    CASE WHEN coalesce(w.price_minor, 0) > 0 THEN 'Wardrobe' WHEN coalesce(t.amount, 0) > 0 THEN 'Money (the payment it came from)' END,
    coalesce(w.wears, 0), 'wears', w.last_worn, w.bought_on,
    CASE WHEN coalesce(w.price_minor, 0) = 0 AND t.record_id IS NOT NULL
      THEN list_value('money|' || t.path || '|' || coalesce(nullif(t.payee, ''), nullif(t.description, ''), 'payment')) ELSE CAST([] AS VARCHAR[]) END
  FROM wardrobe_items w LEFT JOIN money_transactions t ON w.source = 'money' AND coalesce(w.source_ref, '') <> ''
    AND t.record_id = 'tx:' || regexp_extract(w.source_ref, '([0-9]+)$', 1)
  UNION ALL
  SELECT 'printfarm', p.record_id, p.path, p.name, 'Print Farm printer' || CASE WHEN coalesce(p.model, '') <> '' THEN ' · ' || p.model ELSE '' END,
    CASE WHEN coalesce(p.price, 0) > 0 THEN p.price END, upper(coalesce(nullif(p.currency, ''), (SELECT cur FROM home))),
    CASE WHEN coalesce(p.price, 0) > 0 THEN 'Print Farm' END,
    coalesce(r.n, 0), 'prints', r.last_use, p.date, CAST([] AS VARCHAR[])
  FROM printfarm_printers p
  LEFT JOIN (SELECT printer_id, count(*) AS n, max(date) AS last_use FROM printfarm_prints GROUP BY 1) r ON 'printer:' || CAST(r.printer_id AS VARCHAR) = p.record_id
)
SELECT CASE WHEN price IS NULL THEN 'no-price' WHEN uses = 0 THEN 'unused' ELSE 'per-use' END AS section,
  app, record_id, path, title, kind, price, currency, price_from, CAST(uses AS BIGINT) AS uses, use_kind,
  CASE WHEN price IS NOT NULL AND uses > 0 THEN CAST(round(price / uses) AS BIGINT) END AS per_use,
  last_use, since, refs
FROM things
WHERE price IS NOT NULL OR uses > 0`,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "app || '/' || record_id", Doc: "one row per thing (a linked gear item never shows twice)"},
				{Kind: model.NonNeg, Col: "uses", Doc: "uses are never negative"},
				{Kind: model.Minor, Col: "price", Where: "section <> 'no-price'", Doc: "prices are whole minor units"},
				{Kind: model.Minor, Col: "per_use", Where: "section = 'per-use'", Doc: "cost per use is whole minor units"},
				{Kind: model.NonNeg, Col: "price", Doc: "prices are never negative"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Thing", Kind: Text},
			{Key: "kind", Label: "What", Kind: Text, Wide: true},
			{Key: "price", Label: "Paid", Kind: Money},
			{Key: "uses", Label: "Uses", Kind: Int},
			{Key: "use_kind", Label: "Counted as", Kind: Text, Wide: true},
			{Key: "per_use", Label: "Per use", Kind: Money},
			{Key: "last_use", Label: "Last used", Kind: Date},
			{Key: "price_from", Label: "Price from", Kind: Text, Wide: true},
		},
		Sections: []Section{
			{Key: "per-use", Title: "Cost per use", Doc: "Things with a price and at least one use, dearest per use first."},
			{Key: "unused", Title: "Not used yet", Doc: "Things with a price that no app has counted a use of."},
			{Key: "no-price", Title: "No price", Doc: "Things you use whose price no app knows; add it in the app to see its cost per use."},
		},
		Tiles: []Tile{
			{Label: "Priced and used", Agg: "count", Kind: Int, Section: "per-use"},
			{Label: "Uses counted", Agg: "sum", Col: "uses", Kind: Int, Section: "per-use"},
			{Label: "Not used yet", Agg: "count", Kind: Int, Section: "unused"},
			{Label: "No price", Agg: "count", Kind: Int, Section: "no-price"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Most used", X: "title", Y: "uses", YKind: Int, Section: "per-use", Top: 12}},
		Sort:   "section, per_use DESC NULLS LAST, uses DESC, title",
		Output: true,
	})
}
