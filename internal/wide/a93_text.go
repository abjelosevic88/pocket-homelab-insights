package wide

// 9.3 Notes, decisions and ideas: shared helpers. Notes, Reader, Clips and
// the book apps send titles, tags and counts only (never a note's text, an
// article's body or what was copied), so everything here works from the
// significant words of titles and tags. Two records that share such words
// are a possible match, never a fact.

import (
	"context"
	"database/sql"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/abjelosevic88/pocket-homelab-insights/internal/match"
	"github.com/abjelosevic88/pocket-homelab-insights/internal/model"
)

// a93Stop are words that say nothing about what a title is about: English
// and a short Bosnian/Serbian/Croatian list (accents already folded by
// match.Normalize), plus words every to-do and note title uses.
var a93Stop = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
about above after again against all also am an any are as at be because been before being below between both but by can
could did do does doing done down during each few for from further get got had has have having he her here hers him his
how if in into is it its just me more most my myself new no nor not now off on once only or other our ours out over own
same she should so some such than that their theirs them then there these they this those through to too under until up
very was we were what when where which while who whom why will with would you your yours yourself let lets via per etc
make makes made use using used need needs want one two three first last next week day days today tomorrow yesterday
todo note notes task tasks list item items thing things stuff misc untitled draft copy part re fwd fw
ali ako bez bio bila bilo biti bude cak da dok do gdje gde i ili iz iza jer jos ja je jedan jedna jedno kad kada kako
koja koje koji kojih kao kod li mi mo moj moja moje na nad nam nas ne nego neki nesto ni nije niti no od oko on ona oni
ono pa po pod pored poslije posle prema pri pro prije pre sa sam samo se si sta sto su sve svi svoj svoja ta taj te ti
to tu uz vam vas vec za zbog zato jos treba trebam uraditi napraviti danas sutra juce nedelja sedmica
tako ovo ova ovaj ovi onaj sad sada vise manje jako puno malo dobar dobro lose zasto kog koga kome cemu cega sebe sebi njih
njega nje ima nema moze mogu mora biti smo ste ce cu ces dva dve dvije tri sve svaki nista nesto kroz preko protiv
com www org net http https html` + " " + a93Calendar) {
		m[w] = true
	}
	return m
}()

// a93Calendar are the names of weekdays and months (English and
// Bosnian/Serbian/Croatian, folded), which date a title rather than say
// what it is about.
const a93Calendar = `monday tuesday wednesday thursday friday saturday sunday mon tue tues wed thu thur thurs fri sat sun
january february march april june july august september october november december jan feb mar apr may jun jul aug sep sept oct nov dec
ponedeljak ponedjeljak utorak srijeda sreda cetvrtak petak subota nedjelja januar februar mart maj juni juli avgust septembar oktobar novembar decembar`

// a93CalendarRe matches one of them as a whole word (for SQL).
var a93CalendarRe = `'(^|[^a-z])(` + strings.Join(strings.Fields(a93Calendar), "|") + `)([^a-z]|$)'`

// a93Terms are the significant words of a text: normalised (lower case,
// accents folded) by match.Normalize, stop words, words under three letters
// and words with a digit left out, a plural "s" folded, each word once.
func a93Terms(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range strings.Fields(match.Normalize(s)) {
		if utf8.RuneCountInString(w) < 3 || a93Stop[w] || strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			continue
		}
		if utf8.RuneCountInString(w) >= 5 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			w = strings.TrimSuffix(w, "s")
		}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// a93Doc is one record with a title, as the matching sees it.
type a93Doc struct {
	App, ID, Path, Kind, Title, State string
	Date                              time.Time // the date that counts for it
	Terms                             []string
}

func (d a93Doc) ref() string { return Ref(d.App, d.Path, a93Label(d.Title)) }

func a93Label(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 80 {
		s = string([]rune(s)[:79]) + "…"
	}
	return s
}

// a93Pool holds every document of one comparison: how many of them use each
// word (a word in more than a twentieth of them, and in more than six, is
// too common to say two titles are about the same thing) and, for the
// documents on the "later" side, which use each word (blocking: only
// documents sharing a word are ever compared).
type a93Pool struct {
	df  map[string]int
	max int
	idx map[string][]int
	to  []a93Doc
}

func a93NewPool(from, to []a93Doc) *a93Pool {
	p := &a93Pool{df: map[string]int{}, idx: map[string][]int{}, to: to}
	for _, d := range from {
		for _, w := range d.Terms {
			p.df[w]++
		}
	}
	for i, d := range to {
		for _, w := range d.Terms {
			p.df[w]++
			p.idx[w] = append(p.idx[w], i)
		}
	}
	p.max = (len(from) + len(to)) / 20
	if p.max < 6 {
		p.max = 6
	}
	return p
}

// a93Hit is one possible match.
type a93Hit struct {
	Doc    a93Doc
	Shared []string
	Score  float64
}

// match reports the significant words two titles share and how alike they
// are (match.NameSim over their significant words). It is a possible match
// when they share two such words, or one rare word (five letters or more,
// in three documents at most) and are at least 0.3 alike.
func (p *a93Pool) match(a, b []string) ([]string, float64, bool) {
	in := map[string]bool{}
	for _, w := range a {
		in[w] = true
	}
	var shared []string
	for _, w := range b {
		if in[w] && p.df[w] <= p.max {
			shared = append(shared, w)
		}
	}
	if len(shared) == 0 {
		return nil, 0, false
	}
	score := match.NameSim(strings.Join(a, " "), strings.Join(b, " "))
	ok := len(shared) >= 2 || (utf8.RuneCountInString(shared[0]) >= 5 && p.df[shared[0]] <= 3 && score >= 0.3)
	return shared, score, ok
}

// later finds the documents on the "later" side that possibly match d and
// whose date is within [from, to] (inclusive), best first, then earliest.
func (p *a93Pool) later(d a93Doc, from, to time.Time) []a93Hit {
	seen := map[int]bool{}
	var out []a93Hit
	for _, w := range d.Terms {
		if p.df[w] > p.max {
			continue
		}
		for _, i := range p.idx[w] {
			if seen[i] {
				continue
			}
			seen[i] = true
			c := p.to[i]
			if (c.App == d.App && c.ID == d.ID) || c.Date.Before(from) || c.Date.After(to) {
				continue
			}
			if sh, sc, ok := p.match(d.Terms, c.Terms); ok {
				out = append(out, a93Hit{Doc: c, Shared: sh, Score: sc})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Doc.Date.Equal(out[j].Doc.Date) {
			return out[i].Doc.Date.Before(out[j].Doc.Date)
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Doc.ID < out[j].Doc.ID
	})
	return out
}

// a93Docs reads documents: q returns app, id, path, kind, title, terms
// (the text whose words count), state and day (YYYY-MM-DD; rows without a
// day are left out).
func a93Docs(ctx context.Context, conn *sql.Conn, q string) ([]a93Doc, error) {
	rows, err := Query(ctx, conn, q)
	if err != nil {
		return nil, err
	}
	out := make([]a93Doc, 0, len(rows))
	for _, r := range rows {
		day, ok := a93Day(r["day"])
		if !ok {
			continue
		}
		out = append(out, a93Doc{App: Str(r["app"]), ID: Str(r["id"]), Path: Str(r["path"]), Kind: Str(r["kind"]),
			Title: Str(r["title"]), State: Str(r["state"]), Date: day, Terms: a93Terms(Str(r["terms"]))})
	}
	return out, nil
}

func a93Day(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC), true
	case string:
		if len(x) >= 10 {
			if t, err := time.Parse("2006-01-02", x[:10]); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

func a93Days(a, b time.Time) int64 { return int64(b.Sub(a).Hours() / 24) }

func a93Refs(hits []a93Hit, n int) string {
	var refs []string
	for i, h := range hits {
		if i >= n {
			break
		}
		refs = append(refs, h.Doc.ref())
	}
	return strings.Join(refs, "\n")
}

// a93RefsList turns the newline-joined refs a Go step wrote into the
// result's refs list.
const a93RefsList = `CASE WHEN coalesce(refs_s, '') = '' THEN CAST([] AS VARCHAR[]) ELSE string_split(refs_s, chr(10)) END AS refs`

// a93Setting reads a whole-number setting of an analysis (or def).
func a93Setting(id, key string, def int) string {
	return `(SELECT coalesce(max(TRY_CAST(value AS INTEGER)), ` + strconv.Itoa(def) + `) FROM state_meta WHERE key = ` + Lit(MetaKey(id, key, "")) + `)`
}

// a93WorkStep is the shared step: every task, Projects issue and project,
// and note as one kind of record, with the dates that count, a state and
// "newest", the newest date any of them carries (the analyses count back
// from it, never from today).
var a93WorkStep = model.Step{
	Name: "a93_work", Layer: "joined",
	Doc:   "Tasks, Projects issues and projects, and notes as one list: title and tags, list, project or folder, when added, due, done or dropped, last touched, state (open, in progress, done, dropped) and the newest date any of them carries (notes, decisions and ideas).",
	Reads: []string{"tasks_tasks", "projects_issues", "projects_projects", "notes_notes"},
	SQL: `WITH t AS (
  SELECT 'tasks' AS app, record_id, path, 'task' AS kind, coalesce(nullif(trim(title), ''), 'Untitled task') AS title, coalesce(tags, '') AS tags,
    coalesce(nullif(list, ''), 'No list') AS grp, TRY_CAST(nullif(date, '') AS DATE) AS created, TRY_CAST(nullif(due, '') AS DATE) AS due,
    CASE WHEN status = 'done' THEN coalesce(TRY_CAST(nullif(done, '') AS DATE), TRY_CAST(nullif(updated, '') AS DATE)) END AS done,
    CASE WHEN status IN ('cancelled', 'canceled') THEN coalesce(TRY_CAST(nullif(updated, '') AS DATE), TRY_CAST(nullif(date, '') AS DATE)) END AS dropped,
    TRY_CAST(nullif(updated, '') AS DATE) AS updated,
    CASE WHEN status = 'done' THEN 'done' WHEN status IN ('cancelled', 'canceled') THEN 'dropped' WHEN status = 'in_progress' THEN 'in_progress' ELSE 'open' END AS state,
    coalesce(repeating, false) AS repeating, coalesce(someday, false) AS someday, CAST(0 AS BIGINT) AS blocked,
    coalesce(subtasks, 0) AS parts, coalesce(subtasks_done, 0) AS parts_done
  FROM tasks_tasks
  UNION ALL
  SELECT 'projects', i.record_id, i.path, 'issue', coalesce(nullif(trim(i.title), ''), 'Untitled issue'), coalesce(i.labels, ''),
    coalesce(nullif(p.name, ''), nullif(i.team, ''), 'No project'), TRY_CAST(nullif(i.date, '') AS DATE), TRY_CAST(nullif(i.due, '') AS DATE),
    CASE WHEN i.state_type = 'completed' THEN coalesce(TRY_CAST(nullif(i.completed, '') AS DATE), TRY_CAST(nullif(i.updated, '') AS DATE)) END,
    CASE WHEN i.state_type = 'canceled' THEN coalesce(TRY_CAST(nullif(i.canceled, '') AS DATE), TRY_CAST(nullif(i.updated, '') AS DATE)) END,
    TRY_CAST(nullif(i.updated, '') AS DATE),
    CASE WHEN i.state_type = 'completed' THEN 'done' WHEN i.state_type = 'canceled' THEN 'dropped' WHEN i.state_type = 'started' THEN 'in_progress' ELSE 'open' END,
    false, false, coalesce(i.blocked_by, 0), coalesce(i.sub_issues, 0), coalesce(i.sub_issues_done, 0)
  FROM projects_issues i LEFT JOIN projects_projects p ON p.record_id = 'project:' || CAST(i.project_id AS VARCHAR)
  WHERE coalesce(i.archived, '') = ''
  UNION ALL
  SELECT 'projects', p.record_id, p.path, 'project', coalesce(nullif(trim(p.name), ''), 'Untitled project'), '', 'Projects',
    TRY_CAST(nullif(p.date, '') AS DATE), TRY_CAST(nullif(p.target_date, '') AS DATE),
    CASE WHEN p.status = 'completed' THEN coalesce(TRY_CAST(nullif(p.completed, '') AS DATE), TRY_CAST(nullif(p.updated, '') AS DATE)) END,
    CASE WHEN p.status IN ('canceled', 'cancelled') THEN coalesce(TRY_CAST(nullif(p.canceled, '') AS DATE), TRY_CAST(nullif(p.updated, '') AS DATE)) END,
    greatest(TRY_CAST(nullif(p.updated, '') AS DATE), (SELECT max(TRY_CAST(nullif(x.updated, '') AS DATE)) FROM projects_issues x WHERE x.project_id = CAST(substr(p.record_id, 9) AS BIGINT))),
    CASE WHEN p.status = 'completed' THEN 'done' WHEN p.status IN ('canceled', 'cancelled') THEN 'dropped' WHEN p.status = 'started' THEN 'in_progress' ELSE 'open' END,
    false, false, coalesce(p.issues_blocked, 0), coalesce(p.issues, 0), coalesce(p.issues_completed, 0)
  FROM projects_projects p
  UNION ALL
  SELECT 'notes', record_id, path, 'note', coalesce(nullif(trim(title), ''), 'Untitled note'), coalesce(tags, ''), coalesce(folder, ''),
    TRY_CAST(nullif(date, '') AS DATE), NULL, NULL, NULL, TRY_CAST(nullif(updated, '') AS DATE), 'note', false, false, 0, coalesce(tasks_open, 0) + coalesce(tasks_done, 0), coalesce(tasks_done, 0)
  FROM notes_notes
), w AS (
  SELECT *, greatest(created, updated, done, dropped) AS touched FROM t
)
SELECT *, (SELECT max(touched) FROM w) AS newest FROM w`,
	Checks: []model.Check{
		{Kind: model.Unique, Col: "app || '/' || record_id", Doc: "one row per task, issue, project and note"},
		{Kind: model.Dated, Col: "CAST(created AS VARCHAR)", Warn: true, Doc: "every record has the day it was added"},
	},
}
