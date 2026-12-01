// Package tier holds the privacy tiers. Every app has one (the person may
// change it); every table, view and result gets the strictest tier of the
// tables it reads, along the model graph. No row-by-row tracking: a view
// that touches one Tier C table is Tier C.
//
//	A  AI may see details (when the person switches AI on and allows it)
//	B  AI sees approved totals only, never single records
//	C  stored and analysed here; never sent to any AI model or Tier A app
//
// Vault and Wallet are never pulled at all, and the person cannot change
// that; mail bodies and file blobs never cross the link (filtered at the
// source).
package tier

import "sort"

const (
	A = "A"
	B = "B"
	C = "C"
)

// Defaults are the plan's defaults. An app not listed is B until the person
// decides: unknown apps start strict.
var Defaults = map[string]string{
	"money": A, "tasks": A, "notes": A, "calendar": A, "time": A, "garage": A, "places": A, "music": A,
	// business records like Money: amounts, clients by name, invoice numbers
	"invoicing": A,
	// the weather where the person's places are
	"weather":  A,
	"contacts": B, "mail": B,
	"health": C,
}

// Never are the apps Insights never pulls (no adapter, no link asked for).
var Never = []string{"vault", "wallet"}

// Meaning explains a tier in one line.
var Meaning = map[string]string{
	A: "AI may see details, with links to the records (once you switch AI on and allow it)",
	B: "AI may see approved totals only, never single records",
	C: "stays on this box; never sent to any AI model, Flows or a Tier A app",
}

// Valid reports whether t is a tier.
func Valid(t string) bool { return t == A || t == B || t == C }

// IsNever reports whether an app is on the never-pulled list.
func IsNever(app string) bool {
	for _, n := range Never {
		if n == app {
			return true
		}
	}
	return false
}

// Default is an app's default tier.
func Default(app string) string {
	if t, ok := Defaults[app]; ok {
		return t
	}
	return B
}

// Of is an app's tier for a person (their choice, else the default).
func Of(app string, chosen map[string]string) string {
	if t := chosen[app]; Valid(t) {
		return t
	}
	return Default(app)
}

func rank(t string) int {
	switch t {
	case A:
		return 1
	case B:
		return 2
	case C:
		return 3
	}
	return 0
}

// Strictest is the strictest of the tiers ("" when none).
func Strictest(ts ...string) string {
	best := ""
	for _, t := range ts {
		if rank(t) > rank(best) {
			best = t
		}
	}
	return best
}

// Allows reports whether data of tier t may go to a destination of tier
// dest (an output into an app, an AI tool): never to a looser one.
func Allows(t, dest string) bool { return rank(t) <= rank(dest) }

// Apps lists the apps with a default, sorted.
func Apps() []string {
	out := make([]string, 0, len(Defaults))
	for k := range Defaults {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
