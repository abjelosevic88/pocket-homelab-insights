package ai

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// CheckPaired asks every Tier B question of a measure over months (every
// range of whole months, every Tier B grouping) and checks the paired-query
// rule on the answers: each number is a union of whole cells that passed the
// minimum, and no two numbers, one inside the other, differ by fewer than k
// records or (where the records have them) k people. It returns how many
// nested pairs it checked. The release tests run it on the demo data.
func CheckPaired(m Measure, facts []Fact, k int, today time.Time, months []string) (int, error) {
	byKey := map[string]Fact{}
	for _, f := range facts {
		byKey[f.Key] = f
	}
	type num struct {
		id   string
		keys map[string]bool
	}
	var nums []num
	p := Policy{Mode: ModeTotals, MinGroup: k, Today: today}
	for i := range months {
		for j := i; j < len(months); j++ {
			for _, g := range append([]string{""}, m.Groups(ModeTotals)...) {
				q := Query{From: months[i], To: months[j], Group: g}
				res, err := Answer(m, facts, q, p)
				if err != nil {
					return 0, fmt.Errorf("%+v: %v", q, err)
				}
				for id, keys := range res.Sets() {
					set := map[string]bool{}
					for _, key := range keys {
						set[key] = true
					}
					nums = append(nums, num{fmt.Sprintf("%s..%s/%s/%s", months[i], months[j], g, id), set})
				}
			}
		}
	}
	// every number is a union of whole cells that passed
	cells := map[string][]Fact{}
	for _, f := range facts {
		cells[CellOf(m, f)] = append(cells[CellOf(m, f)], f)
	}
	for _, n := range nums {
		for key := range n.keys {
			c := cells[CellOf(m, byKey[key])]
			if !Passes(m, c, k) {
				return 0, fmt.Errorf("%s holds %s from a cell below the minimum", n.id, key)
			}
			for _, f := range c {
				if f.Date >= months[0] && monthOf(f.Date) <= months[len(months)-1] && !n.keys[f.Key] && inNumber(n.id, f) {
					return 0, fmt.Errorf("%s holds only part of a cell", n.id)
				}
			}
		}
	}
	// and no two nested numbers differ by too little
	pairs := 0
	for a := range nums {
		for b := range nums {
			if a == b || len(nums[a].keys) >= len(nums[b].keys) {
				continue
			}
			sub := true
			for key := range nums[a].keys {
				if !nums[b].keys[key] {
					sub = false
					break
				}
			}
			if !sub {
				continue
			}
			pairs++
			var diff []Fact
			for key := range nums[b].keys {
				if !nums[a].keys[key] {
					diff = append(diff, byKey[key])
				}
			}
			if !Passes(m, diff, k) {
				var ks []string
				for _, f := range diff {
					ks = append(ks, f.Key)
				}
				sort.Strings(ks)
				return pairs, fmt.Errorf("%s minus %s is %s: fewer than %d records or people", nums[b].id, nums[a].id, strings.Join(ks, ", "), k)
			}
		}
	}
	return pairs, nil
}

// inNumber: whether a number's own range, group value and part would take f.
func inNumber(id string, f Fact) bool {
	// id: from..to/group/<total|group:value>/part
	parts := strings.SplitN(id, "/", 3)
	rng := strings.SplitN(parts[0], "..", 2)
	mo := monthOf(f.Date)
	if mo < rng[0] || mo > rng[1] {
		return false
	}
	rest := parts[2]
	i := strings.LastIndex(rest, "/")
	which, part := rest[:i], rest[i+1:]
	if part != f.Part {
		return false
	}
	if strings.HasPrefix(which, "group:") {
		v := dimOf(f, parts[1])
		if v == "" {
			v = "(none)"
		}
		return v == strings.TrimPrefix(which, "group:")
	}
	return true
}
