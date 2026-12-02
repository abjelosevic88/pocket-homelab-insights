package wide

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// 9.2 Things owned: which fixes last. Each repair of a thing in the house
// or of a vehicle, and whether another repair of the same thing followed
// soon after.

const (
	fixID        = "fixes-last"
	fixDays      = 90  // a repair followed by another within this many days did not hold (a setting)
	fixTitleSim  = 0.6 // garage repairs (and home repairs with no thing) this alike are of the same thing
	fixTaskSim   = 0.6 // a task this alike, near the repair, is shown with it
	fixTaskDays  = 30  // … within this many days of it
	fixMaxTasks  = 3
	fixDayLayout = "2006-01-02"
)

func init() {
	Register(&Analysis{
		ID: fixID, Name: "Which fixes last", Area: "9.2",
		Doc: "For each thing in your home and each vehicle you had repaired: how long the repairs held, and which ones had to be done again soon after.",
		Method: "One row per repair: Home log records of the kind repair and Garage records of the kind repair. Repairs are of the same thing when Home logs them on the same thing (with no thing: the same home and a similar title), or, for a vehicle, the same vehicle and a similar title. " +
			"A repair held for the days until the next repair of the same thing; followed by another within 90 days (you can change the days), it did not hold. The last repair has held from its date until your newest Home or Garage record, not today, so a late pull does not change it. " +
			"Cost: the amount in Home or Garage; only when that is empty, the Money payment it shares an id with (never both). A thing's total adds costs in one currency only. Tasks with a similar title within 30 days of a repair are shown with it, as context only.",
		Apps:     []string{},
		Optional: []string{"home", "garage", "money", "tasks"},
		Settings: []Setting{{Key: "days", Label: "Did not hold if repeated within (days)", Kind: "int", Doc: "Default 90."}},
		Steps: []model.Step{{
			Name: "an_fixes_last", Doc: "Repairs per thing and how long each held (which fixes last).",
			Reads: []string{"home_log", "home_things", "garage_costs", "money_transactions", "tasks_tasks", "state_meta"},
			Go:    buildFixesLast,
			Checks: []model.Check{
				{Kind: model.Unique, Col: "section || '/' || key", Doc: "one row per repair and per thing"},
				{Kind: model.NonNeg, Col: "held_days", Doc: "a repair never holds for negative days"},
				{Kind: model.Minor, Col: "cost", Where: "cost IS NOT NULL", Doc: "costs are whole minor units"},
			},
		}},
		Columns: []Column{
			{Key: "title", Label: "Thing or repair", Kind: Text},
			{Key: "thing", Label: "Of", Kind: Text, Wide: true},
			{Key: "verdict", Label: "Held?", Kind: Text},
			{Key: "repairs", Label: "Repairs", Kind: Int},
			{Key: "median_days", Label: "Typical gap", Kind: Days},
			{Key: "held_days", Label: "Held for", Kind: Days},
			{Key: "date", Label: "Last", Kind: Date},
			{Key: "cost", Label: "Cost", Kind: Money},
			{Key: "note", Label: "Note", Kind: Text, Wide: true},
		},
		Sections: []Section{
			{Key: "things", Title: "By thing", Doc: "Each thing with its repairs; held for: since the last repair."},
			{Key: "repairs", Title: "Each repair", Doc: "Held for: until the next repair of the same thing, or so far."},
		},
		Tiles: []Tile{
			{Label: "Things repaired", Agg: "count", Kind: Int, Section: "things"},
			{Label: "Repairs", Agg: "count", Kind: Int, Section: "repairs"},
			{Label: "Did not hold", Agg: "count", Kind: Int, Section: "repairs", WhereCol: "held", WhereVal: "no"},
		},
		Charts: []Chart{{Kind: "hbar", Title: "Repairs per thing", X: "title", Y: "repairs", YKind: Int, Section: "things", Top: 12}},
		Sort:   "section DESC, held_rank, date DESC, title",
		Output: true,
	})
}

type fixRepair struct {
	app, id, path, date, title, thing, cur string
	group                                  string // home thing, or home/vehicle id
	cost                                   *int64
	refs                                   []string
	day                                    time.Time
	held                                   int64
	verdict, heldKey                       string
}

type fixThing struct {
	key, app, path, name string
	repairs              []*fixRepair
}

func buildFixesLast(ctx context.Context, conn *sql.Conn) error {
	within := int64(metaInt(ctx, conn, MetaKey(fixID, "days", ""), fixDays))
	rows, err := Query(ctx, conn, `WITH r AS (
  SELECT 'home' AS app, record_id, path, date, coalesce(nullif(title, ''), 'Repair') AS title,
    CASE WHEN coalesce(thing_id, 0) <> 0 THEN 'thing:' || CAST(thing_id AS VARCHAR) ELSE 'home:' || CAST(coalesce(home_id, 0) AS VARCHAR) END AS grp,
    coalesce(nullif(thing, ''), nullif(home, ''), 'Home') AS thing, coalesce(thing_id, 0) <> 0 AS by_id,
    cost, upper(currency) AS currency, coalesce(money_tx_id, 0) AS tx
  FROM home_log WHERE kind = 'repair' AND coalesce(date, '') <> ''
  UNION ALL
  SELECT 'garage', record_id, path, date, coalesce(nullif(title, ''), 'Repair'), 'vehicle:' || CAST(vehicle_id AS VARCHAR),
    coalesce(nullif(vehicle, ''), 'Vehicle'), false, amount, upper(currency), coalesce(money_tx_id, 0)
  FROM garage_costs WHERE kind = 'repair' AND coalesce(date, '') <> ''
)
SELECT r.*, t.amount AS tx_amount, upper(t.currency) AS tx_currency, t.path AS tx_path, coalesce(nullif(t.payee, ''), nullif(t.description, ''), 'payment') AS tx_label,
  th.path AS thing_path
FROM r LEFT JOIN money_transactions t ON r.tx <> 0 AND t.record_id = 'tx:' || CAST(r.tx AS VARCHAR)
LEFT JOIN home_things th ON r.app = 'home' AND th.record_id = r.grp
ORDER BY r.date, r.app, r.record_id`)
	if err != nil {
		return err
	}
	// "now": the newest Home or Garage record, so the result does not move with the clock
	an, err := Query(ctx, conn, `SELECT max(d) AS d FROM (SELECT max(date) AS d FROM home_log WHERE coalesce(date, '') <> '' UNION ALL SELECT max(date) FROM garage_costs WHERE coalesce(date, '') <> '')`)
	if err != nil {
		return err
	}
	anchor, _ := time.Parse(fixDayLayout, Str(an[0]["d"]))
	tasks, err := Query(ctx, conn, `SELECT path, title, coalesce(nullif(done, ''), date) AS d, date AS added FROM tasks_tasks WHERE coalesce(title, '') <> '' ORDER BY record_id`)
	if err != nil {
		return err
	}

	var things []*fixThing
	byKey := map[string][]*fixThing{} // group → its things (one per similar title when not by id)
	for _, r := range rows {
		day, err := time.Parse(fixDayLayout, Str(r["date"]))
		if err != nil {
			continue
		}
		rp := &fixRepair{app: Str(r["app"]), id: Str(r["record_id"]), path: Str(r["path"]), date: Str(r["date"]), title: Str(r["title"]),
			thing: Str(r["thing"]), group: Str(r["app"]) + ":" + Str(r["grp"]), day: day}
		if c := I(r["cost"]); c > 0 {
			rp.cost, rp.cur = &c, Str(r["currency"])
		} else if c := I(r["tx_amount"]); c > 0 {
			rp.cost, rp.cur = &c, Str(r["tx_currency"])
			rp.refs = append(rp.refs, Ref("money", Str(r["tx_path"]), Str(r["tx_label"])))
		}
		// tasks near it with a similar title: context only
		tn, thn := match.Normalize(rp.title), match.Normalize(rp.thing)
		near := 0
		for _, t := range tasks {
			if near >= fixMaxTasks {
				break
			}
			td, err := time.Parse(fixDayLayout, Str(t["d"]))
			if err != nil {
				continue
			}
			if d := td.Sub(day).Hours() / 24; d < -fixTaskDays || d > fixTaskDays {
				continue
			}
			nt := match.Normalize(Str(t["title"]))
			if match.NameSim(tn, nt) >= fixTaskSim || (thn != "" && match.NameSim(thn, nt) >= fixTaskSim && len(thn) >= 4) {
				rp.refs = append(rp.refs, Ref("tasks", Str(t["path"]), Str(t["title"])))
				near++
			}
		}
		var th *fixThing
		if r["by_id"] == true {
			if list := byKey[rp.group]; len(list) > 0 {
				th = list[0]
			}
		} else {
			for _, cand := range byKey[rp.group] {
				for _, o := range cand.repairs {
					if match.NameSim(tn, match.Normalize(o.title)) >= fixTitleSim {
						th = cand
						break
					}
				}
				if th != nil {
					break
				}
			}
		}
		if th == nil {
			th = &fixThing{key: rp.group, app: rp.app, name: rp.thing}
			if r["by_id"] == true {
				th.path = Str(r["thing_path"])
			} else {
				th.key = rp.group + "#" + strconv.Itoa(len(byKey[rp.group])+1)
				th.name = rp.thing + " · " + rp.title
			}
			byKey[rp.group] = append(byKey[rp.group], th)
			things = append(things, th)
		}
		th.repairs = append(th.repairs, rp)
	}

	var out [][]any
	for _, th := range things {
		rs := th.repairs
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].date < rs[j].date })
		var gaps []float64
		repeats := 0
		for i, rp := range rs {
			if i+1 < len(rs) {
				rp.held = int64(rs[i+1].day.Sub(rp.day).Hours() / 24)
				gaps = append(gaps, float64(rp.held))
				if rp.held <= within {
					rp.verdict, rp.heldKey = fmt.Sprintf("Did not hold (again after %d days)", rp.held), "no"
					repeats++
				} else {
					rp.verdict, rp.heldKey = "Held", "yes"
				}
				continue
			}
			if !anchor.IsZero() && anchor.After(rp.day) {
				rp.held = int64(anchor.Sub(rp.day).Hours() / 24)
			}
			if rp.held >= within {
				rp.verdict, rp.heldKey = "Holding so far", "yes"
			} else {
				rp.verdict, rp.heldKey = "Too soon to say", "soon"
			}
		}
		last := rs[len(rs)-1]
		verdict, heldKey := "Held", "yes"
		switch {
		case repeats > 0:
			verdict, heldKey = fmt.Sprintf("Did not hold (repeated within %d days)", within), "no"
			if repeats > 1 {
				verdict = fmt.Sprintf("Did not hold (repeated within %d days, %d times)", within, repeats)
			}
		case last.heldKey == "soon":
			verdict, heldKey = "Too soon to say", "soon"
		}
		var cost any
		cur, mixed := "", false
		var sum int64
		var refs []string
		for _, rp := range rs {
			refs = append(refs, Ref(rp.app, rp.path, rp.date+" "+rp.title))
			if rp.cost == nil {
				continue
			}
			if cur != "" && rp.cur != cur {
				mixed = true
			}
			cur = rp.cur
			sum += *rp.cost
		}
		note := ""
		if cur != "" && !mixed {
			cost = sum
		} else if mixed {
			note, cur = "Costs in more than one currency; see each repair.", ""
		}
		var median any
		if len(gaps) > 0 {
			sort.Float64s(gaps)
			median = int64(quantile(gaps, 0.5) + 0.5)
		}
		path := th.path
		if path == "" {
			path = last.path
		}
		kind := "Home"
		if th.app == "garage" {
			kind = "Garage"
		}
		out = append(out, []any{"things", th.key, th.app, path, th.name, kind, verdict, heldKey, rank(heldKey), int64(len(rs)), int64(repeats), median,
			last.held, last.date, cost, nullStr(cur), note, refs})
		for _, rp := range rs {
			var c any
			if rp.cost != nil {
				c = *rp.cost
			}
			refs := rp.refs
			if refs == nil {
				refs = []string{}
			}
			out = append(out, []any{"repairs", rp.app + "/" + rp.id, rp.app, rp.path, rp.title, th.name, rp.verdict, rp.heldKey, rank(rp.heldKey), int64(1), nil, nil,
				rp.held, rp.date, c, nullStr(rp.cur), "", refs})
		}
	}
	return Write(ctx, conn, "an_fixes_last", []Col{{"section", "VARCHAR"}, {"key", "VARCHAR"}, {"app", "VARCHAR"}, {"path", "VARCHAR"}, {"title", "VARCHAR"},
		{"thing", "VARCHAR"}, {"verdict", "VARCHAR"}, {"held", "VARCHAR"}, {"held_rank", "INTEGER"}, {"repairs", "BIGINT"}, {"repeats", "BIGINT"},
		{"median_days", "BIGINT"}, {"held_days", "BIGINT"}, {"date", "VARCHAR"}, {"cost", "BIGINT"}, {"currency", "VARCHAR"}, {"note", "VARCHAR"},
		{"refs", "VARCHAR[]"}}, out)
}

// rank orders the verdicts: did not hold first.
func rank(held string) int32 {
	switch held {
	case "no":
		return 1
	case "soon":
		return 2
	}
	return 3
}
