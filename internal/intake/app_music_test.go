package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

// readFixtureMusic reads testdata/records/music.json (the app's
// answer over its test data) the way Insights reads the live route.
func readFixtureMusic(t *testing.T) (*Batch, *Inspector, map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/music.json")
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Meta struct {
			Fields map[string][]string `json:"fields"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	spec := Feeds["music"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "music"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["music"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans.Meta.Fields
}

func TestMusicRecords(t *testing.T) {
	b, insp, listed := readFixtureMusic(t)
	if b.Schema != "music/1" || b.Records != 4 || b.Dropped != 0 || b.DateMin != "2026-11-20" || b.DateMax != "2026-12-01" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	tabs := map[string][]any{}
	for _, tab := range b.Extra {
		tabs[tab.Schema.Table()] = tab.Rows
	}
	listens, favs, lists := tabs["music_listens"], tabs["music_favourites"], tabs["music_playlists"]
	if len(listens) != 2 || len(favs) != 1 || len(lists) != 1 {
		t.Fatalf("tables %v", tabs)
	}
	l := listens[0].(map[string]any)
	if l["record_id"] != "listen:2" || l["path"] != "/history" || l["date"] != "2026-11-20" || l["title"] != "Iron Will" || l["artist"] != "Ben Metal" ||
		l["album"] != "Forge" || l["genre"] != "Heavy Metal" || l["duration_s"] != int64(300) || l["ms_played"] != int64(280000) || l["played_at"] != "2026-11-20T18:30:00Z" {
		t.Fatalf("listen %#v", l)
	}
	if f := favs[0].(map[string]any); f["record_id"] != "song:s9" || f["path"] != "/albums/al9" || f["date"] != "2026-11-21" || f["rating"] != int64(5) || f["year"] != int64(1984) {
		t.Fatalf("favourite %#v", f)
	}
	if p := lists[0].(map[string]any); p["record_id"] != "smart:1" || p["path"] != "/smart/1" || p["name"] != "Metal" || p["song_count"] != int64(1) || p["refreshed"] != "2026-11-21" {
		t.Fatalf("playlist %#v", p)
	}
	if Specs["music"].Tier != "A" {
		t.Fatal("music is Tier A by default")
	}
	for kind, fields := range Specs["music"].Fields() {
		have := map[string]bool{}
		for _, f := range listed[kind] {
			have[f] = true
		}
		for _, f := range fields {
			if !have[f] {
				t.Errorf("Insights reads %s.%s, which the app does not list", kind, f)
			}
		}
	}
}
