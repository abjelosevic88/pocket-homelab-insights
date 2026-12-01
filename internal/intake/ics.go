package intake

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// iCalendar, read as a stream: Pocket Calendar's KindPocket-equivalent export
// is an .ics file, not JSON. Lines are unfolded one at a time; nothing is
// loaded whole. Every property seen is noted by the inspector as a path
// ("VCALENDAR.VEVENT.SUMMARY") with its length, and a property that carries
// a file (ATTACH with inline data) or a very long value is flagged.

// icsProp is one unfolded content line: NAME;PARAM=V;…:value.
type icsProp struct {
	Name   string
	Params map[string]string
	Value  string // raw (escapes kept)
}

// icsComp is one component (VEVENT, VALARM, …) with its properties.
type icsComp struct {
	Name  string
	Props []icsProp
}

func (c *icsComp) get(name string) (icsProp, bool) {
	for _, p := range c.Props {
		if p.Name == name {
			return p, true
		}
	}
	return icsProp{}, false
}

func (c *icsComp) all(name string) []icsProp {
	var out []icsProp
	for _, p := range c.Props {
		if p.Name == name {
			out = append(out, p)
		}
	}
	return out
}

// maxICSLine is the longest unfolded line kept in memory; longer is file
// contents (flagged and skipped).
const maxICSLine = 1 << 20

// readICS streams an iCalendar document. onComp receives every top-level
// child of VCALENDAR that is a VEVENT (nested components such as VALARM are
// seen by the inspector but not kept). It returns the VCALENDAR's own
// properties. The document must end with END:VCALENDAR, else it is
// incomplete.
func readICS(r io.Reader, max int64, insp *Inspector, keep map[string]bool, onEvent func(c *icsComp) error) (top *icsComp, n int64, err error) {
	cr := &capReader{r: r, max: max}
	br := bufio.NewReaderSize(cr, 64<<10)
	var stack []*icsComp
	var path []string
	ended := false
	var cur strings.Builder
	tooLong := false
	flush := func(line string) error {
		if line == "" {
			return nil
		}
		if ended {
			return errors.New("the export goes on after END:VCALENDAR")
		}
		name, params, value := splitICS(line)
		switch name {
		case "BEGIN":
			c := &icsComp{Name: strings.ToUpper(value)}
			if len(stack) == 0 && c.Name != "VCALENDAR" {
				return fmt.Errorf("not an iCalendar file (it starts with %s)", c.Name)
			}
			stack = append(stack, c)
			path = append(path, c.Name)
			insp.see(strings.Join(path, "."), "object", 0)
			return nil
		case "END":
			if len(stack) == 0 || stack[len(stack)-1].Name != strings.ToUpper(value) {
				return fmt.Errorf("END:%s does not close an open component", value)
			}
			c := stack[len(stack)-1]
			stack, path = stack[:len(stack)-1], path[:len(path)-1]
			switch {
			case len(stack) == 0:
				top, ended = c, true
			case len(stack) == 1 && c.Name == "VEVENT":
				return onEvent(c)
			}
			return nil
		}
		if len(stack) == 0 {
			return errors.New("a property outside VCALENDAR")
		}
		p := strings.Join(path, ".") + "." + name
		insp.str(p, value)
		if name == "ATTACH" && (strings.EqualFold(params["ENCODING"], "BASE64") || strings.EqualFold(params["VALUE"], "BINARY")) {
			insp.flag(p, "a file embedded in the calendar (ATTACH with inline data)", len(value))
		}
		c := stack[len(stack)-1]
		if keep[p] {
			c.Props = append(c.Props, icsProp{Name: name, Params: params, Value: value})
		}
		return nil
	}
	// readLine reads one physical line; a line past maxICSLine is read to
	// its end but not kept (long = true, n = its length).
	readLine := func() (line string, long bool, n int, err error) {
		var b []byte
		for {
			piece, rerr := br.ReadSlice('\n')
			n += len(piece)
			if !long {
				if len(b)+len(piece) > maxICSLine {
					// keep the start (to tell a folded line), drop the rest
					long, b = true, append(b, piece[:maxICSLine-len(b)]...)
				} else {
					b = append(b, piece...)
				}
			}
			if rerr == bufio.ErrBufferFull {
				continue
			}
			return strings.TrimRight(string(b), "\r\n"), long, n, rerr
		}
	}
	for {
		line, long, ln, rerr := readLine()
		if rerr != nil && rerr != io.EOF {
			return nil, cr.n, rerr
		}
		folded := len(line) > 0 && (line[0] == ' ' || line[0] == '\t')
		if !folded && !long {
			// a new logical line: the previous one is complete
			if tooLong {
				insp.flag(strings.Join(path, "."), "a line longer than 1 MB (file contents?)", cur.Len())
			} else if err := flush(cur.String()); err != nil {
				return nil, cr.n, err
			}
			cur.Reset()
			tooLong = false
			cur.WriteString(line)
		} else if long {
			if !folded {
				if !tooLong {
					if err := flush(cur.String()); err != nil {
						return nil, cr.n, err
					}
				} else {
					insp.flag(strings.Join(path, "."), "a line longer than 1 MB (file contents?)", cur.Len())
				}
				cur.Reset()
			}
			tooLong = true
			_ = ln
		} else if !tooLong {
			if cur.Len()+len(line) > maxICSLine {
				tooLong = true
			} else {
				cur.WriteString(line[1:])
			}
		}
		if rerr == io.EOF {
			if tooLong {
				insp.flag(strings.Join(path, "."), "a line longer than 1 MB (file contents?)", cur.Len())
			} else if err := flush(cur.String()); err != nil {
				return nil, cr.n, err
			}
			break
		}
	}
	if !ended {
		return nil, cr.n, errors.New("the export ended early (no END:VCALENDAR)")
	}
	return top, cr.n, nil
}

// splitICS cuts NAME;P=V;P2="V":value.
func splitICS(line string) (name string, params map[string]string, value string) {
	params = map[string]string{}
	// the value starts at the first ':' outside quotes
	inQ := false
	cut := -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQ = !inQ
		case ':':
			if !inQ {
				cut = i
			}
		}
		if cut >= 0 {
			break
		}
	}
	head := line
	if cut >= 0 {
		head, value = line[:cut], line[cut+1:]
	}
	parts := strings.Split(head, ";")
	name = strings.ToUpper(strings.TrimSpace(parts[0]))
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(p, "=")
		params[strings.ToUpper(strings.TrimSpace(k))] = strings.Trim(v, `"`)
	}
	return
}

// icsText undoes iCalendar text escapes.
func icsText(v string) string {
	if !strings.Contains(v, `\`) {
		return strings.TrimSpace(v)
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) {
			i++
			switch v[i] {
			case 'n', 'N':
				b.WriteByte(' ')
			default:
				b.WriteByte(v[i])
			}
			continue
		}
		b.WriteByte(v[i])
	}
	return strings.TrimSpace(b.String())
}
