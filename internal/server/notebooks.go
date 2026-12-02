package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/notebook"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// ---- notebooks ----
//
// A notebook is cells of SQL, charts of a SQL cell's result, and text. The
// SQL runs here, on the server, in the person's own sandbox (package
// notebook): their notebook database, made by their current model run from
// the apps readable right now, opened read-only in an engine of its own
// with external access off and its configuration locked, under a time and a
// memory limit. The browser only edits cells and draws results.
//
// Every result carries the tier of the tables it reads. The grant is asked
// of Core on every run (through s.models), so a link switched off hides
// that app's tables from the next cell at once.

func (s *Server) nbLimits() (time.Duration, notebook.Limits) {
	d, lim := s.cfg.NotebookTimeout, notebook.Limits{Memory: s.cfg.NotebookMemory, MaxRows: s.cfg.NotebookRows}
	if d <= 0 {
		d = 20 * time.Second
	}
	if lim.Memory == "" {
		lim.Memory = notebook.DefaultLimits.Memory
	}
	if lim.MaxRows <= 0 {
		lim.MaxRows = notebook.DefaultLimits.MaxRows
	}
	return d, lim
}

// sandbox opens the person's notebook database. The caller must Close the
// sandbox, then release() the model run.
func (s *Server) sandbox(ctx context.Context, u *store.User) (*notebook.Sandbox, *modelState, error) {
	ms, err := s.models(ctx, u)
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Join(ms.dir, notebook.File)
	if _, err := os.Stat(path); err != nil || len(ms.apps) == 0 {
		ms.release()
		return nil, nil, errNoNotebookDB
	}
	_, lim := s.nbLimits()
	sb, err := notebook.Open(path, lim)
	if err != nil {
		ms.release()
		return nil, nil, err
	}
	return sb, ms, nil
}

var errNoNotebookDB = errors.New("the notebook tables are not built yet: link an app and pull it (Linked apps), or try again in a moment")

// nbTables are the tables in the person's notebook database now, with what
// each is, the apps it reads and its tier.
type nbTable struct {
	notebook.Table
	Layer string   `json:"layer"` // source | joined | output
	Doc   string   `json:"doc"`
	Apps  []string `json:"apps"`
	Tier  string   `json:"tier"`
}

func describeTable(t notebook.Table, chosen map[string]string, ms *modelState) nbTable {
	apps := appsIn(ms, t.Name)
	out := nbTable{Table: t, Apps: apps, Tier: tierOfApps(chosen, apps)}
	if sc, ok := intake.Schemas[t.Name]; ok {
		out.Layer, out.Doc = "source", sc.Doc
	} else if st, ok := model.StepByName(t.Name); ok {
		out.Layer, out.Doc = st.Layer, st.Doc
	}
	if t.Name == "money_flow" {
		out.Doc += " Every transaction is a row here, possible duplicates waiting in Review too: a sum can be higher than Cash flow's confirmed total until you review them."
	}
	return out
}

// appsIn are the apps whose data the tables hold in this run (a step may
// read an app that is not linked: its table is empty, it adds nothing).
func appsIn(ms *modelState, tables ...string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tables {
		for _, a := range model.Apps(t) {
			if ms.has(a) && !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	sort.Strings(out)
	return out
}

// tierOfApps is the strictest tier of the apps (A when there are none).
func tierOfApps(chosen map[string]string, apps []string) string {
	ts := make([]string, 0, len(apps))
	for _, a := range apps {
		ts = append(ts, tier.Of(a, chosen))
	}
	return firstNonEmpty(tier.Strictest(ts...), tier.A)
}

// GET /notebooks/tables
func (s *Server) handleNotebookTables(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	sb, ms, err := s.sandbox(ctx, u)
	if errors.Is(err, errNoNotebookDB) {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "why": err.Error(), "tables": []nbTable{}})
		return
	}
	if err != nil {
		s.fail(w, err, "notebook tables")
		return
	}
	defer ms.release()
	defer sb.Close()
	list, err := sb.Tables(ctx)
	if err != nil {
		s.fail(w, err, "notebook tables")
		return
	}
	chosen := s.tiers(ctx, u.ID)
	out := make([]nbTable, 0, len(list))
	for _, t := range list {
		out = append(out, describeTable(t, chosen, ms))
	}
	order := map[string]int{"output": 0, "joined": 1, "source": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if order[out[i].Layer] != order[out[j].Layer] {
			return order[out[i].Layer] < order[out[j].Layer]
		}
		return out[i].Name < out[j].Name
	})
	d, lim := s.nbLimits()
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "tables": out, "blocked": nonNil(ms.blocked), "sources": ms.stamps,
		"built_at": ms.run.FinishedAt, "limits": map[string]any{"seconds": int(d.Seconds()), "memory": lim.Memory, "rows": lim.MaxRows},
		"python": s.pythonInfo()})
}

// POST /notebooks/query {sql}: one SELECT, in the person's sandbox.
func (s *Server) handleNotebookQuery(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		SQL string `json:"sql"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	in.SQL = strings.TrimSpace(in.SQL)
	if in.SQL == "" {
		writeErr(w, http.StatusBadRequest, "the cell is empty")
		return
	}
	if len(in.SQL) > maxCellSource {
		writeErr(w, http.StatusBadRequest, "the cell is too long")
		return
	}
	// a few cells at a time on the box: each has its own engine and memory
	select {
	case s.nbSem <- struct{}{}:
		defer func() { <-s.nbSem }()
	case <-time.After(30 * time.Second):
		writeErr(w, http.StatusTooManyRequests, "other notebook cells are running; try again in a moment")
		return
	case <-ctx.Done():
		return
	}
	sb, ms, err := s.sandbox(ctx, u)
	if errors.Is(err, errNoNotebookDB) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err, "notebook")
		return
	}
	defer ms.release()
	defer sb.Close()
	limit, _ := s.nbLimits()
	qctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	reads, err := sb.Parse(qctx, in.SQL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := sb.Query(qctx, in.SQL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// the tier: the strictest of the tables it reads; a table function
	// could read any of them
	have, err := sb.Tables(ctx)
	if err != nil {
		s.fail(w, err, "notebook")
		return
	}
	known := map[string]bool{}
	for _, t := range have {
		known[t.Name] = true
	}
	var tables []string
	if reads.All {
		for _, t := range have {
			tables = append(tables, t.Name)
		}
	} else {
		for _, t := range reads.Tables {
			if known[t] {
				tables = append(tables, t)
			}
		}
	}
	chosen := s.tiers(ctx, u.ID)
	apps := appsIn(ms, tables...)
	t := ""
	if len(tables) > 0 {
		t = tierOfApps(chosen, apps)
	}
	writeJSON(w, http.StatusOK, map[string]any{"columns": res.Columns, "rows": res.Rows, "truncated": res.Truncated, "ms": res.Ms,
		"reads": map[string]any{"tables": nonNil(tables), "all": reads.All}, "tier": t, "tier_text": tier.Meaning[t], "apps": apps,
		"sources": stampsOf(ms, apps...)})
}

// ---- the notebooks themselves (SQLite) ----

const (
	maxCells      = 80
	maxCellSource = 20000
)

var cellID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

func checkNotebook(n *store.Notebook) error {
	n.Title = strings.TrimSpace(n.Title)
	if n.Title == "" {
		n.Title = "Untitled notebook"
	}
	if len(n.Title) > 200 {
		return errors.New("the title is too long")
	}
	if len(n.Cells) > maxCells {
		return fmt.Errorf("a notebook has at most %d cells", maxCells)
	}
	ids := map[string]string{}
	for _, c := range n.Cells {
		if !cellID.MatchString(c.ID) {
			return errors.New("every cell needs an id (letters, digits, _ or -)")
		}
		if _, dup := ids[c.ID]; dup {
			return errors.New("two cells share an id")
		}
		ids[c.ID] = c.Type
		if len(c.Source) > maxCellSource {
			return errors.New("a cell is too long")
		}
		switch c.Type {
		case "sql", "text", "chart", "python":
		default:
			return errors.New("a cell is sql, python, chart or text")
		}
	}
	for i := range n.Cells {
		c := &n.Cells[i]
		if c.Type != "python" {
			c.Input = ""
		} else if c.Input != "" && ids[c.Input] != "sql" {
			return errors.New("a Python cell reads the result of a SQL cell in the same notebook")
		}
		if c.Type != "chart" {
			c.Chart = nil
			continue
		}
		if c.Chart == nil {
			c.Chart = &store.ChartSpec{Kind: "bar"}
		}
		ch := c.Chart
		switch ch.Kind {
		case "bar", "line", "hbar", "scatter":
		case "":
			ch.Kind = "bar"
		default:
			return errors.New("a chart is bar, line, hbar or scatter")
		}
		if ch.Cell != "" && ids[ch.Cell] != "sql" && ids[ch.Cell] != "python" {
			return errors.New("a chart draws the result of a SQL or Python cell in the same notebook")
		}
		if len(ch.X) > 200 || len(ch.Y) > 200 || len(ch.Y2) > 200 {
			return errors.New("a chart's column name is too long")
		}
	}
	return nil
}

// GET /notebooks
func (s *Server) handleNotebooks(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	list, err := s.store.Notebooks(ctx, u.ID)
	if err != nil {
		s.fail(w, err, "notebooks")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /notebooks {title, cells} or {example: true}
func (s *Server) handleNotebookCreate(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	var in struct {
		store.Notebook
		Example bool `json:"example"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	n := in.Notebook
	if in.Example {
		n = s.exampleNotebook(ctx, u)
	}
	if err := checkNotebook(&n); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateNotebook(ctx, u.ID, &n); err != nil {
		s.fail(w, err, "notebook")
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// GET /notebooks/{id}
func (s *Server) handleNotebookGet(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	n, err := s.store.GetNotebook(ctx, u.ID, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "notebook")
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// PUT /notebooks/{id} {title, cells, pinned}
func (s *Server) handleNotebookSave(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	n, err := s.store.GetNotebook(ctx, u.ID, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "notebook")
		return
	}
	var in store.Notebook
	keys, err := decodeKeys(r, &in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if keys["title"] {
		n.Title = in.Title
	}
	if keys["cells"] {
		n.Cells = in.Cells
	}
	if keys["pinned"] {
		n.Pinned = in.Pinned
	}
	if err := checkNotebook(n); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SaveNotebook(ctx, u.ID, n); err != nil {
		s.fail(w, err, "notebook")
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// DELETE /notebooks/{id}
func (s *Server) handleNotebookDelete(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userFrom(r.Context())
	if err := s.store.DeleteNotebook(ctx, u.ID, idParam(r, "id")); err != nil {
		s.fail(w, err, "notebook")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// exampleNotebook is a first notebook made of the tables the person has.
func (s *Server) exampleNotebook(ctx context.Context, u *store.User) store.Notebook {
	has := map[string]bool{}
	if ms, err := s.models(ctx, u); err == nil {
		for _, name := range []string{"money_flow", "timeline", "work_sessions"} {
			has[name] = ms.file(name) != ""
		}
		ms.release()
	}
	text := func(id, src string) store.Cell { return store.Cell{ID: id, Type: "text", Source: src} }
	sqlc := func(id, src string) store.Cell { return store.Cell{ID: id, Type: "sql", Source: src} }
	chart := func(id, cell, kind, x, y string) store.Cell {
		return store.Cell{ID: id, Type: "chart", Chart: &store.ChartSpec{Cell: cell, Kind: kind, X: x, Y: y}}
	}
	if has["money_flow"] {
		return store.Notebook{Title: "Spending by month", Cells: []store.Cell{
			text("intro", "# Spending by month\n\nEvery Money expense in the home currency, from the **money_flow** table (amounts are minor units: 1234 = 12.34). It lists every transaction, possible duplicates waiting in **Review** too, so a total here can be higher than **Cash flow** until you review them. Change the SQL and press **Run**; it runs on the server, in your own read-only copy of your data."),
			sqlc("by_month", "SELECT month,\n  round(sum(amount_home) / 100.0, 2) AS spent,\n  count(*) AS expenses\nFROM money_flow\nWHERE kind = 'expense' AND left_out = ''\nGROUP BY month\nORDER BY month"),
			chart("by_month_chart", "by_month", "bar", "month", "spent"),
			sqlc("top_categories", "SELECT category_top AS category,\n  round(sum(amount_home) / 100.0, 2) AS spent\nFROM money_flow\nWHERE kind = 'expense' AND left_out = ''\n  AND date >= strftime(current_date - INTERVAL 90 DAY, '%Y-%m-%d')\nGROUP BY 1\nORDER BY spent DESC\nLIMIT 10"),
			chart("top_categories_chart", "top_categories", "hbar", "category", "spent"),
		}}
	}
	if has["work_sessions"] {
		return store.Notebook{Title: "Hours by month", Cells: []store.Cell{
			text("intro", "# Hours by month\n\nEvery work session once (a session in both Pocket Time and Invoicing is one row), from **work_sessions**."),
			sqlc("hours", "SELECT substr(date, 1, 7) AS month,\n  round(sum(minutes) / 60.0, 1) AS hours\nFROM work_sessions\nWHERE left_out = ''\nGROUP BY 1\nORDER BY 1"),
			chart("hours_chart", "hours", "bar", "month", "hours"),
		}}
	}
	return store.Notebook{Title: "Records by month", Cells: []store.Cell{
		text("intro", "# Records by month\n\nEverything on your timeline, from every linked app, counted per month and app."),
		sqlc("by_app", "SELECT substr(date, 1, 7) AS month, app, count(*) AS records\nFROM timeline\nGROUP BY ALL\nORDER BY month, app"),
		sqlc("per_month", "SELECT substr(date, 1, 7) AS month, count(DISTINCT group_key) AS things\nFROM timeline\nGROUP BY 1\nORDER BY 1"),
		chart("per_month_chart", "per_month", "line", "month", "things"),
	}}
}

// pythonInfo is what the browser needs for Python cells: where Pyodide
// comes from and how long a cell may run ("" url = Python cells are off).
func (s *Server) pythonInfo() map[string]any {
	if s.cfg.PythonURL == "off" {
		return map[string]any{"url": ""}
	}
	return map[string]any{"url": s.cfg.PythonURL, "seconds": int(s.cfg.PythonTimeout.Seconds())}
}

// pythonWorkerCSP is the policy the Python worker's script is served with:
// it may load Pyodide and its packages from PYODIDE_URL's origin and run
// WebAssembly, and reach nothing else (a cell's code cannot send the data
// it was given anywhere; the worker also takes fetch and the like away
// while a cell runs).
func (s *Server) pythonWorkerCSP() string {
	origin := ""
	if u, err := url.Parse(s.cfg.PythonURL); err == nil && s.cfg.PythonURL != "off" {
		origin = " " + u.Scheme + "://" + u.Host
	}
	return "default-src 'none'; script-src 'self'" + origin + " 'unsafe-eval' 'wasm-unsafe-eval'; connect-src 'self'" + origin
}
