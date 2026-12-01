package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"
)

// readFixturePodcasts reads testdata/records/podcasts.json (the app's
// pocket:records answer over its contract test's data) the way Insights
// pulls it: change-feed page, mirror, document, spec adapter.
func readFixturePodcasts(t *testing.T) (*Batch, *Inspector, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/podcasts.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["podcasts"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "podcasts"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["podcasts"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, raw
}

func TestPodcastsSpec(t *testing.T) {
	b, insp, raw := readFixturePodcasts(t)
	if b.Schema != "podcasts/1" || b.Records != 9 || b.DateMin != "2026-11-20" || b.DateMax != "2026-11-22" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tables := map[string][]any{}
	for _, tab := range b.Extra {
		tables[tab.Schema.Name] = tab.Rows
	}
	listens, episodes, shows := tables["listens"], tables["episodes"], tables["shows"]
	if len(listens) != 4 || len(episodes) != 3 || len(shows) != 2 {
		t.Fatalf("rows: %d listens, %d episodes, %d shows", len(listens), len(episodes), len(shows))
	}
	l2 := listens[1].(map[string]any)
	if l2["record_id"] != "listen:2" || l2["date"] != "2026-11-21" || l2["path"] != "/episodes/1" || l2["episode"] != "On naming things" ||
		l2["show_title"] != "The Weekly Byte" || l2["source"] != "rss" || l2["minutes"] != 30.0 || l2["seconds"] != int64(1800) || l2["finished"] != true {
		t.Fatalf("listen %#v", l2)
	}
	if l1 := listens[0].(map[string]any); l1["record_id"] != "listen:1" || l1["date"] != "2026-11-20" || l1["finished"] != false {
		t.Fatalf("listen %#v", l1)
	}
	if l3 := listens[2].(map[string]any); l3["minutes"] != 10.2 || l3["finished"] != false {
		t.Fatalf("listen %#v", l3)
	}
	e1 := episodes[0].(map[string]any)
	if e1["record_id"] != "episode:1" || e1["date"] != "2026-11-21" || e1["path"] != "/episodes/1" || e1["finished"] != true ||
		e1["finished_on"] != "2026-11-21" || e1["published"] != "2026-11-02" || e1["listened_minutes"] != 60.0 || e1["plays"] != int64(2) {
		t.Fatalf("episode %#v", e1)
	}
	s2 := shows[1].(map[string]any)
	if s2["record_id"] != "show:2" || s2["path"] != "/podcasts/2" || s2["title"] != "Night Walks" || s2["source"] != "youtube" ||
		s2["categories"] != "Technology, Science" || s2["episodes"] != int64(1) {
		t.Fatalf("show %#v", s2)
	}

	// every field the spec reads is one the app lists
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	for kind, fields := range Specs["podcasts"].Fields() {
		for _, f := range fields {
			if !slices.Contains(ans.Meta.Fields[kind], f) {
				t.Errorf("%s: the spec reads %s, which the app does not list", kind, f)
			}
		}
	}
}
