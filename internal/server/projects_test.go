package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/lake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/measure"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// The project-economics fixture (the same documents as the model tests): a
// session in both apps (shared id), three sessions billed on one invoice, a
// possible duplicate, a running timer, a draft, an invoice in GBP.
const workTimeDoc = `{"app":"pocket-time","version":"0.3.0","exported_at":"2026-11-30T10:00:00Z",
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

const workInvDoc = `{"exported_at":"2026-11-30T10:00:00Z","version":"0.17.0",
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

func seedWork(h *harness, who string) {
	h.person(who)
	h.core.set(who, "time", true)
	h.core.set(who, "invoicing", true)
	h.apps.mu.Lock()
	h.apps.raw["time"][who] = workTimeDoc
	h.apps.raw["invoicing"][who] = workInvDoc
	h.apps.mu.Unlock()
}

func pullWork(t *testing.T, h *harness, who string) {
	t.Helper()
	for _, app := range []string{"time", "invoicing"} {
		if p := h.pull(who, app); p.State != store.StateComplete {
			t.Fatalf("pull %s: %s (%s)", app, p.State, p.Reason)
		}
	}
}

func (h *harness) projects(email string) map[string]any {
	h.t.Helper()
	code, out := h.do(email, "GET", "/api/v1/views/projects", nil)
	if code != 200 {
		h.t.Fatalf("projects: %d %v", code, out)
	}
	return out
}

func projOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	if out["available"] != true {
		t.Fatalf("project economics not available: %v", out["readiness"])
	}
	return out["view"].(map[string]any)
}

// Project economics reconciled against the fixture by hand:
//
//	Invoicing sessions: 60 (also in Time, shared id) + 120 + 30 (all three on
//	INV-100) + 45 (typed in Invoicing)                         = 255 min
//	Time-only: entry 11, 90 min (Harbor app, billable)        =  90 min
//	confirmed                                                 = 345 min
//	unresolved: entry 12, 45 min, same day and length as Invoicing 7
//	left out: entry 13 (running), INV-102 (draft)
//	not client work: entry 14 (Guitar, not billable), 30 min
//	invoiced: INV-100 €300 + INV-101 £100 × 1.2 = €420 (before tax)
//	gross: €360 + €120 = €480; paid €360; outstanding €120
//	effective rate: €300 over INV-100's 210 billed minutes = €85.71/h
func TestProjectEconomicsReconciled(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	out := h.projects(ana)
	v := projOf(t, out)
	want := map[string]int64{"minutes": 345, "unresolved_minutes": 45, "billed_minutes": 210, "unbilled_minutes": 135, "invoiced": 42000,
		"gross": 48000, "paid": 36000, "outstanding": 12000, "rate": 8571, "rate_minutes": 210, "left_out": 2, "other_minutes": 30}
	for k, w := range want {
		if got := num(v[k]); got != w {
			t.Errorf("%s = %d, want %d", k, got, w)
		}
	}
	parts := v["parts"].(map[string]any)
	if num(parts["in_both"]) != 1 || num(parts["invoicing_only"]) != 3 || num(parts["time_only"]) != 1 {
		t.Fatalf("parts %v", parts)
	}
	inv := v["invoices"].([]any)
	var i100 map[string]any
	for _, x := range inv {
		if m := x.(map[string]any); m["number"] == "INV-100" {
			i100 = m
		}
	}
	if i100 == nil || num(i100["net"]) != 30000 || num(i100["sessions"]) != 3 || num(i100["minutes"]) != 210 || !strings.HasPrefix(i100["url"].(string), "https://invoicing.test/invoices/100") {
		t.Fatalf("INV-100 %v", i100)
	}
	if out["tier"] != "A" {
		t.Fatalf("tier %v", out["tier"])
	}
	rules := out["rules"].([]any)
	if len(rules) < 3 {
		t.Fatalf("counting rules not shown: %v", rules)
	}

	// review the possible duplicate: same → unchanged; separate → +45
	pair := v["pending"].([]any)[0].(map[string]any)["key"].(string)
	if code, _ := h.do(ana, "PUT", "/api/v1/views/projects/review", map[string]string{"pair": pair, "outcome": "same"}); code != 200 {
		t.Fatal(code)
	}
	v = projOf(t, h.projects(ana))
	if num(v["minutes"]) != 345 || num(v["unresolved_minutes"]) != 0 {
		t.Fatalf("same: %v / %v", v["minutes"], v["unresolved_minutes"])
	}
	h.do(ana, "PUT", "/api/v1/views/projects/review", map[string]string{"pair": pair, "outcome": "separate"})
	v = projOf(t, h.projects(ana))
	if num(v["minutes"]) != 390 || num(v["unresolved_minutes"]) != 0 {
		t.Fatalf("separate: %v / %v", v["minutes"], v["unresolved_minutes"])
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/views/projects/review", map[string]string{"pair": "garage:record:1|money:tx:2", "outcome": "same"}); code != 400 {
		t.Fatalf("a car pair was accepted on the project review: %d", code)
	}

	// the person says which client Time's "Harbor app" is: its Time-only
	// sessions join Harbor & Co (a correction, kept in SQLite, applied on rebuild)
	if code, _ := h.do(ana, "PUT", "/api/v1/views/projects/clients", map[string]int64{"project_id": 1, "client_id": 1}); code != 200 {
		t.Fatal(code)
	}
	v = projOf(t, h.projects(ana))
	for _, c := range v["clients"].([]any) {
		m := c.(map[string]any)
		if m["no_client"] == true {
			t.Fatalf("a Time project still has no client: %v", m)
		}
		if m["name"] == "Harbor & Co" && num(m["minutes"]) != 390 {
			t.Fatalf("Harbor minutes %v", m["minutes"])
		}
	}
}

// Switching Time off hides its data at once and deletes the derived
// results that read it; Invoicing alone still answers.
func TestProjectsRevokeTime(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	projOf(t, h.projects(ana))
	uid := h.person(ana).ID
	h.core.set(ana, "time", false)
	out := h.projects(ana)
	v := projOf(t, out)
	if num(v["minutes"]) != 255 || num(v["unresolved_minutes"]) != 0 {
		t.Fatalf("Invoicing only: %v / %v", v["minutes"], v["unresolved_minutes"])
	}
	if r := out["readiness"].(map[string]any); r["state"] != "thin" {
		t.Fatalf("readiness without Time: %v", r)
	}
	if _, err := os.Stat(filepath.Join(h.cfg.LakeDir, "1", "time")); !os.IsNotExist(err) {
		t.Fatal("Time's snapshots are still on disk")
	}
	runs, _ := h.st.ModelRuns(context.Background(), uid)
	if len(runs) != 1 {
		t.Fatalf("%d model runs kept", len(runs))
	}
	code, m := h.do(ana, "GET", "/api/v1/models", nil)
	if code != 200 || m["apps"].(map[string]any)["time"] == true {
		t.Fatalf("the derived results still read Time: %v", m["apps"])
	}
	// Invoicing off too: not shown, says why
	h.core.set(ana, "invoicing", false)
	out = h.projects(ana)
	if out["available"] != false || !strings.Contains(out["readiness"].(map[string]any)["missing"].(string), "Pocket Invoicing") {
		t.Fatalf("shown without Invoicing: %v", out["readiness"])
	}
	entries, _ := os.ReadDir(filepath.Join(h.cfg.LakeDir, "1"))
	for _, e := range entries {
		if e.Name() == lake.ModelsApp {
			sub, _ := os.ReadDir(filepath.Join(h.cfg.LakeDir, "1", e.Name()))
			for _, x := range sub {
				files, _ := os.ReadDir(filepath.Join(h.cfg.LakeDir, "1", e.Name(), x.Name()))
				for _, f := range files {
					if f.Name() == "work_sessions.parquet" {
						if n := h.s.lake.SizeOf(filepath.Join("1", e.Name(), x.Name(), f.Name())); n > 0 {
							// an empty table is fine; rows are not
							var rows int64
							_ = h.s.lake.DB().QueryRow(`SELECT count(*) FROM read_parquet('` + filepath.Join(h.cfg.LakeDir, "1", e.Name(), x.Name(), f.Name()) + `')`).Scan(&rows)
							if rows > 0 {
								t.Fatalf("derived sessions kept after both links went off")
							}
						}
					}
				}
			}
		}
	}
}

// A record deleted in Invoicing leaves the derived results at once.
func TestProjectsDeletionRebuilds(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	if v := projOf(t, h.projects(ana)); num(v["minutes"]) != 345 {
		t.Fatalf("setup %v", v["minutes"])
	}
	h.apps.mu.Lock()
	doc := h.apps.raw["invoicing"][ana]
	i := strings.Index(doc, `{"id":6,`)
	j := strings.Index(doc[i:], "},") + i + 2
	h.apps.raw["invoicing"][ana] = doc[:i] + doc[j:]
	h.apps.mu.Unlock()
	if p := h.pull(ana, "invoicing"); p.State != store.StateComplete {
		t.Fatal(p.Reason)
	}
	v := projOf(t, h.projects(ana))
	if num(v["minutes"]) != 225 {
		t.Fatalf("after deleting a 120-minute session: %v", v["minutes"])
	}
	ch, _ := h.st.Changes(context.Background(), h.person(ana).ID, "invoicing", 10)
	if len(ch) < 2 || ch[0].Deleted != 1 || ch[0].DeletedIDs[0] != "time:6" {
		t.Fatalf("change list %+v", ch)
	}
}

// A failed model check is a notice, and the view says what is missing
// instead of drawing a wrong number.
func TestProjectsFailedCheck(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	h.apps.mu.Lock()
	h.apps.raw["time"][ana] = strings.Replace(workTimeDoc, `{"id":11,"title":"API","project_id":1,`, `{"id":11,"title":"API","project_id":1,"app":"invoicing","remote_id":"5",`, 1)
	h.apps.mu.Unlock()
	pullWork(t, h, ana)
	out := h.projects(ana)
	if out["available"] != false {
		t.Fatal("shown although a session would count twice")
	}
	if !strings.Contains(out["readiness"].(map[string]any)["missing"].(string), "check failed") {
		t.Fatalf("readiness %v", out["readiness"])
	}
	notices, _ := h.st.ListNotices(context.Background(), h.person(ana).ID, 10)
	found := false
	for _, n := range notices {
		if n.Kind == "check" && strings.Contains(n.Text, "built-in models") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no notice: %+v", notices)
	}
}

func TestTimelineCountsSharedOnce(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	code, out := h.do(ana, "GET", "/api/v1/timeline?from=2026-11-01&to=2026-11-30", nil)
	if code != 200 || out["available"] != true {
		t.Fatalf("%d %v", code, out)
	}
	var found map[string]any
	for _, d := range out["days"].([]any) {
		dm := d.(map[string]any)
		if dm["date"] != "2026-11-03" {
			continue
		}
		for _, it := range dm["items"].([]any) {
			found = it.(map[string]any)
		}
		if n := len(dm["items"].([]any)); n != 1 {
			t.Fatalf("2026-11-03 has %d items, want the shared session once", n)
		}
	}
	if found == nil || found["key"] != "time:entry:10" || len(found["with"].([]any)) != 1 {
		t.Fatalf("shared session: %v", found)
	}
}

func TestPrivacyTiersFollowViews(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	if code, _ := h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "time", "tier": "C"}); code != 200 {
		t.Fatal(code)
	}
	_, p := h.do(ana, "GET", "/api/v1/privacy", nil)
	tiers := map[string]string{}
	for _, v := range p["views"].([]any) {
		m := v.(map[string]any)
		tiers[m["name"].(string)] = m["tier"].(string)
	}
	if tiers["Project economics"] != "C" || tiers["Car costs"] != "A" || tiers["Timeline"] != "C" {
		t.Fatalf("tiers %v", tiers)
	}
	if out := h.projects(ana); out["tier"] != "C" {
		t.Fatalf("view tier %v", out["tier"])
	}
	if code, _ := h.do(ana, "PUT", "/api/v1/privacy", map[string]string{"app": "vault", "tier": "A"}); code != 400 {
		t.Fatalf("vault accepted: %d", code)
	}
	// another person's tiers are their own
	h.person("bo@example.com")
	_, p2 := h.do("bo@example.com", "GET", "/api/v1/privacy", nil)
	for _, a := range p2["apps"].([]any) {
		if m := a.(map[string]any); m["tier"] != m["default"] {
			t.Fatalf("bo's tiers changed: %v", m)
		}
	}
}

func TestDiskCap(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	h.cfg.DiskCap = 1 // everything is over it: old snapshots go first, then the pull is not kept
	p := h.pull(ana, "time")
	if p.State != store.StateMissing || !strings.Contains(p.Reason, "disk cap") {
		t.Fatalf("pull over the cap: %s %s", p.State, p.Reason)
	}
	if v := projOf(t, h.projects(ana)); num(v["minutes"]) != 345 {
		t.Fatalf("the previous result must stay: %v", v["minutes"])
	}
	notices, _ := h.st.ListNotices(context.Background(), h.person(ana).ID, 10)
	if len(notices) == 0 || notices[0].Kind != "disk" || !strings.Contains(notices[0].Text, "Most space") {
		t.Fatalf("notice %+v", notices)
	}
}

func TestRetentionKeepsDailyThenMonthly(t *testing.T) {
	h := newHarness(t)
	seedWork(h, ana)
	pullWork(t, h, ana)
	ctx := context.Background()
	uid := h.person(ana).ID
	// make the existing snapshot look old, then pull twice today
	if _, err := h.st.DB.ExecContext(ctx, `UPDATE snapshots SET day = '2020-01-15' WHERE user_id = ? AND app = 'time'`, uid); err != nil {
		t.Fatal(err)
	}
	h.pull(ana, "time")
	h.pull(ana, "time")
	snaps, _ := h.st.ListSnapshots(ctx, uid, "time")
	// 2020-01 is past RETAIN_MONTHS (24): dropped; today keeps only the newest
	if len(snaps) != 1 || snaps[0].Day != store.Today() {
		t.Fatalf("kept %+v", snaps)
	}
}

func TestReadinessSaysWhatIsMissing(t *testing.T) {
	h := newHarness(t)
	h.person(ana)
	req, code := h.doList(ana, "/api/v1/readiness")
	if code != 200 || len(req) != len(measure.Analyses) {
		t.Fatalf("%d %v", code, req)
	}
	for _, r := range req {
		if r["state"] != "not_ready" || r["missing"] == "" {
			t.Fatalf("%v", r)
		}
	}
}

// Invoices with no time tracked anywhere (billed by the day or a flat fee):
// the invoiced and paid figures are shown; hours and the rate are a note.
func TestProjectsInvoicesWithoutSessions(t *testing.T) {
	h := newHarness(t)
	h.person(ana)
	h.core.set(ana, "invoicing", true)
	doc := workInvDoc[:strings.Index(workInvDoc, `"time_entries":[`)] + `"time_entries":[],"templates":[]}`
	h.apps.mu.Lock()
	h.apps.raw["invoicing"][ana] = doc
	h.apps.mu.Unlock()
	if p := h.pull(ana, "invoicing"); p.State != store.StateComplete {
		t.Fatal(p.Reason)
	}
	out := h.projects(ana)
	v := projOf(t, out)
	if num(v["invoiced"]) != 42000 || num(v["minutes"]) != 0 || num(v["rate"]) != 0 {
		t.Fatalf("invoiced %v minutes %v rate %v", v["invoiced"], v["minutes"], v["rate"])
	}
	r := out["readiness"].(map[string]any)
	found := false
	for _, it := range r["items"].([]any) {
		if strings.Contains(it.(map[string]any)["text"].(string), "no work sessions") {
			found = true
		}
	}
	if r["state"] != "thin" || !found {
		t.Fatalf("readiness %v", r)
	}
}
