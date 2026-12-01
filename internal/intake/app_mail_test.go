package intake

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

// readFixtureMail reads testdata/records/mail.json (the answer of Pocket
// Mail's records route over its test mail) the way a pull does: the feed,
// the mirror, the document and the adapter.
func readFixtureMail(t *testing.T) (*Batch, *Inspector, map[string]any, []byte) {
	t.Helper()
	raw, err := os.ReadFile("testdata/records/mail.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := Feeds["mail"]
	insp := NewInspector()
	pg, _, err := spec.ReadFeed(bytes.NewReader(raw), 1<<20, insp)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mirror{App: "mail"}
	m.Apply(pg)
	doc, err := spec.Document(m)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := Adapters["mail"].Read(bytes.NewReader(doc), math.MaxInt64, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Trim(m, b.Kept); err != nil {
		t.Fatal(err)
	}
	var ans map[string]any
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	return b, insp, ans, raw
}

func TestMailSpec(t *testing.T) {
	b, insp, ans, raw := readFixtureMail(t)
	if b.Schema != "mail/1" || b.Records != 4 || b.Dropped != 0 || b.DateMin != "2026-10-19" || b.DateMax != "2026-11-01" {
		t.Fatalf("batch %+v", b)
	}
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
	if rep := insp.Report(0, b.Kept); rep.Verdict != "clean" {
		t.Fatalf("report %+v", rep)
	}
	rows := map[string]map[string]any{}
	for _, r := range b.Extra[0].Rows {
		m := r.(map[string]any)
		rows[m["record_id"].(string)] = m
	}
	in := rows["message:1"]
	if in == nil || in["date"] != "2026-10-20" || in["path"] != "/message/1" || in["folder"] != "Inbox" || in["folder_role"] != "inbox" ||
		in["from_name"] != "Ana Novak" || in["from_addr"] != "ana@x.org" || in["to_addrs"] != "alice@example.com" || in["attachments"] != int64(2) ||
		in["seen"] != false || in["sent_at"] != "2026-10-20T09:30:00Z" || in["account_id"] != int64(1) {
		t.Fatalf("message 1 %#v", in)
	}
	sent := rows["message:2"]
	if sent == nil || sent["folder_role"] != "sent" || sent["to_addrs"] != "ana@x.org, zoran@y.org" || sent["recipients"] != int64(2) || sent["seen"] != true || sent["cc_addrs"] != "" {
		t.Fatalf("message 2 %#v", sent)
	}
	work := rows["message:3"]
	if work == nil || work["folder"] != "Work" || work["cc_addrs"] != "boss@hr.example" || work["size_bytes"] != int64(48213) || work["attachments"] != int64(1) {
		t.Fatalf("message 3 %#v", work)
	}
	if reply := rows["message:4"]; reply == nil || reply["thread"] == "" || reply["thread"] != work["thread"] {
		t.Fatalf("the reply is not in message 3's conversation: %#v", reply)
	}
	// every field the spec reads is one the app lists
	listed := map[string]bool{}
	fields := ans["meta"].(map[string]any)["fields"].(map[string]any)["message"].([]any)
	for _, f := range fields {
		listed[f.(string)] = true
	}
	for _, f := range Specs["mail"].Fields()["message"] {
		if !listed[f] {
			t.Errorf("the spec reads %q, which Pocket Mail does not list", f)
		}
	}
	// metadata only: no subject, text, snippet, Bcc, Message-ID or attachment names listed or sent
	for _, f := range fields {
		s := f.(string)
		for _, bad := range []string{"subject", "body", "snippet", "preview", "bcc", "message_id", "filename", "attachments[]"} {
			if strings.Contains(s, bad) {
				t.Errorf("listed field %q", s)
			}
		}
	}
	for _, bad := range []string{`"subject"`, `"snippet"`, `"body`, "invoice", "salary", "%PDF"} {
		if bytes.Contains(raw, []byte(bad)) {
			t.Errorf("the fixture holds %s", bad)
		}
	}
	if Specs["mail"].Tier != "B" || Specs["mail"].AppID != "pocket-mail" {
		t.Fatalf("spec %+v", Specs["mail"])
	}
}
