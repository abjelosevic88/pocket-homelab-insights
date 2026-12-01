// Package match finds the same place, person or thing across apps (plan
// stage 7, "fuzzy links"). The built-in models gather every mention of a
// place, a person or a thing from the connected apps and group them by app
// and normalised name (mentions_place, mentions_person, mentions_thing).
// This package compares the groups of different apps and scores how likely
// two are the same:
//
//   - sure: a hard key agrees (the same e-mail address; the same name at the
//     same spot; the same long name of a thing). Linked at once, listed as
//     linked automatically, and the person can still say "different".
//   - possible: the names are close, or the places are near. They go to the
//     confirm queue and are linked only when the person says "same".
//   - anything weaker is not shown.
//
// Decisions are stored in SQLite (the decisions table, pair "match:…") and
// applied to every rebuild's candidates, so they are never lost; a decision
// whose pair no longer comes up simply waits.
package match

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

// Classes of mentions.
const (
	Place  = "place"
	Person = "person"
	Thing  = "thing"
)

// Classes in display order.
var Classes = []string{Place, Person, Thing}

// Group is one app's mentions of one name (or e-mail address).
type Group struct {
	Class    string   `json:"class"`
	App      string   `json:"app"`
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Records  int64    `json:"records"`
	First    string   `json:"first"`
	Last     string   `json:"last"`
	Path     string   `json:"path"`
	City     string   `json:"city"`
	Country  string   `json:"country"`
	Lat      *float64 `json:"lat"`
	Lng      *float64 `json:"lng"`
	Emails   string   `json:"emails"` // space-separated
	Detail   string   `json:"detail"`
	IDs      string   `json:"record_ids"` // space-separated (newest first, capped)
	Links    string   `json:"links"`      // ids of other apps' records these records name (a shared id)
	Amount   *int64   `json:"amount"`
	Currency string   `json:"currency"`
}

// Node names a group: app/key.
func (g Group) Node() string { return g.App + "/" + g.Key }

// Candidate is a scored pair of groups from two apps.
type Candidate struct {
	Class  string  `json:"class"`
	Pair   string  `json:"pair"`
	A      Group   `json:"a"`
	B      Group   `json:"b"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
	Sure   bool    `json:"sure"`
}

// PairKey is the decision key of two groups (order does not matter).
func PairKey(class string, a, b Group) string {
	x, y := a.Node(), b.Node()
	if y < x {
		x, y = y, x
	}
	return "match:" + class + ":" + x + "|" + y
}

// Thresholds.
const (
	MinScore    = 0.6 // below: not shown
	MinPerson   = 0.75
	MaxPerClass = 2000 // candidates kept per class (best first)
	nearMetres  = 150.0
	farMetres   = 20000.0
)

// stop words that say nothing about which place, person or thing it is
var stop = map[string]bool{"the": true, "a": true, "and": true, "of": true, "d": true, "o": true, "doo": true, "d.o.o": true, "ltd": true, "gmbh": true,
	"inc": true, "llc": true, "sa": true, "ag": true, "co": true, "kg": true, "srl": true, "bv": true, "plc": true, "i": true, "u": true, "na": true, "za": true}

// Normalize lowercases, strips accents (č → c, đ → dj), drops punctuation and
// filler words.
func Normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("đ", "dj", "ß", "ss", "æ", "ae", "ø", "o", "œ", "oe", "&", " and ").Replace(s)
	var b strings.Builder
	for _, r := range s {
		if f, ok := fold[r]; ok {
			r = f
		}
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	var out []string
	for _, t := range strings.Fields(b.String()) {
		if !stop[t] {
			out = append(out, t)
		}
	}
	return strings.Join(out, " ")
}

// fold maps accented Latin letters to their base letter.
var fold = func() map[rune]rune {
	m := map[rune]rune{}
	for base, list := range map[rune]string{
		'a': "áàâäãåāăą", 'c': "çćčĉċ", 'd': "ď", 'e': "éèêëēėęě", 'g': "ğģ", 'i': "íìîïīįı", 'k': "ķ", 'l': "ĺļľł",
		'n': "ñńņň", 'o': "óòôöõōő", 'r': "ŕř", 's': "śšşș", 't': "ťţț", 'u': "úùûüūůűų", 'y': "ýÿ", 'z': "źžż",
	} {
		for _, r := range list {
			m[r] = base
		}
	}
	return m
}()

func trigrams(s string) map[string]bool {
	out := map[string]bool{}
	p := "  " + s + " "
	r := []rune(p)
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = true
	}
	return out
}

// NameSim is how alike two normalised names are, 0..1: the best of the
// trigram overlap (Dice), the shared words (Jaccard), and one name's words
// all found in the other's.
func NameSim(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	ta, tb := trigrams(a), trigrams(b)
	inter := 0
	for t := range ta {
		if tb[t] {
			inter++
		}
	}
	dice := 2 * float64(inter) / float64(len(ta)+len(tb))
	wa, wb := strings.Fields(a), strings.Fields(b)
	sa := map[string]bool{}
	for _, w := range wa {
		sa[w] = true
	}
	shared := 0
	sb := map[string]bool{}
	for _, w := range wb {
		if !sb[w] {
			sb[w] = true
			if sa[w] {
				shared++
			}
		}
	}
	union := len(sa) + len(sb) - shared
	jac := 0.0
	if union > 0 {
		jac = float64(shared) / float64(union)
	}
	best := math.Max(dice, jac)
	// "Konzum" in "Konzum Maxi Sarajevo": every word of the shorter name, if
	// it is a real word (4+ letters)
	small, big := sa, sb
	if len(sb) < len(sa) {
		small, big = sb, sa
	}
	all, long := true, false
	for w := range small {
		if !big[w] {
			all = false
		}
		if len([]rune(w)) >= 4 {
			long = true
		}
	}
	if all && long && len(small) > 0 {
		best = math.Max(best, 0.7+0.1*float64(len(small))/float64(len(big)))
	}
	return math.Min(best, 1)
}

// Metres between two points (haversine).
func Metres(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := (lat2-lat1)*math.Pi/180, (lng2-lng1)*math.Pi/180
	h := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}

// Score compares two groups of one class from two apps.
func Score(class string, a, b Group) (score float64, reason string, sure bool) {
	if sharedID(a, b) || sharedID(b, a) {
		return 1, "linked by a shared id", true
	}
	na, nb := Normalize(a.Name), Normalize(b.Name)
	sim := NameSim(na, nb)
	switch class {
	case Person:
		ea, eb := emailSet(a.Emails), emailSet(b.Emails)
		for e := range ea {
			if eb[e] {
				return 1, "the same e-mail address (" + e + ")", true
			}
		}
		// a name alone: only full names (two words or more) count
		if len(strings.Fields(na)) < 2 || len(strings.Fields(nb)) < 2 {
			return 0, "", false
		}
		if na == nb {
			return 0.9, "the same full name", false
		}
		return sim, fmt.Sprintf("similar names (%.0f %%)", sim*100), false
	case Place:
		score, reason = sim, fmt.Sprintf("similar names (%.0f %%)", sim*100)
		if na == nb {
			reason = "the same name"
		}
		if a.Lat != nil && a.Lng != nil && b.Lat != nil && b.Lng != nil {
			d := Metres(*a.Lat, *a.Lng, *b.Lat, *b.Lng)
			switch {
			case d <= nearMetres:
				score = math.Min(1, math.Max(score, 0.55)+0.25)
				reason += fmt.Sprintf(", %.0f m apart", d)
				if sim >= 0.8 {
					return score, reason, true
				}
			case d >= farMetres:
				score -= 0.5
				reason += fmt.Sprintf(", %.0f km apart", d/1000)
			}
		}
		ca, cb := Normalize(a.City), Normalize(b.City)
		if ca != "" && cb != "" {
			if ca == cb {
				score += 0.05
				reason += ", same city"
			} else if !strings.Contains(ca, cb) && !strings.Contains(cb, ca) {
				score -= 0.3
				reason += ", different cities"
			}
		}
		if ya, yb := Normalize(a.Country), Normalize(b.Country); ya != "" && yb != "" && ya != yb && len(ya) > 2 && len(yb) > 2 {
			score -= 0.3
			reason += ", different countries"
		}
		return math.Max(0, math.Min(1, score)), reason, false
	default: // thing
		reason = fmt.Sprintf("similar names (%.0f %%)", sim*100)
		if na == nb {
			if len(na) >= 6 {
				return 1, "the same name", true
			}
			return 0.85, "the same short name", false
		}
		score = sim
		if a.Amount != nil && b.Amount != nil && *a.Amount != 0 && *a.Amount == *b.Amount && (a.Currency == "" || b.Currency == "" || strings.EqualFold(a.Currency, b.Currency)) {
			score = math.Min(1, score+0.2)
			reason += ", the same amount"
		}
		return score, reason, false
	}
}

// sharedID: a's records name one of b's records ("app:record_id").
func sharedID(a, b Group) bool {
	if a.Links == "" {
		return false
	}
	ids := map[string]bool{}
	for _, id := range strings.Fields(b.IDs) {
		ids[b.App+":"+id] = true
	}
	for _, l := range strings.Fields(a.Links) {
		if ids[l] {
			return true
		}
	}
	return false
}

func emailSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, e := range strings.Fields(strings.ToLower(s)) {
		if strings.Contains(e, "@") {
			out[e] = true
		}
	}
	return out
}

// Candidates compares the groups of different apps that share a word (or
// an e-mail address) and keeps the pairs worth showing, best first.
func Candidates(class string, groups []Group) []Candidate {
	// blocking: only groups sharing a word of 3+ letters, or an address
	index := map[string][]int{}
	for i, g := range groups {
		seen := map[string]bool{}
		for _, w := range strings.Fields(Normalize(g.Name)) {
			if len([]rune(w)) >= 3 && !seen[w] {
				seen[w] = true
				index["w:"+w] = append(index["w:"+w], i)
			}
		}
		for e := range emailSet(g.Emails) {
			index["e:"+e] = append(index["e:"+e], i)
		}
	}
	type pk struct{ i, j int }
	tried := map[pk]bool{}
	var out []Candidate
	keys := make([]string, 0, len(index))
	for k := range index {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		list := index[k]
		if len(list) > 400 && strings.HasPrefix(k, "w:") {
			continue // a word in hundreds of names says nothing ("restaurant")
		}
		for x := 0; x < len(list); x++ {
			for y := x + 1; y < len(list); y++ {
				i, j := list[x], list[y]
				if i > j {
					i, j = j, i
				}
				a, b := groups[i], groups[j]
				if a.App == b.App || tried[pk{i, j}] {
					continue
				}
				tried[pk{i, j}] = true
				s, why, sure := Score(class, a, b)
				min := MinScore
				if class == Person {
					min = MinPerson
				}
				if !sure && s < min {
					continue
				}
				if b.Node() < a.Node() {
					a, b = b, a
				}
				out = append(out, Candidate{Class: class, Pair: PairKey(class, a, b), A: a, B: b, Score: math.Round(s*1000) / 1000, Reason: why, Sure: sure})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Sure != out[j].Sure {
			return out[i].Sure
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Pair < out[j].Pair
	})
	if len(out) > MaxPerClass {
		out = out[:MaxPerClass]
	}
	return out
}

// Outcomes of a decision (the same words as the duplicate review).
const (
	Same     = "same"
	Separate = "separate"
)

// Entity is groups linked into one place, person or thing.
type Entity struct {
	Class   string  `json:"class"`
	ID      string  `json:"id"` // the node of its biggest group
	Name    string  `json:"name"`
	Apps    int     `json:"apps"`
	Records int64   `json:"records"`
	Groups  []Group `json:"groups"`
	Auto    int     `json:"auto"`    // links made automatically (sure)
	Decided int     `json:"decided"` // links the person confirmed
}

// Resolved splits candidates by the person's decisions: linked (sure and not
// rejected, or confirmed), pending (to confirm), rejected; and the entities
// the links make (two apps or more).
type Resolved struct {
	Pending  []Candidate `json:"pending"`
	Linked   []Candidate `json:"linked"`
	Rejected []Candidate `json:"rejected"`
	Entities []Entity    `json:"entities"`
}

// Resolve applies decisions (pair → outcome) to one class's candidates.
func Resolve(cands []Candidate, decisions map[string]string) Resolved {
	r := Resolved{Pending: []Candidate{}, Linked: []Candidate{}, Rejected: []Candidate{}, Entities: []Entity{}}
	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if parent[x] == "" || parent[x] == x {
			parent[x] = x
			return x
		}
		p := find(parent[x])
		parent[x] = p
		return p
	}
	groups := map[string]Group{}
	auto, decided := map[string]int{}, map[string]int{}
	var links []Candidate
	for _, c := range cands {
		switch d := decisions[c.Pair]; {
		case d == Separate:
			r.Rejected = append(r.Rejected, c)
		case d == Same || c.Sure:
			r.Linked = append(r.Linked, c)
			links = append(links, c)
			groups[c.A.Node()], groups[c.B.Node()] = c.A, c.B
			ra, rb := find(c.A.Node()), find(c.B.Node())
			if ra != rb {
				parent[ra] = rb
			}
		default:
			r.Pending = append(r.Pending, c)
		}
	}
	for _, c := range links {
		root := find(c.A.Node())
		if decisions[c.Pair] == Same {
			decided[root]++
		} else {
			auto[root]++
		}
	}
	members := map[string][]Group{}
	for n, g := range groups {
		root := find(n)
		members[root] = append(members[root], g)
	}
	for root, gs := range members {
		sort.Slice(gs, func(i, j int) bool {
			if gs[i].Records != gs[j].Records {
				return gs[i].Records > gs[j].Records
			}
			return gs[i].Node() < gs[j].Node()
		})
		apps := map[string]bool{}
		var n int64
		for _, g := range gs {
			apps[g.App] = true
			n += g.Records
		}
		if len(apps) < 2 {
			continue
		}
		cl := ""
		if len(cands) > 0 {
			cl = cands[0].Class
		}
		r.Entities = append(r.Entities, Entity{Class: cl, ID: gs[0].Node(), Name: gs[0].Name, Apps: len(apps), Records: n, Groups: gs, Auto: auto[root], Decided: decided[root]})
	}
	sort.Slice(r.Entities, func(i, j int) bool {
		if r.Entities[i].Records != r.Entities[j].Records {
			return r.Entities[i].Records > r.Entities[j].Records
		}
		return r.Entities[i].ID < r.Entities[j].ID
	})
	return r
}
