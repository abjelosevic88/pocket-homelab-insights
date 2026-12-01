package intake

import (
	"regexp"
	"sort"
	"strings"
)

// Inspector notes what crossed the link. It never keeps a value, only its
// path, kind and length, plus a short reason for anything suspicious.
type Inspector struct {
	paths map[string]*PathInfo
	flags []Flag
}

// PathInfo is one field path seen in the export.
type PathInfo struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"` // object | array | string | number | bool | null | mixed
	Count  int    `json:"count"`
	MaxLen int    `json:"max_len,omitempty"` // longest string, in bytes
	Kept   bool   `json:"kept"`              // an adapter keeps (some of) it
}

// Flag is a value that looks like content Insights must never receive.
type Flag struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	Len    int    `json:"len"`
}

// Report is what is stored and shown: the verdict, the paths and the flags.
type Report struct {
	Verdict string     `json:"verdict"` // clean | forbidden
	Bytes   int64      `json:"bytes"`
	Paths   []PathInfo `json:"paths"`
	Flags   []Flag     `json:"flags"`
	Note    string     `json:"note"`
}

const (
	maxPaths = 2000
	maxFlags = 50
	// A string this long anywhere is treated as file contents or a body.
	hugeString = 64 << 10
	// Longer than this under a key that names contents is flagged.
	contentString = 512
)

var (
	// keys that hold file contents or message bodies in Pocket exports and
	// in common formats
	contentKey = regexp.MustCompile(`(?i)(^|_)(data|blob|bytes|base64|content|contents|body|body_html|body_text|html|raw|mime_body|file_data|image_data|thumbnail|thumb|attachment_data|payload)$`)
	dataURI    = regexp.MustCompile(`^data:[a-z]+/[a-z0-9.+-]+;base64,`)
	base64ish  = regexp.MustCompile(`^[A-Za-z0-9+/\r\n]+={0,2}$`) // length is checked separately
)

// NewInspector starts an empty report.
func NewInspector() *Inspector { return &Inspector{paths: map[string]*PathInfo{}} }

func (in *Inspector) see(path, kind string, n int) {
	if in == nil {
		return
	}
	if path == "" {
		path = "$"
	}
	p, ok := in.paths[path]
	if !ok {
		if len(in.paths) >= maxPaths {
			return
		}
		p = &PathInfo{Path: path, Kind: kind}
		in.paths[path] = p
	} else if p.Kind != kind && kind != "null" {
		if p.Kind == "null" {
			p.Kind = kind
		} else {
			p.Kind = "mixed"
		}
	}
	p.Count++
	if n > p.MaxLen {
		p.MaxLen = n
	}
}

func (in *Inspector) str(path, v string) {
	if in == nil {
		return
	}
	in.see(path, "string", len(v))
	key := path
	if i := strings.LastIndexAny(path, ".]"); i >= 0 {
		key = strings.TrimPrefix(path[i+1:], ".")
	}
	reason := ""
	switch {
	case dataURI.MatchString(v):
		reason = "a file embedded as a data: address"
	case len(v) >= hugeString:
		reason = "a very long value (file contents or a message body?)"
	case len(v) >= 2048 && base64ish.MatchString(strings.TrimSpace(v)):
		reason = "a long base64 value (file contents?)"
	case len(v) >= contentString && contentKey.MatchString(key):
		reason = "a long value under a key that names contents (" + key + ")"
	}
	if reason != "" && len(in.flags) < maxFlags {
		in.flags = append(in.flags, Flag{Path: path, Reason: reason, Len: len(v)})
	}
}

// flag records a value that looks like forbidden content (for formats the
// JSON walker does not read, like iCalendar).
func (in *Inspector) flag(path, reason string, n int) {
	if in != nil && len(in.flags) < maxFlags {
		in.flags = append(in.flags, Flag{Path: path, Reason: reason, Len: n})
	}
}

// Report sums up the inspection. kept are the paths an adapter keeps.
func (in *Inspector) Report(bytes int64, kept []string) Report {
	keep := map[string]bool{}
	for _, k := range kept {
		keep[k] = true
	}
	r := Report{Verdict: "clean", Bytes: bytes, Paths: []PathInfo{}, Flags: append([]Flag{}, in.flags...)}
	for _, p := range in.paths {
		x := *p
		x.Kept = keep[x.Path]
		r.Paths = append(r.Paths, x)
	}
	sort.Slice(r.Paths, func(i, j int) bool { return r.Paths[i].Path < r.Paths[j].Path })
	if len(r.Flags) > 0 {
		r.Verdict = "forbidden"
		r.Note = "Something that looks like file contents or a message body crossed the link. This app may only be connected through a route that filters at the source."
	} else {
		r.Note = "No file contents or message bodies crossed the link. Only the fields marked as kept were stored; everything else was dropped before anything was written."
	}
	if len(in.paths) >= maxPaths {
		r.Note += " (Only the first 2000 field paths are listed.)"
	}
	return r
}
