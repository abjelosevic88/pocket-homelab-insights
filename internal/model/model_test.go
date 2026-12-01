package model_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/tier"
)

// TimeDoc and InvoicingDoc are small exports in the apps' real shapes: a
// session in both apps (shared id), three sessions billed on one invoice, a
// possible duplicate, a running entry, a draft and an invoice in GBP.
const TimeDoc = `{"app":"pocket-time","version":"0.3.0","exported_at":"2026-11-30T10:00:00Z",
"projects":[{"id":1,"name":"Harbor app","client":"Harbor & Co","billable":true,"rate":60,"archived":false,"updated_at":"x"},
            {"id":2,"name":"Guitar","client":"","billable":false,"archived":false}],
"entries":[
 {"id":10,"title":"Login screen","note":"private","project_id":1,"billable":true,"started_at":"2026-11-03T09:00:00+01:00","ended_at":"2026-11-03T10:00:00+01:00","date":"2026-11-03","duration_s":3600,"running":false,"source":"time","app":"invoicing","app_ref":"client:1","remote_id":"5","delivered_at":"2026-11-03T10:00:01Z"},
 {"id":11,"title":"API","project_id":1,"billable":true,"started_at":"2026-11-04T09:00:00+01:00","ended_at":"2026-11-04T10:30:00+01:00","date":"2026-11-04","duration_s":5400,"source":"time"},
 {"id":12,"title":"Review","project_id":1,"billable":true,"started_at":"2026-11-05T09:00:00+01:00","ended_at":"2026-11-05T09:45:00+01:00","date":"2026-11-05","duration_s":2700,"source":"time"},
 {"id":13,"title":"Now","project_id":1,"billable":true,"started_at":"2026-11-30T09:00:00+01:00","ended_at":"","date":"2026-11-30","duration_s":0,"running":true,"source":"time"},
 {"id":14,"title":"Scales","project_id":2,"started_at":"2026-11-06T19:00:00+01:00","ended_at":"2026-11-06T19:30:00+01:00","date":"2026-11-06","duration_s":1800,"source":"guitar"},
 {"id":15,"title":"Collected","collected":true,"started_at":"2026-11-06T19:00:00+01:00","ended_at":"2026-11-06T19:30:00+01:00","date":"2026-11-06","duration_s":1800,"source":"invoicing"}
]}`

const InvoicingDoc = `{"exported_at":"2026-11-30T10:00:00Z","version":"0.17.0",
"settings":{"base_currency":"EUR","smtp_password":"","quote_email_body":"Hello"},
"clients":[{"id":1,"name":"Harbor & Co","email":"ap@harbor.example","address1":"Quay 1","currency":"EUR","archived":false},
           {"id":2,"name":"Initech Ltd","currency":"GBP","archived":false}],
"invoices":[
 {"id":100,"number":"INV-100","client_id":1,"client_name":"Harbor & Co","status":"paid","issue_date":"2026-11-10","due_date":"2026-11-24","currency":"EUR","exchange_rate":1,"billing_mode":"hourly","subtotal":300,"discount_total":0,"tax_total":60,"total":360,"amount_paid":360,"notes":"thanks","updated_at":"x",
  "items":[{"id":1,"invoice_id":100,"description":"Development","unit":"hours","quantity":3.5,"unit_price":85.7142857,"line_total":300}],"payments":[{"id":1}],"attachments":[{"id":3,"filename":"signed.pdf","size":1200}]},
 {"id":101,"number":"INV-101","client_id":2,"client_name":"Initech Ltd","status":"sent","issue_date":"2026-11-12","currency":"GBP","exchange_rate":1.2,"subtotal":100,"discount_total":0,"tax_total":0,"total":100,"amount_paid":0,"items":[]},
 {"id":102,"number":"INV-102","client_id":1,"client_name":"Harbor & Co","status":"draft","issue_date":"2026-11-29","currency":"EUR","exchange_rate":1,"subtotal":50,"discount_total":0,"tax_total":0,"total":50,"amount_paid":0,"items":[]}
],
"payments":[{"id":1,"invoice_id":100,"date":"2026-11-20","amount":360,"currency":"EUR","exchange_rate":1,"applied_amount":360,"method":"bank_transfer","reference":"x"}],
"time_entries":[
 {"id":5,"client_id":1,"client_name":"Harbor & Co","project":"Harbor app","description":"Login screen","started_at":"2026-11-03T08:00:00Z","ended_at":"2026-11-03T09:00:00Z","duration_minutes":60,"billable":true,"rate":null,"invoice_id":100,"source":"time","external_id":"time:10"},
 {"id":6,"client_id":1,"client_name":"Harbor & Co","project":"Harbor app","description":"Payments","started_at":"2026-11-06T08:00:00Z","ended_at":"2026-11-06T10:00:00Z","duration_minutes":120,"billable":true,"rate":95,"invoice_id":100,"source":"app","external_id":""},
 {"id":8,"client_id":1,"client_name":"Harbor & Co","project":"Harbor app","description":"Deploy","started_at":"2026-11-07T08:00:00Z","ended_at":"2026-11-07T08:30:00Z","duration_minutes":30,"billable":true,"invoice_id":100,"source":"app","external_id":""},
 {"id":7,"client_id":1,"client_name":"Harbor & Co","project":"Harbor app","description":"Review","started_at":"2026-11-05T08:00:00Z","ended_at":"2026-11-05T08:45:00Z","duration_minutes":45,"billable":true,"invoice_id":null,"source":"app","external_id":""}
],
"templates":[{"id":1,"name":"Classic","html":""}],"expenses":[],"products":[],"recurring":[],"tax_rates":[],"currencies":[],"exchange_rates":[]}`

type built struct {
	l   *lake.Lake
	dir string
	rep *model.Report
}

func read(t *testing.T, ad intake.Adapter, doc string) *intake.Batch {
	t.Helper()
	insp := intake.NewInspector()
	b, _, err := ad.Read(strings.NewReader(doc), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("forbidden: %v", rep.Flags)
	}
	return b
}

func build(t *testing.T, clients map[int64]int64, hide map[string][]string) *built {
	t.Helper()
	ctx := context.Background()
	l, err := lake.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	files := map[string]string{}
	for i, b := range []*intake.Batch{read(t, intake.Time{}, TimeDoc), read(t, intake.Invoicing{}, InvoicingDoc)} {
		stage, err := l.Stage(ctx, 1, int64(i+1), b, "https://"+b.App+".test")
		if err != nil {
			t.Fatal(err)
		}
		rel, err := l.Promote(stage)
		if err != nil {
			t.Fatal(err)
		}
		for _, sc := range intake.SchemasOf(b.App) {
			if f := l.File(rel, sc.Name); f != "" {
				files[sc.Table()] = f
			}
		}
	}
	out, _ := l.Abs(lake.ModelDir(1, 1))
	conn, err := l.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	rep, err := model.Run(ctx, conn, model.Input{Files: files, Hide: hide, ProjectClients: clients, Meta: map[string]string{"invoicing.base_currency": "EUR"}, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		t.Fatalf("model run failed: %v", rep.Failures())
	}
	return &built{l: l, dir: out, rep: rep}
}

func (b *built) rows(t *testing.T, q string) [][]any {
	t.Helper()
	q = strings.ReplaceAll(q, "$dir", b.dir)
	rows, err := b.l.DB().Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out [][]any
	for rows.Next() {
		v := make([]any, len(cols))
		p := make([]any, len(cols))
		for i := range v {
			p[i] = &v[i]
		}
		if err := rows.Scan(p...); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

func (b *built) one(t *testing.T, q string) any {
	t.Helper()
	r := b.rows(t, q)
	if len(r) != 1 || len(r[0]) != 1 {
		t.Fatalf("%s: %v", q, r)
	}
	return r[0][0]
}

func TestModelsLinksSessionsAndGrain(t *testing.T) {
	b := build(t, nil, nil)
	f := func(name string) string { return "read_parquet('" + filepath.Join(b.dir, name+".parquet") + "')" }

	// shared ids: the Time entry and the Invoicing entry Time wrote, found
	// from both sides, kept once; three sessions billed on INV-100; one payment
	if got := b.one(t, `SELECT string_agg(kind || '=' || n, ',' ORDER BY kind) FROM (SELECT kind, count(*) AS n FROM `+f("links")+` GROUP BY 1)`); got != "billed_on=3,pays=1,sent_to=1" {
		t.Fatalf("links: %v", got)
	}
	// sessions: 4 in Invoicing + the Time entries not sent there (11, 12, 13,
	// 14); the collected mirror (15) never crossed into the clean table
	if got := b.one(t, `SELECT count(*) FROM `+f("work_sessions")); got != int64(8) {
		t.Fatalf("sessions: %v", got)
	}
	if got := b.one(t, `SELECT count(*) FROM `+f("work_sessions")+` WHERE record_id = 'entry:10'`); got != int64(0) {
		t.Fatal("the Time entry that is the same session as an Invoicing entry counted twice")
	}
	if got := b.one(t, `SELECT also_in FROM `+f("work_sessions")+` WHERE record_id = 'time:5'`); got != "time:entry:10" {
		t.Fatalf("also_in: %v", got)
	}
	if got := b.one(t, `SELECT left_out FROM `+f("work_sessions")+` WHERE record_id = 'entry:13'`); got != "still running" {
		t.Fatalf("running: %v", got)
	}
	// a Time entry sent to a client keeps it; one in a project with no choice has none
	if got := b.one(t, `SELECT client_id || '|' || client FROM `+f("work_sessions")+` WHERE record_id = 'entry:11'`); got != "|" {
		t.Fatalf("unmapped Time entry got a client: %v", got)
	}
	// grain: INV-100 has three sessions and keeps its €300 whole
	r := b.rows(t, `SELECT net_base, minutes, sessions, line_hours, left_out FROM `+f("invoices_base")+` WHERE record_id = 'invoice:100'`)
	if len(r) != 1 || fmt.Sprint(r[0]) != "[30000 210 3 3.5 ]" {
		t.Fatalf("INV-100: %v", r)
	}
	if got := b.one(t, `SELECT CAST(sum(net_base) FILTER (WHERE left_out = '') AS BIGINT) FROM `+f("invoices_base")); got != int64(42000) {
		t.Fatalf("invoiced: %v (300 EUR + 100 GBP × 1.2, the draft left out)", got)
	}
	if got := b.one(t, `SELECT left_out FROM `+f("invoices_base")+` WHERE record_id = 'invoice:102'`); got != "a draft, not sent yet" {
		t.Fatalf("draft: %v", got)
	}
	// the timeline shows the shared session as one thing
	if got := b.one(t, `SELECT count(DISTINCT group_key) FROM `+f("timeline")+` WHERE key IN ('time:entry:10', 'invoicing:time:5')`); got != int64(1) {
		t.Fatalf("timeline groups: %v", got)
	}
	if got := b.one(t, `SELECT count(*) FROM `+f("days")); got != int64(28) {
		t.Fatalf("days 2026-11-03..2026-11-30: %v", got)
	}
}

func TestModelCorrectionsAndSuggestions(t *testing.T) {
	b := build(t, map[int64]int64{1: 1, 2: 0}, nil)
	f := func(name string) string { return "read_parquet('" + filepath.Join(b.dir, name+".parquet") + "')" }
	if got := b.one(t, `SELECT client || '|' || client_id FROM `+f("work_sessions")+` WHERE record_id = 'entry:11'`); got != "Harbor & Co|client:1" {
		t.Fatalf("the person's choice was not applied: %v", got)
	}
	r := b.rows(t, `SELECT chosen, suggested, suggested_why FROM `+f("projects")+` ORDER BY record_id`)
	if r[0][0] != "client:1" || r[0][1] != "client:1" || r[0][2] != "its time was sent there from Pocket Time" || r[1][0] != "none" {
		t.Fatalf("projects: %v", r)
	}
}

func TestModelTombstonesHide(t *testing.T) {
	b := build(t, nil, map[string][]string{"invoicing": {"time:6"}})
	f := "read_parquet('" + filepath.Join(b.dir, "invoices_base.parquet") + "')"
	if got := b.one(t, `SELECT minutes FROM `+f+` WHERE record_id = 'invoice:100'`); fmt.Sprint(got) != "90" {
		t.Fatalf("a deleted session still counts: %v", got)
	}
}

func TestTiersFollowTheGraph(t *testing.T) {
	if got := model.Tier("work_sessions", nil); got != tier.A {
		t.Fatalf("default: %s", got)
	}
	if got := model.Tier("work_sessions", map[string]string{"time": tier.C}); got != tier.C {
		t.Fatalf("a Tier C input must make the step Tier C: %s", got)
	}
	if got := model.Tier("days", map[string]string{"garage": tier.C}); got != tier.C {
		t.Fatalf("days reads the timeline, which reads Garage: %s", got)
	}
	if got := model.Tier("invoices_base", map[string]string{"garage": tier.C}); got != tier.A {
		t.Fatalf("invoices_base does not read Garage: %s", got)
	}
	for _, app := range tier.Never {
		if _, ok := intake.Adapters[app]; ok {
			t.Fatalf("%s is on the never-pulled list but has an adapter", app)
		}
	}
}

func TestFailedCheckStopsDependents(t *testing.T) {
	ctx := context.Background()
	l, err := lake.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// two Time entries both claim Invoicing entry 5: one session would count twice
	doc := strings.Replace(TimeDoc, `{"id":11,"title":"API","project_id":1,`, `{"id":11,"title":"API","project_id":1,"app":"invoicing","remote_id":"5",`, 1)
	files := map[string]string{}
	for i, b := range []*intake.Batch{read(t, intake.Time{}, doc), read(t, intake.Invoicing{}, InvoicingDoc)} {
		stage, _ := l.Stage(ctx, 1, int64(i+1), b, "")
		rel, _ := l.Promote(stage)
		for _, sc := range intake.SchemasOf(b.App) {
			if f := l.File(rel, sc.Name); f != "" {
				files[sc.Table()] = f
			}
		}
	}
	out, _ := l.Abs(lake.ModelDir(1, 1))
	conn, _ := l.Conn(ctx)
	defer conn.Close()
	rep, err := model.Run(ctx, conn, model.Input{Files: files, Meta: map[string]string{"invoicing.base_currency": "EUR"}, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK {
		t.Fatal("the run passed with a session linked twice")
	}
	got := map[string]string{}
	for _, s := range rep.Steps {
		got[s.Name] = s.State
	}
	if got["links_work"] != "failed" || got["work_sessions"] != "skipped" || got["invoices_base"] != "skipped" || got["clients"] != "ok" || got["links_car"] != "ok" {
		t.Fatalf("states: %v", got)
	}
	if len(rep.Failures()) == 0 {
		t.Fatal("no failure text for the notice")
	}
}
