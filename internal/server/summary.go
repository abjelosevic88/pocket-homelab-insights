package server

import (
	"net/http"
	"sort"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/carcost"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/projecteco"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/spend"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// GET /summary: the home page in plain numbers. Last month and this month
// so far for money, work and the car, a few things worth a look, and the
// history behind the small charts. Each part is there only when the apps
// it reads are linked and readable; the counting is the same as the views
// the parts open (each record once, possible duplicates not added in).
func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	now := time.Now()
	this := spend.Month(now.Format("2006-01"))
	last := this.Add(-1)
	out := map[string]any{"today": store.Today(), "this_month": string(this), "last_month": string(last)}

	if ms, err := s.models(ctx, u); err == nil {
		if ms.has("money") && ms.file("money_flow") != "" {
			if c, _, err := s.counted(ctx, u, ms); err == nil {
				links := spendLinks(ms)
				mon := map[string]any{"currency": ms.meta["money"].HomeCurrency,
					"last": spend.Summarize(c.Confirmed, last), "now": spend.Summarize(c.Confirmed, this)}
				// the last 12 months, oldest first, for the bars
				totals := spend.MonthTotals(c.Confirmed)
				hist := []spend.Totals{}
				for i := 11; i >= 0; i-- {
					m := this.Add(-i)
					if t, ok := totals[m]; ok {
						hist = append(hist, *t)
					} else if len(hist) > 0 {
						hist = append(hist, spend.Totals{Month: string(m)})
					}
				}
				mon["history"] = hist
				if fc := spend.Make(c.Confirmed, this, links); fc.Available && len(fc.Months) > 0 {
					mon["forecast"] = fc.Months[0]
				}
				// worth a look: unusual expenses of the last 60 days
				days := map[string]spend.DayContext{}
				if file := ms.file("day_context"); file != "" {
					if rows, err := readModel[spend.DayContext](ctx, s, file, ""); err == nil {
						for _, d := range rows {
							days[d.Date] = d
						}
					}
				}
				un := spend.Find(c, store.AddDays(store.Today(), -59), store.Today(), days, now, links, s.unusualSkip(ctx, u.ID))
				items := un.Items
				sort.SliceStable(items, func(i, j int) bool { return items[i].Date > items[j].Date })
				mon["unusual"] = map[string]any{"count": len(items), "items": first(items, 3), "months": first(un.Months, 2)}
				mon["pending"] = len(c.Pending)
				out["money"] = mon
			}
		}
		if ms.has("invoicing") && ms.file("work_sessions") != "" && ms.file("invoices_base") != "" {
			lastFrom, lastTo := string(last)+"-01", lastOfMonth(string(last))
			if pin, err := s.projectInput(ctx, u, ms, "", ""); err == nil {
				all := projecteco.Compute(*pin)
				work := map[string]any{"currency": all.Currency, "outstanding": all.Outstanding, "unbilled_minutes": all.UnbilledMinutes,
					"pending": len(all.Pending), "open": openInvoices(all.Invoices)}
				for _, part := range []struct{ key, from, to string }{{"last", lastFrom, lastTo}, {"now", string(this) + "-01", store.Today()}} {
					p := *pin
					p.From, p.To = part.from, part.to
					res := projecteco.Compute(p)
					work[part.key] = map[string]any{"minutes": res.Minutes, "invoiced": res.Invoiced, "paid": res.Paid, "rate": res.Rate, "invoices": len(res.Invoices)}
				}
				months := all.Months
				if len(months) > 12 {
					months = months[len(months)-12:]
				}
				work["history"] = months
				out["work"] = work
			}
		}
		ms.release()
	}

	year := now.Format("2006") + "-01-01"
	if in, block, _, err := s.carInput(ctx, u, year, store.Today()); err == nil && len(block) == 0 {
		res := carcost.Compute(*in)
		car := map[string]any{"currency": res.Currency, "year": res.Confirmed, "count": len(res.Lines), "unresolved": res.Unresolved, "pending": len(res.Pending)}
		if len(res.Lines) > 0 {
			latest := res.Lines[0]
			for _, l := range res.Lines {
				if l.Date > latest.Date {
					latest = l
				}
			}
			latest.With = nil
			car["latest"] = latest
		}
		if prev, _, _, err := s.carInput(ctx, u, store.AddDays(year, -365), store.AddDays(year, -1)); err == nil {
			car["last_year"] = carcost.Compute(*prev).Confirmed
		}
		out["car"] = car
	}
	writeJSON(w, http.StatusOK, out)
}

// openInvoices are the sent invoices not fully paid yet, oldest first.
func openInvoices(list []projecteco.InvoiceLine) []projecteco.InvoiceLine {
	out := []projecteco.InvoiceLine{}
	for _, iv := range list {
		if iv.Paid < iv.Gross && iv.Status != "paid" {
			out = append(out, iv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return first(out, 5)
}

func first[T any](v []T, n int) []T {
	if v == nil {
		return []T{}
	}
	if len(v) > n {
		return v[:n]
	}
	return v
}

// GET /views/money/month?month=YYYY-MM: one month of money, where it went
// and what is usual (the Money page steps through months with it).
func (s *Server) handleMoneyMonth(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	m := r.URL.Query().Get("month")
	if m == "" {
		m = time.Now().AddDate(0, -1, 0).Format("2006-01")
	}
	if _, err := time.Parse("2006-01", m); err != nil {
		writeErr(w, http.StatusBadRequest, "month is YYYY-MM")
		return
	}
	ms, err := s.models(ctx, u)
	if err != nil {
		s.fail(w, err, "models")
		return
	}
	defer ms.release()
	if !ms.has("money") || ms.file("money_flow") == "" {
		writeJSON(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	c, _, err := s.counted(ctx, u, ms)
	if err != nil {
		s.fail(w, err, "money month")
		return
	}
	first, last := "", ""
	for _, f := range c.Confirmed {
		if f.Month == "" {
			continue
		}
		if first == "" || f.Month < first {
			first = f.Month
		}
		if f.Month > last {
			last = f.Month
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "currency": ms.meta["money"].HomeCurrency,
		"month": spend.Summarize(c.Confirmed, spend.Month(m)), "first": first, "last": last})
}
