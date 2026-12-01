package match

import "testing"

func f(v float64) *float64 { return &v }

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Đurđevak Čajdžinica":  "djurdjevak cajdzinica",
		"  Konzum d.o.o. ":     "konzum",
		"Café  Müller & Söhne": "cafe muller sohne",
		"The Old Bridge!":      "old bridge",
		"ŠKODA Octavia":        "skoda octavia",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScorePlaces(t *testing.T) {
	a := Group{App: "places", Key: "konzum mall", Name: "Konzum Mall", City: "Sarajevo", Lat: f(43.8563), Lng: f(18.4131)}
	// the same name at the same spot: sure
	b := Group{App: "trails", Key: "konzum mall", Name: "Konzum Mall", Lat: f(43.8565), Lng: f(18.4133)}
	if s, _, sure := Score(Place, a, b); !sure || s < 0.9 {
		t.Fatalf("same spot: %v %v", s, sure)
	}
	// a payee that is part of the name, no position: possible, not sure
	c := Group{App: "money", Key: "konzum", Name: "KONZUM"}
	s, why, sure := Score(Place, a, c)
	if sure || s < MinScore {
		t.Fatalf("payee: %v %v %s", s, sure, why)
	}
	// the same name in another city, far away: not shown
	d := Group{App: "travel", Key: "konzum mall", Name: "Konzum Mall", City: "Zagreb", Lat: f(45.81), Lng: f(15.98)}
	if s, _, _ := Score(Place, a, d); s >= MinScore {
		t.Fatalf("far away scored %v", s)
	}
	// unrelated names
	if s, _, _ := Score(Place, a, Group{App: "calendar", Key: "dentist", Name: "Dentist"}); s >= MinScore {
		t.Fatalf("unrelated %v", s)
	}
}

func TestScorePeople(t *testing.T) {
	a := Group{App: "contacts", Key: "ana@example.com", Name: "Ana Babić", Emails: "ana@example.com ana.b@work.example"}
	b := Group{App: "mail", Key: "ana.b@work.example", Name: "A. Babic", Emails: "ana.b@work.example"}
	if s, _, sure := Score(Person, a, b); !sure || s != 1 {
		t.Fatalf("email: %v %v", s, sure)
	}
	// the same full name, no address in common: possible (two people can share a name)
	c := Group{App: "calendar", Key: "ana babic", Name: "Ana Babic"}
	if s, _, sure := Score(Person, a, c); sure || s < MinPerson {
		t.Fatalf("name: %v %v", s, sure)
	}
	// a first name alone never matches
	if s, _, _ := Score(Person, a, Group{App: "calendar", Key: "ana", Name: "Ana"}); s != 0 {
		t.Fatalf("first name: %v", s)
	}
}

func TestScoreThings(t *testing.T) {
	a := Group{App: "time", Key: "website redesign", Name: "Website redesign"}
	b := Group{App: "projects", Key: "website redesign", Name: "Website Redesign"}
	if _, _, sure := Score(Thing, a, b); !sure {
		t.Fatal("same long name should be sure")
	}
	x := Group{App: "inventory", Key: "bosch drill", Name: "Bosch drill GSR 12V", Amount: ptr(8900), Currency: "EUR"}
	y := Group{App: "money", Key: "bosch drill", Name: "Bosch drill", Amount: ptr(8900), Currency: "EUR"}
	if s, why, sure := Score(Thing, x, y); sure || s < 0.8 {
		t.Fatalf("drill %v %v %s", s, sure, why)
	}
}

func ptr(v int64) *int64 { return &v }

func TestCandidatesAndResolve(t *testing.T) {
	groups := []Group{
		{App: "contacts", Key: "ana@example.com", Name: "Ana Babić", Emails: "ana@example.com", Records: 1},
		{App: "mail", Key: "ana@example.com", Name: "Ana", Emails: "ana@example.com", Records: 40},
		{App: "calendar", Key: "ana babic", Name: "Ana Babic", Records: 3},
		{App: "calendar", Key: "marko markovic", Name: "Marko Marković", Records: 2},
		{App: "contacts", Key: "marko@example.com", Name: "Marko Markovic", Emails: "marko@example.com", Records: 1},
		{App: "contacts", Key: "zoran@example.com", Name: "Zoran Zec", Emails: "zoran@example.com"},
	}
	cands := Candidates(Person, groups)
	if len(cands) != 3 {
		for _, c := range cands {
			t.Log(c.Pair, c.Score, c.Reason)
		}
		t.Fatalf("want 3 candidates, got %d", len(cands))
	}
	if !cands[0].Sure || cands[0].A.App != "contacts" || cands[0].B.App != "mail" {
		t.Fatalf("first %+v", cands[0])
	}
	// same pair key whichever side comes first
	if PairKey(Person, groups[0], groups[1]) != PairKey(Person, groups[1], groups[0]) {
		t.Fatal("pair key order")
	}
	// before any decision: the address link is made, the names wait
	r := Resolve(cands, nil)
	if len(r.Linked) != 1 || len(r.Pending) != 2 || len(r.Entities) != 1 || r.Entities[0].Records != 41 || r.Entities[0].Name != "Ana" {
		t.Fatalf("resolve %+v", r)
	}
	// the person confirms Ana in the calendar, keeps Marko apart, and
	// rejects the automatic address link
	dec := map[string]string{}
	for _, c := range cands {
		switch {
		case c.A.Key == "ana babic" || c.B.Key == "ana babic":
			dec[c.Pair] = Same
		case c.A.Key == "marko markovic" || c.B.Key == "marko markovic":
			dec[c.Pair] = Separate
		default:
			dec[c.Pair] = Separate
		}
	}
	r = Resolve(cands, dec)
	if len(r.Pending) != 0 || len(r.Rejected) != 2 || len(r.Linked) != 1 || len(r.Entities) != 1 || r.Entities[0].Apps != 2 || r.Entities[0].Decided != 1 {
		t.Fatalf("decided %+v", r)
	}
}
