package intake

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Pocket Calendar's own demo export (iCalendar) goes through the adapter:
// every event is read, repeating events are expanded, descriptions and
// alarms are dropped, and nothing forbidden crossed the link.
func TestContractCalendar(t *testing.T) {
	raw := fixture(t, "calendar-export.ics.gz")
	insp := NewInspector()
	b, n, err := Calendar{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(raw)) {
		t.Fatalf("read %d of %d bytes", n, len(raw))
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	rep := insp.Report(n, b.Kept)
	if rep.Verdict != "clean" {
		t.Fatalf("verdict %s: %+v", rep.Verdict, rep.Flags)
	}
	kept := map[string]bool{}
	for _, p := range rep.Paths {
		kept[p.Path] = p.Kept
	}
	if !kept["VCALENDAR.VEVENT.SUMMARY"] || kept["VCALENDAR.VEVENT.DESCRIPTION"] || kept["VCALENDAR.VEVENT.VALARM.DESCRIPTION"] {
		t.Fatalf("kept: %v", kept)
	}
	singles, series := 0, map[string]int{}
	for _, row := range b.Extra[0].Rows {
		ev := row.(CalEvent)
		if ev.Recurring {
			series[ev.Series]++
		} else {
			singles++
		}
		if ev.Date == "" || !strings.HasPrefix(ev.Path, "/day/") {
			t.Fatalf("row %+v", ev)
		}
	}
	// 11 VEVENTs in the file, 4 of them repeating (RRULE)
	if singles != 7 || len(series) != 4 {
		t.Fatalf("singles %d, series %d", singles, len(series))
	}
	for uid, n := range series {
		if n < 5 { // a fortnightly 1:1 over the 90 days ahead is 7
			t.Fatalf("series %s expanded to %d occurrences", uid, n)
		}
	}
}

// Expansion: weekly with an EXDATE and a moved occurrence, an all-day event
// over three days, a cancelled event, a TZID time.
func TestCalendarExpansion(t *testing.T) {
	now := time.Now()
	d := func(off int) string { return now.AddDate(0, 0, off).Format("20060102") }
	ics := strings.Join([]string{
		"BEGIN:VCALENDAR", "PRODID:-//Pocket Homelab//Pocket Calendar//EN",
		"BEGIN:VEVENT", "UID:w1", "SUMMARY:Weekly", "DTSTART;TZID=Europe/Sarajevo:" + d(-28) + "T090000", "DTEND;TZID=Europe/Sarajevo:" + d(-28) + "T100000",
		"RRULE:FREQ=WEEKLY;COUNT=5", "EXDATE;TZID=Europe/Sarajevo:" + d(-21) + "T090000", "END:VEVENT",
		"BEGIN:VEVENT", "UID:w1", "RECURRENCE-ID;TZID=Europe/Sarajevo:" + d(-14) + "T090000", "SUMMARY:Weekly (moved)",
		"DTSTART;TZID=Europe/Sarajevo:" + d(-13) + "T090000", "DTEND;TZID=Europe/Sarajevo:" + d(-13) + "T093000", "END:VEVENT",
		"BEGIN:VEVENT", "UID:trip", "SUMMARY:Trip to Vienna", "DTSTART;VALUE=DATE:" + d(-10), "DTEND;VALUE=DATE:" + d(-7), "END:VEVENT",
		"BEGIN:VEVENT", "UID:gone", "SUMMARY:Cancelled", "STATUS:CANCELLED", "DTSTART:" + d(-3) + "T120000Z", "END:VEVENT",
		"BEGIN:VEVENT", "UID:long", "SUMMARY:Long", "DESCRIPTION:" + strings.Repeat("x", 100), "DTSTART:" + d(-2) + "T120000Z", "DURATION:PT1H30M", "END:VEVENT",
		"END:VCALENDAR", ""}, "\r\n")
	b, _, err := Calendar{}.Read(strings.NewReader(ics), 1<<20, NewInspector())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]CalEvent{}
	for _, r := range b.Extra[0].Rows {
		ev := r.(CalEvent)
		got[ev.Title+"|"+ev.Date] = ev
	}
	js, _ := json.MarshalIndent(got, "", " ")
	day := func(off int) string { return now.AddDate(0, 0, off).Format("2006-01-02") }
	// weekly: 5 occurrences, one excluded, one moved → 4 rows
	weekly := 0
	for _, ev := range got {
		if ev.Series == "w1" {
			weekly++
		}
	}
	if weekly != 4 {
		t.Fatalf("weekly %d\n%s", weekly, js)
	}
	if ev, ok := got["Weekly (moved)|"+day(-13)]; !ok || ev.Minutes != 30 {
		t.Fatalf("moved occurrence\n%s", js)
	}
	if _, ok := got["Weekly|"+day(-21)]; ok {
		t.Fatalf("EXDATE kept\n%s", js)
	}
	if ev := got["Trip to Vienna|"+day(-10)]; !ev.AllDay || ev.Days != 3 {
		t.Fatalf("trip\n%s", js)
	}
	if _, ok := got["Cancelled|"+day(-3)]; ok {
		t.Fatal("a cancelled event was kept")
	}
	if ev := got["Long|"+day(-2)]; ev.Minutes != 90 {
		t.Fatalf("duration\n%s", js)
	}
}

// An inline attachment is a file crossing the link: flagged.
func TestCalendarAttachmentFlagged(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nPRODID:Pocket Calendar\r\nBEGIN:VEVENT\r\nUID:a\r\nDTSTART:20261101T100000Z\r\nATTACH;ENCODING=BASE64;VALUE=BINARY:aGVsbG8=\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	insp := NewInspector()
	b, n, err := Calendar{}.Read(strings.NewReader(ics), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(n, b.Kept); rep.Verdict != "forbidden" {
		t.Fatalf("verdict %s", rep.Verdict)
	}
	// cut short: no END:VCALENDAR
	if _, _, err := (Calendar{}).Read(strings.NewReader(ics[:len(ics)-15]), 1<<20, NewInspector()); err == nil {
		t.Fatal("an incomplete calendar was read")
	}
}

func TestContractPlaces(t *testing.T) {
	raw := fixture(t, "places-export.json.gz")
	insp := NewInspector()
	b, n, err := Places{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	rep := insp.Report(n, b.Kept)
	if rep.Verdict != "clean" {
		t.Fatalf("verdict %s: %+v", rep.Verdict, rep.Flags)
	}
	var doc struct {
		Places []json.RawMessage `json:"places"`
		Visits []struct {
			Spent int64 `json:"spent"`
		} `json:"visits"`
	}
	_ = json.Unmarshal(raw, &doc)
	var spent, got int64
	for _, v := range doc.Visits {
		spent += v.Spent
	}
	for _, r := range b.Extra[0].Rows {
		got += r.(Visit).Spent
	}
	if len(b.Extra[0].Rows) != len(doc.Visits) || len(b.Extra[1].Rows) != len(doc.Places) || got != spent {
		t.Fatalf("visits %d/%d places %d/%d spent %d/%d", len(b.Extra[0].Rows), len(doc.Visits), len(b.Extra[1].Rows), len(doc.Places), got, spent)
	}
	for _, p := range rep.Paths {
		if (strings.HasSuffix(p.Path, ".notes") || strings.HasSuffix(p.Path, ".with_whom") || strings.HasSuffix(p.Path, ".phone")) && p.Kept {
			t.Fatalf("kept %s", p.Path)
		}
	}
}

func TestContractWeather(t *testing.T) {
	raw := fixture(t, "weather-export.json.gz")
	insp := NewInspector()
	b, n, err := Weather{}.Read(strings.NewReader(string(raw)), 1<<30, insp)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(n, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("verdict %s", rep.Verdict)
	}
	home := 0
	for _, r := range b.Extra[0].Rows {
		if r.(WeatherDay).Home {
			home++
		}
	}
	if len(b.Extra[0].Rows) != 430 || home == 0 {
		t.Fatalf("days %d home %d", len(b.Extra[0].Rows), home)
	}
}
