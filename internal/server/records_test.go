package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/intake"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/store"
)

// An app read only through pocket:records: a spec declared for this test.
var recSpecOnce sync.Once

func recordsApp(t *testing.T) {
	recSpecOnce.Do(func() {
		intake.RegisterSpec(&intake.Spec{App: "zzrec", Name: "Pocket Zzrec", AppID: "pocket-zzrec", Reason: "test",
			Tables: []intake.TableSpec{{Kind: "note", Name: "notes", Path: "/notes/{id}", Date: "created_at",
				Cols: []intake.Field{{Col: "title", From: "title"}, {Col: "tags", From: "tags[]", Type: "LIST"}}}}})
		sourceApps = append(sourceApps, sourceApp{slug: "zzrec", name: "Pocket Zzrec", reason: "test", path: recordsPath, records: true})
	})
}

type fakeRecords struct {
	mu      sync.Mutex
	body    string
	status  int
	exports atomic.Int64 // requests for anything but the records route
	srv     *httptest.Server
}

func newFakeRecords(t *testing.T) *fakeRecords {
	f := &fakeRecords{status: 200}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer pcx_zzrec" {
			http.Error(w, "no", 401)
			return
		}
		if r.URL.Path != recordsPath {
			f.exports.Add(1)
			http.NotFound(w, r)
			return
		}
		if f.status != 200 {
			http.Error(w, "x", f.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(f.body))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

const recAnswer = `{"format":"pocket-records/1","full":true,"complete":true,"filtered":true,"cursor":"","reset":false,"more":false,
 "meta":{"app":"pocket-zzrec","version":"1.0","schema_version":"1","count":2,"cut":0,"fields":{"note":["id","title","tags[]","created_at"]}},
 "changes":[{"kind":"note","id":"1","op":"upsert","record":{"id":1,"title":"First","tags":["a"],"created_at":"2026-11-01T10:00:00Z"}},
            {"kind":"note","id":"2","op":"upsert","record":{"id":2,"title":"Second","created_at":"2026-11-02"}}]}`

func TestRecordsRoute(t *testing.T) {
	recordsApp(t)
	h := newHarness(t)
	fr := newFakeRecords(t)
	h.core.urls["zzrec"] = fr.srv.URL
	ana := "ana@example.com"
	u := h.person(ana)
	set := func(body string, status int) {
		fr.mu.Lock()
		fr.body, fr.status = body, status
		fr.mu.Unlock()
	}
	src := func() *store.Source {
		s, err := h.st.GetSource(t.Context(), u.ID, "zzrec")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	pulls := func() int {
		list, err := h.st.ListPulls(t.Context(), u.ID, "zzrec", 100)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, p := range list {
			if p.App == "zzrec" {
				n++
			}
		}
		return n
	}

	// 1. the link is off and nothing is held: no pull is recorded
	set(recAnswer, 200)
	if p := h.pull(ana, "zzrec"); p.State != store.StateRevoked || pulls() != 0 {
		t.Fatalf("off: %+v, %d pulls", p, pulls())
	}
	// the scope asked of Core is pocket:records, never move:export
	if a, _ := sourceBySlug("zzrec"); a.scope() != scopeRecords {
		t.Fatal(a.scope())
	}

	// 2. on: read through the filtered route only
	h.core.set(ana, "zzrec", true)
	p := h.pull(ana, "zzrec")
	if p.State != store.StateComplete || p.Records != 2 || p.Mode != "records" || p.Schema != "zzrec/1" || p.DateMin != "2026-11-01" {
		t.Fatalf("pull %+v", p)
	}
	if fr.exports.Load() != 0 {
		t.Fatal("the export was asked for")
	}
	first := *src().SnapshotID

	// 3. an answer that was not filtered at the source is not read
	set(strings.Replace(recAnswer, `"filtered":true`, `"filtered":false`, 1), 200)
	if p := h.pull(ana, "zzrec"); p.State != store.StateMissing || !strings.Contains(p.Reason, "not filtered at the source") {
		t.Fatalf("unfiltered %+v", p)
	}
	// 4. a contract this Insights does not know is refused
	set(strings.Replace(recAnswer, `"schema_version":"1"`, `"schema_version":"7"`, 1), 200)
	if p := h.pull(ana, "zzrec"); p.State != store.StateMissing || !strings.Contains(p.Reason, "contract 7") {
		t.Fatalf("schema %+v", p)
	}
	// 5. a body that slipped through: not published, the previous result stays
	set(strings.Replace(recAnswer, `"title":"First"`, `"title":"First","body":"`+strings.Repeat("y", 70<<10)+`"`, 1), 200)
	if p := h.pull(ana, "zzrec"); p.State != store.StateMissing || !strings.Contains(p.Reason, "forbidden") {
		t.Fatalf("forbidden %+v", p)
	}
	// 6. an app without the route: no export fallback
	set("", 404)
	if p := h.pull(ana, "zzrec"); p.State != store.StateMissing || !strings.Contains(p.Reason, "no route that filters at the source") {
		t.Fatalf("404 %+v", p)
	}
	if fr.exports.Load() != 0 {
		t.Fatal("the export was asked for")
	}
	if s := src(); s.SnapshotID == nil || *s.SnapshotID != first {
		t.Fatalf("the published snapshot changed: %+v", s)
	}
	// 7. switched off: hidden at once and deleted
	h.core.set(ana, "zzrec", false)
	code, out := h.do(ana, "GET", "/api/v1/sources", nil)
	if code != 200 {
		t.Fatal(code)
	}
	for _, x := range out["sources"].([]any) {
		s := x.(map[string]any)
		if s["app"] == "zzrec" && s["readable"] == true {
			t.Fatal("still readable after the link went off")
		}
	}
	if s := src(); s.SnapshotID != nil || s.State != store.StateRevoked {
		t.Fatalf("not deleted: %+v", s)
	}
}
